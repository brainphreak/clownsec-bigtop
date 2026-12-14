// Package server is the HTTP side: the page, the library (library.go), starting streams, and
// setting up the depth models.
package appserver

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/brainphreak/clownsec-bigtop/internal/glasses"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/brainphreak/clownsec-bigtop/internal/appserver/web"
	"github.com/brainphreak/clownsec-bigtop/internal/depth3d"
	"github.com/brainphreak/clownsec-bigtop/internal/library"
	"github.com/brainphreak/clownsec-bigtop/internal/media"
	"github.com/brainphreak/clownsec-bigtop/internal/poster"
	"github.com/brainphreak/clownsec-bigtop/internal/scan"
	"github.com/brainphreak/clownsec-bigtop/internal/stream"
	"github.com/brainphreak/clownsec-bigtop/internal/youtube"
)

type Server struct {
	Cfg     *Config
	Media   *media.Tool
	Pk      *depth3d.Packages
	Engine  *depth3d.Engine
	Streams *stream.Manager
	Store   *library.Store
	Scanner *scan.Scanner
	Posters *poster.Store
	Jobs    *stream.Jobs // 2D videos made 3D ahead of time
	// LiveTiers: the depth sizes that keep up for 3D made while it plays here, sharpest first (nil:
	// not known -- all of them)
	LiveTiers func() []int
	// AppPick: the stream test's depth size and eye height (-1, 0: not tested)
	AppPick func() (int, int)
	// MirrorSound: the FFmpeg input for this computer's sound when mirroring (Big Top's own; nil: FFmpeg's)
	MirrorSound func() []string
	// YouTube: videos from YouTube in the library (youtube.go)
	YouTube *youtube.Lib
	// Glasses: VITURE glasses plugged into this computer (their head tracking, for the VR page)
	Glasses *glasses.Manager
	// MayMirror: whether this request may see and stream this computer's screens -- the same rule
	// as the 3DS's (Mirroring on in Settings, and never from outside the home); nil: never
	MayMirror func(r *http.Request) bool

	clientMu sync.Mutex
	clients  map[string]*clientPlay // a phone's latest stream (one each)
}

// clientPlay: a phone's play requests, numbered, and the stream of the newest
type clientPlay struct {
	seq    int64
	stream string
}

// claim: a new play request from client: its number, the old stream stopped (the graphics chip
// freed for the new one). A request overtaken by a newer one before it started must not keep its
// stream: done() says so.
// touchClient: the client's stream is still wanted (its app checked in)
func (s *Server) touchClient(client string) {
	s.clientMu.Lock()
	var id string
	if c := s.clients[client]; c != nil {
		id = c.stream
	}
	s.clientMu.Unlock()
	if id != "" {
		if st := s.Streams.Get(id); st != nil {
			st.Touch()
		}
	}
}

func (s *Server) claim(client string) int64 {
	if client == "" {
		return 0
	}
	s.clientMu.Lock()
	if s.clients == nil {
		s.clients = map[string]*clientPlay{}
	}
	c := s.clients[client]
	if c == nil {
		c = &clientPlay{}
		s.clients[client] = c
	}
	c.seq++
	n, old := c.seq, c.stream
	c.stream = ""
	s.clientMu.Unlock()
	if old != "" {
		s.Streams.Stop(old)
	}
	return n
}

// done: is request n still the client's newest? Then id is its stream.
func (s *Server) done(client string, n int64, id string) bool {
	if client == "" {
		return true
	}
	s.clientMu.Lock()
	defer s.clientMu.Unlock()
	c := s.clients[client]
	if c == nil || c.seq != n {
		return false
	}
	c.stream = id
	return true
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /", noCache(http.FileServerFS(web.FS)))
	mux.HandleFunc("GET /api/state", s.state)
	mux.HandleFunc("POST /api/config", s.setConfig)
	mux.HandleFunc("POST /api/depth/install", s.depthInstall)
	mux.HandleFunc("POST /api/play", s.play)
	mux.HandleFunc("POST /api/stop/{id}", s.stop)
	mux.HandleFunc("GET /api/convert", s.convList)
	mux.HandleFunc("POST /api/convert", s.convAdd)
	mux.HandleFunc("DELETE /api/convert/{id}", s.convRemove)
	mux.HandleFunc("GET /api/stats/{id}", s.stats)
	mux.HandleFunc("POST /api/look/{id}", s.setLook)
	mux.HandleFunc("GET /api/streams", s.streamList)
	mux.HandleFunc("GET /hls/{id}/{file}", s.hls)
	mux.HandleFunc("GET /live/{file}", s.live)
	mux.HandleFunc("GET /api/frame/{id}", s.frame)
	s.libraryRoutes(mux)
	s.youtubeRoutes(mux)
	s.partyRoutes(mux)
	s.glassesRoutes(mux)
	return logged(mux)
}

// the page's files change with every build: never from a stale cache
func noCache(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		h.ServeHTTP(w, r)
	})
}

func logged(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if !strings.HasPrefix(p, "/hls/") && !strings.HasPrefix(p, "/live/") && !strings.HasPrefix(p, "/api/stats") && !strings.HasSuffix(p, "/poster") &&
			!strings.HasSuffix(p, "/progress") && p != "/api/state" {
			log.Printf("%s %s %s", r.RemoteAddr, r.Method, p)
		}
		h.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func readJSON(r *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v)
}

// ----- state and settings

func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	c := s.Cfg.Snapshot()
	ff, _ := s.Media.Paths()
	enc := ""
	if ff != "" {
		enc = stream.PickEncoder(ff).Name
	}
	writeJSON(w, map[string]any{
		"config":    map[string]any{"tier": c.Tier, "height": c.Height, "tmdbOn": !c.TMDBOff, "tmdbOwnKey": c.TMDBKey != ""},
		"ffmpeg":    ff != "",
		"encoder":   enc,
		"depth":     s.Pk.Status(),
		"device":    s.Engine.Device(),
		"ready":     s.Engine.Ready(),
		"models":    s.modelChoices(),
		"screens":   s.screens(r),
		"mirror":    s.MayMirror != nil && s.MayMirror(r),
		"libraries": s.libraries(),
		"scan":      s.Scanner.Status(),
	})
}

// liveBakeH: the eye height of 2D made 3D live with the eyes drawn here, when none is asked for and
// the stream test (AppPick) hasn't found a bigger one
const liveBakeH = 720

type choice struct {
	Tier  int    `json:"tier"`
	Label string `json:"label"`
	Live  bool   `json:"live"` // keeps up for 3D made while it plays (all can make 3D versions ahead)
}

func (s *Server) modelChoices() []choice {
	st := s.Pk.Status()
	live := s.liveTiers()
	var out []choice
	for _, t := range st.Models {
		out = append(out, choice{t, depth3d.TierLabel(t), live == nil || slices.Contains(live, t)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Tier > out[j].Tier })
	if st.MiDaS {
		out = append(out, choice{0, "MiDaS (light)", true})
	}
	return out
}

func (s *Server) liveTiers() []int {
	if s.LiveTiers == nil {
		return nil
	}
	return s.LiveTiers()
}

// liveTier: the depth size for 3D made while it plays -- the one asked for (-1 or none: the sharpest
// that keeps up here) if it keeps up here, else the sharpest that does
func (s *Server) liveTier(asked *int, own int) int {
	live := s.liveTiers()
	if len(live) == 0 {
		if asked != nil && *asked >= 0 {
			return *asked
		}
		return own
	}
	best := live[0]
	if s.AppPick != nil {
		if t, _ := s.AppPick(); t >= 0 && slices.Contains(live, t) {
			best = t // the stream test's pick: sharpest at the biggest picture that keeps up
		}
	}
	if asked != nil && *asked >= 0 {
		if *asked == 0 || slices.Contains(live, *asked) {
			return *asked
		}
		log.Printf("app: depth model %s is too slow on this computer: %s instead", depth3d.TierLabel(*asked), depth3d.TierLabel(best))
	}
	return best
}

// liveEyeH: the eye height for 2D made 3D live with this depth size: the stream test's picture with
// its own size or a lighter one, else 720p
func (s *Server) liveEyeH(tier int) int {
	if s.AppPick == nil {
		return liveBakeH
	}
	t, h := s.AppPick()
	if h <= 0 {
		return liveBakeH
	}
	live := s.liveTiers()
	pi, ti := slices.Index(live, t), slices.Index(live, tier)
	if tier == t || (pi >= 0 && ti > pi) || (tier == 0 && pi >= 0) {
		return h
	}
	return liveBakeH
}

func (s *Server) setConfig(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Tier    *int    `json:"tier"`
		Height  *int    `json:"height"`
		TMDBOn  *bool   `json:"tmdbOn"`
		TMDBKey *string `json:"tmdbKey"`
	}
	if err := readJSON(r, &in); err != nil {
		bad(w, err.Error())
		return
	}
	if err := s.Cfg.Update(func(c *Settings) {
		if in.Tier != nil {
			c.Tier = *in.Tier
		}
		if in.Height != nil {
			c.Height = *in.Height
		}
		if in.TMDBOn != nil {
			c.TMDBOff = !*in.TMDBOn
		}
		if in.TMDBKey != nil {
			c.TMDBKey = strings.TrimSpace(*in.TMDBKey)
		}
	}); err != nil {
		fail(w, 500, err)
		return
	}
	// (Big Top's depth size for the 3DS and its TMDB settings are its own: not changed from here)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) depthInstall(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Tiers []int `json:"tiers"`
		MiDaS bool  `json:"midas"`
	}
	json.NewDecoder(r.Body).Decode(&req)
	if len(req.Tiers) == 0 && !req.MiDaS {
		req.Tiers, req.MiDaS = []int{448, 392, 322}, true
	}
	go func() {
		if err := s.Pk.Install(req.Tiers, req.MiDaS); err != nil {
			log.Printf("depth install: %v", err)
			return
		}
		s.Engine.Preload() // (turning 2D to 3D on is Big Top's setup page's)
	}()
	writeJSON(w, map[string]bool{"started": true})
}

// ----- streams

type playReq struct {
	ID      string       `json:"id"`     // a library item
	Screen  *int         `json:"screen"` // or: mirroring a screen
	Depth   bool         `json:"depth"`  // 2D to 3D
	Layout  string       `json:"layout"` // the source's 3D layout (for Bake): "2d", "hsbs", "fsbs", "hou", "fou"
	Bake    string       `json:"bake"`   // draw the 3D view into the picture: "fsbs", "hsbs", "ou", "anaglyph" ("" = the device draws)
	Height  int          `json:"height"`
	StartMs int64        `json:"startMs"`
	Tier    *int         `json:"tier"`
	Fps     int          `json:"fps"`
	Audio   *int         `json:"audio"`
	Replace string       `json:"replace"` // the stream this one replaces (a seek)
	Look    *stream.Look `json:"look"`    // baked 2D to 3D: the 3D settings to start with
	Gain    float64      `json:"gain"`    // the sound louder (up to 4x)
	Direct  bool         `json:"direct"`  // a live screen: a direct stream (least delay) instead of HLS
	Version string       `json:"version"` // "3d": the 3D version made ahead (Convert); "2d": the file itself
}

// media: an item's file and its streams (probed now if the scan hasn't)
func (s *Server) media(id string) (string, *library.Media, error) {
	s.Store.RLock()
	it := s.Store.DB.Items[id]
	var p string
	var m *library.Media
	if it != nil {
		p, m = it.Path, it.Media
	}
	s.Store.RUnlock()
	if it == nil {
		return "", nil, fmt.Errorf("unknown video %q", id)
	}
	if m != nil && m.W > 0 {
		return p, m, nil
	}
	m, err := s.Media.Probe(p)
	if err != nil {
		return "", nil, fmt.Errorf("ffprobe: %v", err)
	}
	s.Store.Lock()
	if it := s.Store.DB.Items[id]; it != nil {
		it.Media = m
	}
	s.Store.Unlock()
	s.Store.Dirty()
	return p, m, nil
}

// titleOf: a video's name for people ("Show — S1E2 · Title", or the film's title)
func (s *Server) titleOf(id, def string) string {
	s.Store.RLock()
	defer s.Store.RUnlock()
	it := s.Store.DB.Items[id]
	if it == nil {
		return def
	}
	in := it.Info()
	if it.IsEpisode() {
		t := fmt.Sprintf("%s — S%dE%d", in.Show, in.Season, in.Episode)
		if in.EpTitle != "" {
			t += " · " + in.EpTitle
		}
		return t
	}
	if in.Title != "" {
		return in.Title
	}
	return def
}

func (s *Server) play(w http.ResponseWriter, r *http.Request) {
	var req playReq
	if err := readJSON(r, &req); err != nil {
		bad(w, err.Error())
		return
	}
	if req.Replace != "" {
		s.Streams.Stop(req.Replace)
	}
	client := r.URL.Query().Get("client")
	seq := s.claim(client)
	c := s.Cfg.Snapshot()
	opt := stream.Options{Depth: req.Depth, Height: req.Height, StartMs: req.StartMs, Tier: c.Tier, Fps: req.Fps,
		Audio: -1, Layout: req.Layout, Bake: req.Bake, Look: req.Look, Gain: req.Gain, Direct: req.Direct}
	if opt.Height < 0 {
		opt.Height = c.Height
	}
	if opt.Depth && req.Version != "3d" {
		opt.Tier = s.liveTier(req.Tier, c.Tier)
		// eyes drawn here live: the picture the stream test found keeps up with this depth size (720p
		// untested) unless a height is asked for -- not the computer's own picture setting
		if opt.Bake != "" && opt.Bake != "2d" && req.Height <= 0 {
			opt.Height = s.liveEyeH(opt.Tier)
		}
	} else if req.Tier != nil {
		opt.Tier = *req.Tier
	}
	if req.Audio != nil {
		opt.Audio = *req.Audio
	}
	var src stream.Source
	if req.Screen != nil {
		var sc media.Screen
		found := false
		if s.MayMirror == nil || !s.MayMirror(r) {
			fail(w, 403, fmt.Errorf("mirroring is off (Big Top's Settings > Sharing & access)"))
			return
		}
		for _, x := range media.Screens() {
			if x.N == *req.Screen {
				sc, found = x, true
			}
		}
		if !found {
			fail(w, 404, fmt.Errorf("no screen %d", *req.Screen))
			return
		}
		fps := req.Fps
		if fps <= 0 {
			fps = 30
		}
		var sound []string
		if s.MirrorSound != nil {
			sound = s.MirrorSound()
		}
		capt := s.Media.ScreenCapture(sc, fps, sound, true)
		src = stream.Source{Live: capt.Video, LiveAudio: capt.Audio, LiveMuxed: capt.Muxed, Name: "Screen"}
		opt.Fps, opt.StartMs = fps, 0
	} else {
		p, m, err := s.media(req.ID)
		if err != nil {
			fail(w, 404, err)
			return
		}
		src = stream.Source{Path: p, Media: m, Name: s.titleOf(req.ID, filepath.Base(p))}
		if library.IsMoflex(p) { // read from a keyframe start (moflex.go); 3D comes out full side by side
			mf, mm, at, err := moflexSource(p, m, opt.StartMs)
			if err != nil {
				fail(w, 500, err)
				return
			}
			src.Moflex, src.Media, opt.StartMs = mf, mm, at
			opt.Layout = "2d"
			if mf.Stereo {
				opt.Layout = "fsbs"
			}
		}
		// made 3D ahead of time: that (full side by side) instead of making the 3D now
		if s.Jobs != nil && req.Version != "2d" && (req.Version == "3d" || req.Depth) {
			if j := s.Jobs.Done(req.ID); j != nil {
				if cm, err := s.Media.Probe(j.Out); err == nil {
					src = stream.Source{Path: j.Out, Media: cm, Name: src.Name}
					opt.Depth, opt.Layout = false, "fsbs"
					if opt.Bake == "fsbs" {
						opt.Bake = "" // it's that already
					}
				}
			}
		}
	}
	sess, err := s.Streams.Start(src, opt)
	if err != nil {
		fail(w, 500, err)
		return
	}
	if !s.done(client, seq, sess.ID) {
		// the phone asked again meanwhile (a seek, another model): this one's no longer wanted
		s.Streams.Stop(sess.ID)
		fail(w, http.StatusConflict, fmt.Errorf("superseded"))
		return
	}
	if client != "" {
		sess.ForApp()
	}
	resp := map[string]any{"stream": sess.Info}
	if src.Media != nil {
		resp["audio"] = src.Media.Audio
	}
	writeJSON(w, resp)
}

func (s *Server) stop(w http.ResponseWriter, r *http.Request) {
	if partyStreamMembers(r.PathValue("id")) > 1 { // others are still watching it
		writeJSON(w, map[string]bool{"ok": true})
		return
	}
	s.Streams.Stop(r.PathValue("id"))
	writeJSON(w, map[string]bool{"ok": true})
}

// POST /api/look/{id}: a playing stream's 3D settings (strength, screen depth, edge fix, swap)
func (s *Server) setLook(w http.ResponseWriter, r *http.Request) {
	ss := s.Streams.Get(r.PathValue("id"))
	if ss == nil {
		fail(w, 404, errors.New("that stream has ended"))
		return
	}
	var l stream.Look
	if err := readJSON(r, &l); err != nil {
		bad(w, err.Error())
		return
	}
	l.Strength = max(0, min(l.Strength, 10))
	l.Conv = max(0, min(l.Conv, 1))
	l.Edge = max(0, min(l.Edge, 12))
	ss.SetLook(l)
	w.WriteHeader(http.StatusNoContent)
}

// GET /api/streams: what's playing with its 3D drawn here (VLC, an iPhone): the remote's list
func (s *Server) streamList(w http.ResponseWriter, r *http.Request) {
	type St struct {
		stream.Info
		Look stream.Look `json:"look"`
		At   int64       `json:"at"`
		Idle int64       `json:"idle"` // seconds since its player last asked for anything
	}
	out := []St{}
	for _, ss := range s.Streams.List() {
		if ss.Baked == "" && !ss.Conv {
			continue
		}
		out = append(out, St{ss.Info, ss.Look(), ss.AtMs(), ss.IdleSecs()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Idle < out[j].Idle })
	writeJSON(w, out)
}

func (s *Server) stats(w http.ResponseWriter, r *http.Request) {
	ss := s.Streams.Get(r.PathValue("id"))
	if ss == nil {
		fail(w, 404, errors.New("no such stream"))
		return
	}
	ss.Touch()
	writeJSON(w, ss.StatsNow())
}

func (s *Server) hls(w http.ResponseWriter, r *http.Request) {
	ss := s.Streams.Get(r.PathValue("id"))
	name := r.PathValue("file")
	if ss == nil || strings.Contains(name, "/") || strings.Contains(name, "..") {
		http.NotFound(w, r)
		return
	}
	ss.Touch()
	ss.Fetched(name)
	p := filepath.Join(ss.Dir, name)
	// a segment asked for a little before it's written: wait for it
	for i := 0; i < 100; i++ {
		if _, err := os.Stat(p); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if strings.HasSuffix(name, ".m3u8") {
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		b, err := os.ReadFile(p)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		// a film being made: players (Safari's own, VLC) start at its beginning, not its newest part
		if !ss.Info.Live && !bytes.Contains(b, []byte("#EXT-X-START")) {
			b = bytes.Replace(b, []byte("#EXTM3U\n"), []byte("#EXTM3U\n#EXT-X-START:TIME-OFFSET=0,PRECISE=YES\n"), 1)
		}
		w.Write(b)
		return
	} else {
		w.Header().Set("Content-Type", "video/mp2t")
	}
	w.Header().Set("Access-Control-Allow-Origin", "*")
	http.ServeFile(w, r, p)
}

// live: a direct stream (stream/direct.go) -- a live screen with the least delay
func (s *Server) live(w http.ResponseWriter, r *http.Request) {
	ss := s.Streams.Get(strings.TrimSuffix(r.PathValue("file"), ".mp4"))
	if ss == nil || !ss.ServeDirect(w, r) {
		http.NotFound(w, r)
	}
}

func (s *Server) frame(w http.ResponseWriter, r *http.Request) {
	ss := s.Streams.Get(r.PathValue("id"))
	ff, _ := s.Media.Paths()
	if ss == nil || ff == "" {
		http.NotFound(w, r)
		return
	}
	ss.Touch()
	segs, _ := filepath.Glob(filepath.Join(ss.Dir, "s*.ts"))
	if len(segs) == 0 {
		http.NotFound(w, r)
		return
	}
	sort.Strings(segs)
	seg := segs[len(segs)-1]
	if len(segs) > 1 { // the newest may still be being written
		seg = segs[len(segs)-2]
	}
	thumb := exec.CommandContext(r.Context(), ff, "-v", "error", "-i", seg, "-frames:v", "1", "-f", "image2", "-c:v", "png", "pipe:1")
	media.Hide(thumb)
	out, err := thumb.Output()
	if err != nil {
		fail(w, 500, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Write(out)
}

// screens: this computer's screens, for a request that may mirror them (none otherwise)
func (s *Server) screens(r *http.Request) []media.Screen {
	if s.MayMirror == nil || !s.MayMirror(r) {
		return []media.Screen{}
	}
	return media.Screens()
}
