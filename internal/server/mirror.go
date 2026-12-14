package server

import (
	"fmt"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/brainphreak/clownsec-bigtop/internal/media"
)

// Mirroring: this computer's screen as a live video on the 3DS -- in 2D, in 3D from a 2D picture
// (2D to 3D), or in 3D from a side-by-side picture (a 3D video player, a game drawn side by side).
// It shows on the 3DS as one more library, "Mirroring", with an item per screen and way of
// showing it. Off until Settings turns it on, and only for devices at home: the screen can show
// anything, so remote access (internal/server/remote.go) never reaches it.

const mirrorLib = "mirror"

// MirrorOK: whether this request may see and use mirroring (the 3DS's, and /app/'s).
func (s *Server) MirrorOK(r *http.Request) bool { return s.mirrorOK(r) }

// mirrorOK: whether this request may see and use mirroring.
func (s *Server) mirrorOK(r *http.Request) bool {
	return s.Cfg.Snapshot().MirrorOn && !isOutside(r) && s.Media.Available()
}

func isMirror(id string) bool { return strings.HasPrefix(id, mirrorLib+"-") }

// mirrorItem: "mirror-<n>" (2D, convertible to 3D) or "mirror-<n>-sbs" (side-by-side 3D).
func mirrorItem(id string) (n int, sbs bool, ok bool) {
	rest := strings.TrimPrefix(id, mirrorLib+"-")
	if sbs = strings.HasSuffix(rest, "-sbs"); sbs {
		rest = strings.TrimSuffix(rest, "-sbs")
	}
	n, err := strconv.Atoi(rest)
	return n, sbs, err == nil && n >= 0
}

func screenOf(n int) (media.Screen, bool) {
	for _, sc := range media.Screens() {
		if sc.N == n {
			return sc, true
		}
	}
	return media.Screen{}, false
}

func screenTitle(sc media.Screen, all int) string {
	t := "Screen"
	if all > 1 {
		t = fmt.Sprintf("Screen %d", sc.N+1)
		if sc.Primary {
			t += " (main)"
		}
	}
	if sc.W > 0 && sc.H > 0 {
		t += fmt.Sprintf(" %dx%d", sc.W, sc.H)
	}
	return t
}

// mirrorEntries: what the Mirroring library lists -- one item per screen; the 3DS picks how to show
// it (2D, 2D to 3D, side-by-side 3D) with the stream's fmt / conv3d, and can switch while it plays.
func (s *Server) mirrorEntries() []Entry {
	scr := media.Screens()
	conv := s.Depth3D != nil && s.Depth3D.Ready()
	var out []Entry
	for _, sc := range scr {
		out = append(out, Entry{Type: "movie", ID: fmt.Sprintf("%s-%d", mirrorLib, sc.N), Title: screenTitle(sc, len(scr)),
			Summary: "This computer's screen, live: in 2D, in 3D with 2D to 3D, or side-by-side 3D for a picture that " +
				"is already side by side (a 3D video player, a game drawn in 3D).",
			Stream: true, Live: true, Format: "LIVE", Conv3D: conv, Mouse: mouseSupported})
	}
	return out
}

func (s *Server) apiMirrorList(w http.ResponseWriter, r *http.Request) {
	if !s.mirrorOK(r) {
		http.NotFound(w, r)
		return
	}
	all := s.mirrorEntries()
	total, page := pageOf(r, all)
	writeJSON(w, map[string]any{"total": total, "items": page})
}

func (s *Server) apiMirrorItem(w http.ResponseWriter, r *http.Request) {
	if !s.mirrorOK(r) {
		http.NotFound(w, r)
		return
	}
	id := r.PathValue("id")
	n, _, _ := mirrorItem(id)
	for _, e := range s.mirrorEntries() {
		if e.ID == fmt.Sprintf("%s-%d", mirrorLib, n) {
			e.ID = id
			if e.Mouse {
				e.InputToken = newInputToken(n) // for the circle-pad mouse, this console's session
			}
			writeJSON(w, e)
			return
		}
	}
	http.NotFound(w, r)
}

// mirrorJob: the live job for a mirror item (ok false: answered with an error).
func (s *Server) mirrorJob(w http.ResponseWriter, r *http.Request, stereo bool) (media.Job, bool) {
	var j media.Job
	if !s.mirrorOK(r) {
		http.Error(w, "Mirroring is off: turn it on in Big Top's Settings.", http.StatusForbidden)
		return j, false
	}
	if !media.ScreenAllowed() { // else the capture just never sends a picture
		go media.AskScreen() // lists the app in System Settings to switch on
		http.Error(w, media.ScreenPermHelp, http.StatusForbidden)
		return j, false
	}
	n, sbs, ok := mirrorItem(r.PathValue("id"))
	sc, found := screenOf(n)
	if !ok || !found {
		http.NotFound(w, r)
		return j, false
	}
	fps := 30
	conv := r.URL.Query().Get("conv3d") == "1" && !sbs
	// Game mode (New 3DS, stream.ts): the least delay -- 60 pictures a second, 3D too (every
	// stage that waits a picture waits half as long; the depth model still sets 2D to 3D's pace)
	game := r.URL.Query().Get("game") == "1" && strings.HasSuffix(r.URL.Path, ".ts")
	if game {
		fps = 60
	}
	if conv { // the depth model sets the pace -- and the Settings cap, if set (room for a game)
		cs := s.Cfg.Snapshot()
		if f := cs.Depth3DFps; f > 0 && int(f*0.85) < fps {
			fps = max(12, int(f*0.85))
		}
		if cs.Mirror3DFps > 0 && cs.Mirror3DFps < fps {
			fps = cs.Mirror3DFps
		}
	}
	// an Old 3DS decodes two pictures per frame in 3D: at 30 a second it falls behind, and a
	// live picture that falls behind only gets later
	if strings.HasSuffix(r.URL.Path, ".moflex") && (stereo || sbs || conv) {
		fps = min(fps, 20)
	}
	// cursor=0: the 3DS's mouse is off -- no pointer sitting over the picture (players from before
	// the switch don't send it and keep the pointer)
	// cursor=1: the 3DS's mouse is on and the 3DS draws the pointer itself (where BTPOS says, at
	// once); a Mac's capture always shows its own pointer too, a moment late -- two pointers: not then
	cursor := r.URL.Query().Get("cursor") != "0"
	if runtime.GOOS == "darwin" && r.URL.Query().Get("cursor") == "1" {
		cursor = false
	}
	c := s.Media.ScreenCapture(sc, fps, s.loopbackIn(r), cursor)
	if r.URL.Query().Get("sound") == "0" { // the picture alone
		c.Audio, c.Muxed = nil, false
	}
	if game {
		smallSendBuffer(r)
	}
	j = media.Job{Path: "screen", Live: c, Media: media.LiveMedia(sc, c), Stereo: stereo || sbs, Audio: -1, Burn: -1, Game: game}
	// the computer's sound as its own input (Windows, Linux) carries the clock's time: the picture is
	// timed the same way, or newer FFmpeg never sends the sound (2D to 3D times both from 0 instead)
	j.Clock = !conv && c.Audio != nil && !c.Muxed
	if game || j.Clock {
		j.T0Ms = time.Now().UnixMilli()
	}
	if game && fps > 30 { // more pictures, more bits: 2D 1200k (900k at 30), 3D 2400k (1600k-2000k at 30)
		j.Kbps = 1200
		if stereo || sbs || conv {
			j.Kbps = 2400
		}
	}
	return j, true
}

// loopbackIn: the FFmpeg input for what the computer is playing where Big Top records it itself
// (Windows: /api/mirror/sound.pcm); nil = FFmpeg records it, or there's none.
// MirrorSound: the computer's sound for the phone apps' mirroring (loopbackIn)
func (s *Server) MirrorSound() []string { return s.loopbackIn(nil) }

func (s *Server) loopbackIn(r *http.Request) []string {
	if !loopbackSupported {
		return nil
	}
	// wall-clock timestamps, like the screen grabber's: counted from 0 they'd sit seconds apart and
	// FFmpeg would hold the picture back to line them up
	return []string{"-use_wallclock_as_timestamps", "1", "-f", "s16le", "-ar", fmt.Sprint(loopbackRate()), "-ac", "2",
		"-i", fmt.Sprintf("http://127.0.0.1:%d/api/mirror/sound.pcm", s.Cfg.Snapshot().Port)}
}
