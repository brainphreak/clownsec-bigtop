package depth3d

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// Engine runs 2D to 3D for Big Top's streams: the installed packages, the chosen depth size, and
// the loaded models (kept loaded: CoreML takes ~10 s to load one, so the first is loaded ahead,
// in the background, and every later stream starts at once).
type Engine struct {
	Pk *Packages

	mu    sync.Mutex
	tier  int // Distill input width (322/392/448), 0 = MiDaS, -1 = off
	rt    *Runtime
	sess  map[string]*Session // by model file
	tiers map[string]int      // each loaded model file's depth size
}

func NewEngine(pk *Packages) *Engine {
	return &Engine{Pk: pk, tier: -1, sess: map[string]*Session{}, tiers: map[string]int{}}
}

// SetTier picks the depth size (-1 = 2D to 3D off).
func (e *Engine) SetTier(t int) {
	e.mu.Lock()
	e.tier = t
	e.mu.Unlock()
}

func (e *Engine) Tier() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.tier
}

// Ready: 2D to 3D is on and its packages are here.
func (e *Engine) Ready() bool {
	t := e.Tier()
	if t < 0 || e.Pk.LibPath() == "" {
		return false
	}
	_, _, ok := e.Pk.Model(t, 16, 9)
	return ok
}

// session: the loaded model for tier and a w x h picture (loading it the first time)
func (e *Engine) session(tier, w, h int) (*Session, error) {
	m, path, ok := e.Pk.Model(tier, w, h)
	if !ok {
		return nil, errors.New("the 2D-to-3D model isn't installed")
	}
	return e.load(m, path, tier)
}

// load: a model file's session, loaded once and kept
func (e *Engine) load(m Model, path string, tier int) (*Session, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if s := e.sess[path]; s != nil {
		return s, nil
	}
	if e.rt == nil {
		lib := e.Pk.LibPath()
		if lib == "" {
			return nil, errors.New("ONNX Runtime isn't installed")
		}
		rt, err := Load(lib)
		if err != nil {
			return nil, err
		}
		rt.CacheDir = filepath.Join(e.Pk.Dir, "coreml-cache")
		rt.Units = "CPUAndGPU" // as fast as with the Neural Engine on an M4, and quicker to load
		e.rt = rt
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	t0 := time.Now()
	s, err := e.rt.NewSession(b, m.Input, m.Output, m.H, m.W, true)
	if err != nil {
		return nil, fmt.Errorf("loading %s: %w", m.File.File, err)
	}
	log.Printf("2D to 3D: %s on %s (loaded in %v)", m.File.File, s.Device, time.Since(t0).Round(100*time.Millisecond))
	e.sess[path] = s
	e.tiers[path] = tier
	return s, nil
}

// Unload frees every loaded model whose depth size isn't one of keep (the ones in use: the 3DS's,
// the browser's, the apps'). The 2D-to-3D test loads and times every installed size -- the Large
// ones too, each in the graphics memory -- and they stayed loaded after it. A model a stream is
// running waits for its picture to finish; a stream still holding a freed model gets an error
// rather than a crash (Session.Run).
func (e *Engine) Unload(keep ...int) {
	e.mu.Lock()
	var drop []*Session
	for path, s := range e.sess {
		t := e.tiers[path]
		if t == e.tier || slices.Contains(keep, t) {
			continue
		}
		delete(e.sess, path)
		delete(e.tiers, path)
		drop = append(drop, s)
	}
	e.mu.Unlock()
	for _, s := range drop {
		s.mu.Lock()
		s.Close()
		s.mu.Unlock()
	}
	if len(drop) > 0 {
		log.Printf("2D to 3D: unloaded %d depth model(s) not in use", len(drop))
	}
}

// Converter: a converter for one stream of a w x h picture into an outW x outH side-by-side frame.
func (e *Engine) Converter(w, h, outW, outH int) (*Converter, error) {
	return e.ConverterAt(e.Tier(), w, h, outW, outH)
}

// ConverterAt: the same at a given depth size (the browser has its own).
func (e *Engine) ConverterAt(t, w, h, outW, outH int) (*Converter, error) {
	if t < 0 {
		return nil, errors.New("2D to 3D is off")
	}
	s, err := e.session(t, w, h)
	if err != nil {
		return nil, err
	}
	return NewConverterSize(s, w, h, outW, outH, Defaults), nil
}

// GameConverter: Game mode's converter -- the gaming model (trained on game pictures) at the size
// GamingTier picks for the 3DS's depth size, or the usual model when it isn't installed here.
func (e *Engine) GameConverter(w, h, outW, outH int) (*Converter, error) {
	t := e.Tier()
	if g := e.Pk.GamingTier(t); g > 0 {
		if m, path, ok := e.Pk.ModelNamed("gaming", g, w, h); ok {
			s, err := e.load(m, path, g)
			if err == nil {
				return NewConverterSize(s, w, h, outW, outH, Defaults), nil
			}
			log.Printf("2D to 3D: the gaming model: %v (using the usual one)", err)
		}
	}
	return e.ConverterAt(t, w, h, outW, outH)
}

// PreloadGame loads the gaming model in the background (CoreML takes seconds to load one; a game
// stream shouldn't wait for it).
func (e *Engine) PreloadGame() {
	g := e.Pk.GamingTier(e.Tier())
	if g <= 0 || e.Pk.LibPath() == "" {
		return
	}
	go func() {
		m, path, ok := e.Pk.ModelNamed("gaming", g, 400, 224)
		if !ok {
			return
		}
		if _, err := e.load(m, path, g); err != nil {
			log.Printf("2D to 3D: the gaming model: %v", err)
		}
	}()
}

// Preload loads the widescreen models in the background (the shape most videos have): the 3DS's
// depth size and any others given (the browser's).
func (e *Engine) Preload(more ...int) {
	if !e.Ready() {
		return
	}
	go func() {
		for _, t := range append([]int{e.Tier()}, more...) {
			if t < 0 {
				continue
			}
			s, err := e.session(t, 400, 224)
			if err != nil {
				log.Printf("2D to 3D: %v", err)
				continue
			}
			// one picture through it now: DirectML builds its GPU work on the first run, which
			// held the first 2D-to-3D stream after a start for ~10 s
			t0 := time.Now()
			out := make([]float32, s.W*s.H)
			s.mu.Lock()
			err = s.Run(out)
			s.mu.Unlock()
			if err != nil {
				log.Printf("2D to 3D: warming up: %v", err)
			} else {
				log.Printf("2D to 3D: warmed up in %v", time.Since(t0).Round(100*time.Millisecond))
			}
		}
	}()
}

// Device: what runs the models ("" = nothing loaded yet).
func (e *Engine) Device() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, s := range e.sess {
		return s.Device
	}
	return ""
}

// Bench: how many frames a second the converter manages at tier on this computer (a widescreen
// 400x224 picture, generated and moving; the model's cost doesn't depend on what is in it). The
// model stays loaded afterwards.
func (e *Engine) Bench(tier, frames int) (fps float64, device string, err error) {
	const w, h = 400, 224
	s, err := e.session(tier, w, h)
	if err != nil {
		return 0, "", err
	}
	c := NewConverter(s, w, h, Defaults)
	img := make([]byte, w*h*3)
	sbs := make([]byte, 800*240*3)
	var tot time.Duration
	for i := 0; i < frames+5; i++ {
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				v := byte((x + y + i*3) & 255)
				if x > 100+i%200 && x < 180+i%200 && y > 60 && y < 160 {
					v = 255 - v
				}
				p := (y*w + x) * 3
				img[p], img[p+1], img[p+2] = v, byte(y), byte(x)
			}
		}
		t := time.Now()
		if err := c.Frame(img, sbs); err != nil {
			return 0, s.Device, err
		}
		if i >= 5 { // the first few warm the GPU up
			tot += time.Since(t)
		}
	}
	return float64(frames) / tot.Seconds(), s.Device, nil
}

// Measure: Bench, then the model unloaded again unless it was loaded before (or is the one in use):
// every installed size can be timed without all of them filling the graphics memory.
func (e *Engine) Measure(tier, frames int) (float64, error) {
	m, path, ok := e.Pk.Model(tier, 400, 224)
	if !ok {
		return 0, errors.New("the 2D-to-3D model isn't installed")
	}
	_ = m
	e.mu.Lock()
	had := e.sess[path] != nil
	e.mu.Unlock()
	fps, _, err := e.Bench(tier, frames)
	if !had {
		e.mu.Lock()
		if s := e.sess[path]; s != nil && tier != e.tier {
			delete(e.sess, path)
			delete(e.tiers, path)
			s.mu.Lock()
			s.Close()
			s.mu.Unlock()
		}
		e.mu.Unlock()
	}
	return fps, err
}

// AppNeedFps: what a depth size must manage (Bench) for the phone apps' streams: as for the 3DS --
// a stream whose eyes the computer draws (a 2560x720 picture encoded) runs at about two thirds of
// the Bench number (an M4: Small 518 benched 36 and streamed 0.97x real time, 448 benched 45: 1.9x)
const AppNeedFps = NeedFps

// NeedFps: what a depth size must manage to be picked -- a 30 fps video (the most a stream sends)
// with room for the encoder, which runs at the same time on the same computer.
const NeedFps = 40.0
