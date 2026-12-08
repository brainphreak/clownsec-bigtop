// Package stream makes the HLS streams the players watch:
//
//   - plain: the video (2D, or a 3D file in its own layout) re-encoded on the graphics chip;
//
//   - RGBD (2D to 3D): every frame carries the picture on top and its depth in a strip below, and
//     the device draws the two eyes from them at its own resolution:
//
//     ffmpeg decode (yuv420p, W x H) -> depth model (depth3d.Mapper) -> W x (H+DH) frame -> encoder -> HLS
//
// Mirroring is the same with the screen as the input.
package stream

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/brainphreak/clownsec-bigtop/internal/media"
	"io"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/brainphreak/clownsec-bigtop/internal/depth3d"
	"github.com/brainphreak/clownsec-bigtop/internal/library"
)

// Source: what a stream plays.
type Source struct {
	Path  string         // a file ...
	Media *library.Media // ... and its streams (ffprobe)
	Live  []string       // or: ffmpeg input options for a live picture (the screen), "-i" included
	// LiveAudio: the live picture's sound as its own input ("-i" included; nil: none), or LiveMuxed:
	// the sound is in the picture's input
	LiveAudio []string
	LiveMuxed bool
	Name      string
	Moflex    *Moflex // a moflex file (read through In, not Path)
}

// Moflex: FFmpeg can't seek in a moflex and times its pictures by counting them at the declared
// rate, so it reads one from In (a local address serving the file from a keyframe start; StartMs
// says that start's time) and the pictures are timed again here. A 3D moflex interleaves the eyes,
// L,R,L,R: they're put side by side (full SBS, Media.W already counts both).
type Moflex struct {
	In     string
	Rate   string // pictures (in 3D: pairs) a second, "num/den"
	Stereo bool
}

// pre: the start of the file's picture chain (with its trailing comma; "" = nothing to do)
func (src Source) pre() string {
	switch {
	case src.Moflex != nil && src.Moflex.Stereo:
		r := src.Moflex.Rate
		return fmt.Sprintf("split[ma][mb];[ma]select='not(mod(n\\,2))',setpts=N/(%s)/TB[ml];"+
			"[mb]select='mod(n\\,2)',setpts=N/(%s)/TB[mr];[ml][mr]hstack=2,", r, r)
	case src.Moflex != nil:
		return fmt.Sprintf("setpts=N/(%s)/TB,", src.Moflex.Rate)
	case src.Media != nil && src.Media.Interl:
		return "yadif,"
	}
	return ""
}

// Options: how.
type Options struct {
	Depth   bool    // RGBD: carry the depth for 2D to 3D
	Height  int     // the picture's height (0 = the source's; never enlarged)
	StartMs int64   // where to start in a file
	Tier    int     // depth model size (depth3d tiers)
	Fps     int     // live sources: pictures a second
	Audio   int     // audio stream index (-1 = the file's default)
	Layout  string  // the file's 3D layout: "2d", "hsbs", "fsbs", "hou", "fou" (for Bake)
	Bake    string  // draw the 3D view into the picture (bake.go): "fsbs", "hsbs", "ou", "anaglyph"
	Look    *Look   // the 3D settings to start with (nil = the defaults)
	Gain    float64 // the sound made louder (1 or 0 = as it is; up to 4: a phone's speaker too quiet)
	Direct  bool    // a live source: a direct stream (direct.go, the least delay) instead of HLS
}

// aacArgs: the sound's encoding, made louder by opt.Gain (a limiter keeps the peaks from clipping)
func aacArgs(opt Options) []string {
	a := []string{"-c:a", "aac", "-b:a", "192k", "-ac", "2"}
	if g := min(opt.Gain, 4); g > 1.01 {
		a = append([]string{"-af", fmt.Sprintf("volume=%.2f,alimiter=limit=0.97:level=false", g)}, a...)
	}
	return a
}

// Info: what the player needs to know about a stream.
type Info struct {
	ID      string `json:"id"`
	URL     string `json:"url"`
	W       int    `json:"w"`      // the picture
	H       int    `json:"h"`      //
	DepthH  int    `json:"depthH"` // the depth strip under it (0 = none)
	StartMs int64  `json:"startMs"`
	DurMs   int64  `json:"durMs"`
	Live    bool   `json:"live"`
	Encoder string `json:"encoder"`
	Kbps    int    `json:"kbps"`
	Fps     string `json:"fps"`
	Baked   string `json:"baked,omitempty"` // the 3D view is in the picture: show it as it is
	Name    string `json:"name,omitempty"`
	Conv    bool   `json:"conv,omitempty"`   // 2D to 3D
	Direct  bool   `json:"direct,omitempty"` // URL is a direct stream (fragmented MP4, direct.go), not HLS
	Codecs  string `json:"codecs,omitempty"` // a direct stream's, for MediaSource
}

type Session struct {
	Info
	Dir        string
	eyeW, eyeH int // baked: one eye's size
	cancel     context.CancelFunc
	last       atomic.Int64 // unix ms of the last request
	app        atomic.Bool  // for a phone app (ForApp)
	done       chan struct{}
	mu         sync.Mutex
	err        error
	Stats      Stats
	look       Look // live 3D settings (live.go), under mu
	lookVer    int
	fetched    atomic.Int64 // the newest segment a player asked for (-1 = none)
	bc         *direct      // a direct stream's fragments (nil: HLS)
}

// Stats: how the 2D-to-3D stream keeps up.
type Stats struct {
	Frames   int64   `json:"frames"`
	DepthMs  float64 `json:"depthMs"` // average model time per estimate
	Every    int     `json:"every"`   // depth estimated every n-th frame (1 = all)
	Speed    float64 `json:"speed"`   // x real time
	Device   string  `json:"device"`
	Finished bool    `json:"finished"`
	Error    string  `json:"error,omitempty"`
}

func (s *Session) Touch() { s.last.Store(time.Now().UnixMilli()) }

// ForApp: a stream for one of the phone apps -- they check in every 10 s, playing or paused, so
// one gone quiet for two minutes was left behind (the app closed, the phone asleep): stop it
func (s *Session) ForApp() { s.app.Store(true) }

func (s *Session) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

func (s *Session) StatsNow() Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.Stats
	if s.err != nil {
		st.Error = s.err.Error()
	}
	return st
}

// Manager runs the streams: one folder each under Root, removed when the player stops asking.
type Manager struct {
	Root   string
	FFmpeg func() string
	Engine *depth3d.Engine
	Prefix string // where the streams' URLs start (Big Top: "/app")

	mu   sync.Mutex
	sess map[string]*Session
}

func NewManager(root string, ffmpeg func() string, eng *depth3d.Engine) *Manager {
	os.RemoveAll(root) // streams from a previous run
	m := &Manager{Root: root, FFmpeg: ffmpeg, Engine: eng, sess: map[string]*Session{}}
	go m.reap()
	return m
}

func (m *Manager) reap() {
	for range time.Tick(10 * time.Second) {
		now := time.Now().UnixMilli()
		m.mu.Lock()
		for id, s := range m.sess {
			idle := int64(60_000)
			if s.app.Load() {
				idle = 2 * 60_000
			}
			if s.bc != nil && s.bc.watchers() == 0 {
				// a direct stream nobody is connected to: the player went (a screen capture is
				// one at a time on a Mac -- don't hold it a minute)
				idle = 8_000
			} else if s.Baked != "" && !s.app.Load() { // VLC paused fetches nothing: give it a while
				idle = 20 * 60_000
			}
			if now-s.last.Load() > idle {
				log.Printf("stream %s: idle, stopped", id)
				go m.Stop(id)
			}
		}
		m.mu.Unlock()
	}
}

// List: the streams running now.
// DepthBusy: is a stream making 3D live (the depth model in use for someone watching)?
func (m *Manager) DepthBusy() bool {
	for _, s := range m.List() {
		s.mu.Lock()
		busy := s.Stats.Device != "" && !s.Stats.Finished && s.err == nil
		s.mu.Unlock()
		if busy {
			return true
		}
	}
	return false
}

func (m *Manager) List() []*Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*Session, 0, len(m.sess))
	for _, s := range m.sess {
		out = append(out, s)
	}
	return out
}

// AtMs: about where its player is (the newest segment it asked for), -1 = not started.
func (s *Session) AtMs() int64 {
	f := s.fetched.Load()
	if f < 0 {
		return -1
	}
	return s.StartMs + f*segSecs*1000
}

func (m *Manager) Get(id string) *Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sess[id]
}

func (m *Manager) Stop(id string) {
	m.mu.Lock()
	s := m.sess[id]
	delete(m.sess, id)
	m.mu.Unlock()
	if s == nil {
		return
	}
	s.cancel()
	select {
	case <-s.done:
	case <-time.After(5 * time.Second):
	}
	os.RemoveAll(s.Dir)
}

// size: the output picture -- the source's shape at height h (multiple of 8: the strip is H/4 or
// H/8 and stays even), never enlarged
func size(sw, sh int, sar float64, h int) (int, int) {
	if sar > 0 {
		sw = int(float64(sw)*sar + 0.5)
	}
	if h <= 0 || h > sh {
		h = sh
	}
	h = h / 8 * 8
	w := int(float64(sw)*float64(h)/float64(sh)+0.5) / 2 * 2
	return w, h
}

// h264OK: within H.264 level 5.2's largest frame (36864 macroblocks) -- what every decoder takes
func h264OK(w, h int) bool { return ((w+15)/16)*((h+15)/16) <= 36864 }

// Start begins a stream and returns once its first segment is ready (or it failed).
func (m *Manager) Start(src Source, opt Options) (*Session, error) {
	ff := m.FFmpeg()
	if ff == "" {
		return nil, errors.New("ffmpeg not found")
	}
	idb := make([]byte, 6)
	rand.Read(idb)
	id := hex.EncodeToString(idb)
	dir := filepath.Join(m.Root, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Session{Dir: dir, cancel: cancel, done: make(chan struct{})}
	s.ID, s.URL, s.StartMs, s.Live = id, m.Prefix+"/hls/"+id+"/index.m3u8", opt.StartMs, src.Live != nil
	s.Name, s.Conv = src.Name, opt.Depth
	if opt.Direct && src.Live != nil {
		s.bc = newDirect()
		s.URL, s.Direct = m.Prefix+"/live/"+id+".mp4", true
	}
	s.Touch()
	s.fetched.Store(-1)
	s.look = DefaultLook()
	if opt.Look != nil {
		s.look, s.lookVer = *opt.Look, 1
	}

	enc := PickEncoder(ff)
	s.Encoder = enc.Name
	var err error
	if src.Live == nil && src.Media == nil {
		err = errors.New("the file wasn't probed")
	}
	if err == nil {
		err = s.plan(src, opt)
	}
	if err != nil {
		cancel()
		os.RemoveAll(dir)
		return nil, err
	}
	m.mu.Lock()
	m.sess[id] = s
	m.mu.Unlock()

	go func() {
		defer close(s.done)
		var err error
		switch {
		case s.Baked != "" && opt.Depth:
			err = m.runBaked3D(ctx, s, src, opt, ff, enc)
		case s.Baked != "":
			err = m.runBakedFile(ctx, s, src, opt, ff, enc)
		case opt.Depth:
			err = m.runRGBD(ctx, s, src, opt, ff, enc)
		default:
			err = m.runPlain(ctx, s, src, opt, ff, enc)
		}
		if s.bc != nil {
			s.bc.end()
		}
		s.mu.Lock()
		s.Stats.Finished = true
		if err != nil && ctx.Err() == nil {
			s.err = err
			log.Printf("stream %s: %v", id, err)
		}
		s.mu.Unlock()
	}()

	// wait for the first segment
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		if s.bc != nil {
			select {
			case <-s.bc.ready:
				s.bc.mu.Lock()
				s.Codecs = s.bc.codecs
				s.bc.mu.Unlock()
				return s, nil
			default:
			}
		} else if b, err := os.ReadFile(filepath.Join(dir, "index.m3u8")); err == nil && bytes.Contains(b, []byte(".ts")) {
			return s, nil
		}
		select {
		case <-s.done:
			err := s.Err()
			if err == nil {
				err = errors.New("the stream ended before it began")
			}
			m.Stop(id)
			return nil, err
		case <-time.After(100 * time.Millisecond):
		}
	}
	m.Stop(id)
	if src.Live != nil {
		return nil, errors.New("the screen capture didn't start (on a Mac: System Settings → Privacy & Security → Screen Recording, allow the app or Terminal that runs 2d-to-3d)")
	}
	return nil, errors.New("the stream took too long to start")
}

// plan works out the sizes, rate and bitrate.
func (s *Session) plan(src Source, opt Options) error {
	var sw, sh int
	var sar float64 = 1
	num, den := 30, 1
	if src.Live != nil {
		sw, sh = 1920, 1080 // the screen is fitted into 16:9
		if opt.Height > 0 && opt.Height < 1080 {
			sw, sh = opt.Height*16/9, opt.Height
		}
		if opt.Fps > 0 {
			num = opt.Fps
		}
	} else {
		md := src.Media
		if md.Video < 0 || md.W <= 0 || md.H <= 0 {
			return errors.New("no picture in this file")
		}
		sw, sh, sar = md.W, md.H, md.SAR
		if md.FpsNum > 0 && md.FpsDen > 0 {
			num, den = md.FpsNum, md.FpsDen
		} else {
			num, den = 24000, 1001
		}
		if float64(num)/float64(den) > 60.5 {
			den *= 2
		}
		// made 3D live: 25-30 pictures a second (the depth model's pace was measured at that; a 60
		// fps video -- many on YouTube -- would need twice the work and fall behind)
		if opt.Depth && float64(num)/float64(den) > 30.5 {
			den *= 2
		}
		s.DurMs = md.DurMs
	}
	w, h := size(sw, sh, sar, opt.Height)
	dh := 0
	if opt.Depth {
		dh = h / 4 / 2 * 2
		if !h264OK(w, h+dh) {
			dh = h / 8 / 2 * 2
		}
	}
	for !h264OK(w, h+dh) { // e.g. a full side-by-side 4K file: smaller until every device decodes it
		w, h = size(sw, sh, sar, h-h/8)
		if dh > 0 {
			dh = h / 8 / 2 * 2
		}
	}
	s.W, s.H, s.DepthH = w, h, dh
	s.Fps = fmt.Sprintf("%d/%d", num, den)
	fps := float64(num) / float64(den)
	// ~0.15 bits a pixel: generous, as a headset shows every flaw up close
	kbps := int(float64(w*(h+dh)) * fps * 0.15 / 1000)
	s.Kbps = max(3000, min(kbps, 60000))
	is3D := opt.Layout != "" && opt.Layout != "2d"
	// a live screen made 3D can have its eyes drawn here too (a 3D screen is shown as it is)
	if opt.Bake != "" && (opt.Depth || (is3D && src.Live == nil)) {
		return s.planBake(src, opt)
	}
	return nil
}

func (s *Session) fpsF() float64 {
	var n, d float64
	fmt.Sscanf(s.Fps, "%f/%f", &n, &d)
	if d == 0 {
		return 30
	}
	return n / d
}

func hlsArgs(dir string, live bool) []string {
	a := []string{"-f", "hls", "-hls_segment_filename", filepath.Join(dir, "s%05d.ts")}
	if live {
		a = append(a, "-hls_time", "1", "-hls_list_size", "8", "-hls_flags", "independent_segments+delete_segments+temp_file")
	} else {
		a = append(a, "-hls_time", strconv.Itoa(segSecs), "-hls_list_size", "0", "-hls_playlist_type", "event",
			"-hls_flags", "independent_segments+temp_file")
	}
	return append(a, filepath.Join(dir, "index.m3u8"))
}

// liveSound: a live sound input for an encoder whose picture comes through a pipe, timed from 0:
// the sound too (wall-clock times would sit far apart, and FFmpeg would hold one back to line them up)
func liveSound(in []string) []string {
	var out []string
	for i := 0; i < len(in); i++ {
		if in[i] == "-use_wallclock_as_timestamps" {
			i++
			continue
		}
		out = append(out, in[i])
	}
	return out
}

// input: the source's ffmpeg input options (from opt.StartMs for a file)
func input(src Source, opt Options) []string {
	if src.Live != nil {
		return src.Live
	}
	if src.Moflex != nil { // from its start already
		return []string{"-f", "moflex", "-i", src.Moflex.In}
	}
	return media.InputArgs(src.Path, opt.StartMs)
}

func audioIndex(src Source, opt Options) int {
	if src.Media == nil {
		return -1
	}
	if opt.Audio >= 0 {
		return opt.Audio
	}
	if len(src.Media.Audio) == 0 {
		return -1
	}
	for _, t := range src.Media.Audio {
		if t.Default {
			return t.Index
		}
	}
	return src.Media.Audio[0].Index
}

func videoChain(src Source, s *Session) string {
	var c []string
	if src.Live != nil {
		c = append(c, fmt.Sprintf("fps=%s", s.Fps),
			fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease:flags=bicubic", s.W, s.H),
			fmt.Sprintf("pad=%d:%d:(ow-iw)/2:(oh-ih)/2", s.W, s.H))
	} else {
		c = append(c, fmt.Sprintf("fps=%s", s.Fps), fmt.Sprintf("scale=%d:%d:flags=bicubic", s.W, s.H))
	}
	return src.pre() + strings.Join(append(c, "setsar=1", "format=yuv420p"), ",")
}

func gop(s *Session, live bool) int {
	sec := 2.0
	if live {
		sec = 1
	}
	return int(math.Round(s.fpsF() * sec))
}

// runPlain: the source re-encoded as it is (2D, or a 3D file's own layout), with its sound.
func (m *Manager) runPlain(ctx context.Context, s *Session, src Source, opt Options, ff string, enc Encoder) error {
	a := []string{"-hide_banner", "-nostdin", "-v", "error"}
	a = append(a, input(src, opt)...)
	vmap := "0:v:0"
	if src.Media != nil {
		vmap = fmt.Sprintf("0:%d", src.Media.Video)
	}
	a = append(a, "-map", vmap, "-vf", videoChain(src, s))
	if src.Live != nil && src.LiveAudio != nil {
		n := len(a) - 4 // the inputs go before the maps
		a = slices.Concat(a[:n:n], liveSound(src.LiveAudio), a[n:])
		a = append(append(a, "-map", "1:a:0"), aacArgs(opt)...)
	} else if src.Live != nil && src.LiveMuxed {
		a = append(append(a, "-map", "0:a:0?"), aacArgs(opt)...)
	} else if ai := audioIndex(src, opt); ai >= 0 {
		a = append(append(a, "-map", fmt.Sprintf("0:%d", ai)), aacArgs(opt)...)
	}
	a = append(a, enc.Args(s.Kbps, gop(s, s.Live), s.Live)...)
	a = append(a, s.outArgs()...)
	cmd := exec.CommandContext(ctx, ff, a...)
	media.Watched(cmd)
	s.outTo(cmd)
	var errb bytes.Buffer
	cmd.Stderr = &errb
	log.Printf("stream %s: plain %dx%d %s fps, %s %d kb/s", s.ID, s.W, s.H, s.Fps, enc.Name, s.Kbps)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(errb.String()))
	}
	return nil
}

// runRGBD: the picture with its depth strip, made frame by frame here.
func (m *Manager) runRGBD(ctx context.Context, s *Session, src Source, opt Options, ff string, enc Encoder) error {
	if m.Engine == nil || !m.Engine.Ready() {
		return errors.New("2D to 3D isn't set up (the depth model isn't installed)")
	}
	tier := opt.Tier
	if tier < 0 {
		tier = m.Engine.Tier()
	}
	set := depth3d.Defaults
	mp, err := m.Engine.Mapper(tier, s.W, s.H, s.W, s.DepthH, set)
	if err != nil {
		return err
	}
	lookVer := 0
	s.mu.Lock()
	s.Stats.Device = m.Engine.Device()
	s.Stats.Every = 1
	s.mu.Unlock()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// decode
	da := []string{"-hide_banner", "-nostdin", "-v", "error"}
	da = append(da, input(src, opt)...)
	vmap := "0:v:0"
	if src.Media != nil {
		vmap = fmt.Sprintf("0:%d", src.Media.Video)
	}
	da = append(da, "-map", vmap, "-vf", videoChain(src, s), "-an", "-sn", "-dn",
		"-f", "rawvideo", "-pix_fmt", "yuv420p", "pipe:1")
	dec := exec.CommandContext(ctx, ff, da...)
	media.Watched(dec)
	var decErr bytes.Buffer
	dec.Stderr = &decErr
	dout, err := dec.StdoutPipe()
	if err != nil {
		return err
	}
	// encode
	W, H, DH := s.W, s.H, s.DepthH
	TH := H + DH
	ea := []string{"-hide_banner", "-nostdin", "-v", "error",
		"-f", "rawvideo", "-pix_fmt", "yuv420p", "-color_range", "tv", "-s", fmt.Sprintf("%dx%d", W, TH),
		"-framerate", s.Fps, "-i", "pipe:0"}
	ai := audioIndex(src, opt)
	if src.Live == nil && ai >= 0 {
		ea = append(ea, input(src, opt)...)
		ea = append(append(ea, "-map", "0:v", "-map", fmt.Sprintf("1:%d", ai)), aacArgs(opt)...)
		ea = append(ea, media.Shortest(ff)...)
	} else if src.Live != nil && src.LiveAudio != nil {
		// the picture comes timed from 0 through the pipe: the sound too (wall-clock times would sit
		// far apart, and FFmpeg would hold one back to line them up)
		ea = append(ea, liveSound(src.LiveAudio)...)
		ea = append(append(ea, "-map", "0:v", "-map", "1:a:0"), aacArgs(opt)...)
	} else {
		ea = append(ea, "-map", "0:v")
	}
	ea = append(ea, enc.Args(s.Kbps, gop(s, s.Live), s.Live)...)
	ea = append(ea, s.outArgs()...)
	encCmd := exec.CommandContext(ctx, ff, ea...)
	media.Watched(encCmd)
	s.outTo(encCmd)
	var encErr bytes.Buffer
	encCmd.Stderr = &encErr
	ein, err := encCmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := dec.Start(); err != nil {
		return err
	}
	if err := encCmd.Start(); err != nil {
		return err
	}
	log.Printf("stream %s: RGBD %dx%d + depth %d, %s fps, %s %d kb/s, depth on %s", s.ID, W, H, DH, s.Fps, enc.Name, s.Kbps, m.Engine.Device())

	// the frames: in W x H yuv420p; out W x TH, the depth under the picture (chroma neutral there)
	ysz, csz := W*H, (W/2)*(H/2)
	in := make([]byte, ysz+2*csz)
	oy, oc := W*TH, (W/2)*(TH/2)
	out := make([]byte, oy+2*oc)
	for i := oy; i < len(out); i++ {
		out[i] = 128
	}
	for i := ysz; i < oy; i++ {
		out[i] = 16
	}
	r := bufio.NewReaderSize(dout, len(in)*2)
	budget := 1000 / s.fpsF() // ms a frame may take
	every, n := 1, int64(0)
	var depthMs float64
	t0 := time.Now()
	var loopErr error
	for {
		if _, err := io.ReadFull(r, in); err != nil {
			if err != io.EOF && err != io.ErrUnexpectedEOF {
				loopErr = err
			}
			break
		}
		if n%int64(every) == 0 {
			s.applyLook(mp.Settings(), &lookVer)
			t := time.Now()
			if err := mp.FromYUV420(in[:ysz], in[ysz:ysz+csz], in[ysz+csz:], W, H); err != nil {
				loopErr = err
				break
			}
			mp.Write(out[ysz:oy], W)
			ms := float64(time.Since(t).Microseconds()) / 1000
			if depthMs == 0 {
				depthMs = ms
			} else {
				depthMs = depthMs*0.95 + ms*0.05
			}
			// keep up: estimate every n-th frame when the model is slower than the video
			if n > 10 {
				need := int(math.Ceil(depthMs * 1.15 / budget))
				every = max(1, min(need, 4))
			}
		}
		copy(out[:ysz], in[:ysz])
		// chroma: the picture's rows, then neutral rows under it (already 128)
		copy(out[oy:oy+csz], in[ysz:ysz+csz])
		copy(out[oy+oc:oy+oc+csz], in[ysz+csz:])
		if _, err := ein.Write(out); err != nil {
			loopErr = err
			break
		}
		n++
		if n%30 == 0 {
			el := time.Since(t0).Seconds()
			s.mu.Lock()
			s.Stats.Frames, s.Stats.DepthMs, s.Stats.Every = n, math.Round(depthMs*10)/10, every
			s.Stats.Speed = math.Round(float64(n)/s.fpsF()/el*100) / 100
			s.mu.Unlock()
		}
	}
	ein.Close()
	dec.Wait()
	eerr := encCmd.Wait()
	if ctx.Err() != nil {
		return nil
	}
	switch {
	case loopErr != nil:
		return loopErr
	case eerr != nil:
		return fmt.Errorf("encoder: %v: %s", eerr, strings.TrimSpace(encErr.String()))
	case decErr.Len() > 0:
		return fmt.Errorf("decoder: %s", strings.TrimSpace(decErr.String()))
	}
	return nil
}
