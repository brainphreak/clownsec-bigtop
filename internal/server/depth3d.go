package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/brainphreak/clownsec-bigtop/internal/appserver"
	"github.com/brainphreak/clownsec-bigtop/internal/config"
	"github.com/brainphreak/clownsec-bigtop/internal/depth3d"
	"github.com/brainphreak/clownsec-bigtop/internal/media"
)

// 2D to 3D on the setup page: download the packages, then measure which depth size this computer
// can stream with -- the whole stream (decode, convert, encode) on the built-in test clip, for an
// Old 3DS (moflex) and a New 3DS (H.264). The 3DS offers Play in 3D only where that came out at
// least config.Depth3DMin times real time.

// the depth sizes the setup downloads (Distill-Any-Depth input widths), finest first; bigger ones
// (and the Large model, tier depth3d.LargeTier+width) are used when installed (installedTiers)
var d3Tiers = []int{448, 392, 322}

// d3Max3DS: the finest depth worth it for a 3DS -- its eye is 400 wide; past ~1.5x that the depth
// adds nothing it can show (the Large model's better shapes still count)
const d3Max3DS = 644

// installedTiers: the Distill sizes installed, finest first -- by width (resolution helps the most),
// the Large model before the Small at the same width -- up to maxW wide (0 = any)
func installedTiers(st depth3d.Status, maxW int) []int {
	var out []int
	for _, t := range st.Models {
		if maxW == 0 || t%depth3d.LargeTier <= maxW {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		wi, wj := out[i]%depth3d.LargeTier, out[j]%depth3d.LargeTier
		if wi != wj {
			return wi > wj
		}
		return out[i] > out[j]
	})
	return out
}

// tierLabel: a depth size for the test's steps
func tierLabel(t int) string {
	if t == 0 {
		return "MiDaS"
	}
	return depth3d.TierLabel(t)
}

type d3Result struct {
	Tier   int     `json:"tier"` // 0 = MiDaS
	Fps    float64 `json:"fps"`  // the converter alone
	Old    float64 `json:"old"`  // whole Old 3DS stream, x real time (0 = not run)
	New    float64 `json:"new"`  // whole New 3DS stream
	Device string  `json:"device,omitempty"`
	Error  string  `json:"error,omitempty"`
}

type d3Web struct {
	Tier  int     `json:"tier"`
	Speed float64 `json:"speed"` // a browser stream, x real time
	Eye   int     `json:"eye"`   // at this eye height
}

type d3Test struct {
	Running bool       `json:"running"`
	Step    string     `json:"step,omitempty"`
	Results []d3Result `json:"results,omitempty"`
	Web     []d3Web    `json:"web,omitempty"` // the browser's sizes tried
	Error   string     `json:"error,omitempty"`
	Done    bool       `json:"done,omitempty"`
}

var d3t = struct {
	sync.Mutex
	t d3Test
}{}

// tierNum: a depth size's setting name as the engine's tier (-1: not one)
func tierNum(name string) int {
	if name == "midas" {
		return 0
	}
	if n, err := strconv.Atoi(name); err == nil && n > 0 {
		return n
	}
	return -1
}

func tierName(t int) string {
	switch t {
	case 0:
		return "midas"
	case -1:
		return ""
	}
	return strconv.Itoa(t)
}

// GET /admin/api/depth3d
func (s *Server) adDepth3D(w http.ResponseWriter, r *http.Request) {
	c := s.Cfg.Snapshot()
	old, nw := c.Conv3D()
	d3t.Lock()
	t := d3t.t
	d3t.Unlock()
	writeJSON(w, map[string]any{"packages": s.Depth3D.Pk.Status(), "setting": c.Depth3D, "fps": c.Depth3DFps,
		"old": c.Depth3DOld, "new": c.Depth3DNew, "offerOld": old, "offerNew": nw, "device": s.Depth3D.Device(),
		"test": t, "setupDone": c.SetupDone, "need": config.Depth3DMin, "platform": depth3d.Platform(),
		"web": c.Depth3DWeb, "webSpd": c.Depth3DWebSpd, "webSlow": c.Depth3DWebSlow})
}

// POST /admin/api/depth3d/install: the runtime and the setup's depth sizes, in the background
func (s *Server) adDepth3DInstall(w http.ResponseWriter, r *http.Request) {
	if !s.Depth3D.Pk.Status().Supported {
		bad(w, "2D to 3D isn't available for this computer ("+depth3d.Platform()+").")
		return
	}
	go func() {
		if err := s.Depth3D.Pk.Install(d3Tiers, false); err != nil {
			log.Printf("2D to 3D: download: %v", err)
		}
	}()
	writeJSON(w, map[string]bool{"started": true})
}

// the bigger depth models, downloaded from Settings: sharper Small sizes, and the Large model
var (
	d3MoreSmall = []int{518, 644, 770, 924, 1008, 1344}
	d3Large     = []int{depth3d.LargeTier + 448, depth3d.LargeTier + 518, depth3d.LargeTier + 644,
		depth3d.LargeTier + 770, depth3d.LargeTier + 924, depth3d.LargeTier + 1008}
)

// POST /admin/api/depth3d/more {"large": bool}: download the bigger models, then test again (the
// new ones may be picked), in the background
func (s *Server) adDepth3DMore(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Large bool `json:"large"`
	}
	readJSON(r, &in)
	st := s.Depth3D.Pk.Status()
	if !st.Supported {
		bad(w, "2D to 3D isn't available for this computer ("+depth3d.Platform()+").")
		return
	}
	tiers := append(append([]int{}, d3Tiers...), d3MoreSmall...)
	if in.Large {
		tiers = append(tiers, d3Large...)
	}
	go func() {
		if err := s.Depth3D.Pk.Install(tiers, st.MiDaS); err != nil {
			log.Printf("2D to 3D: download: %v", err)
			return
		}
		d3t.Lock()
		busy := d3t.t.Running
		if !busy {
			d3t.t = d3Test{Running: true, Step: "Getting ready"}
		}
		d3t.Unlock()
		if !busy {
			s.runDepth3DTest()
		}
	}()
	writeJSON(w, map[string]bool{"started": true})
}

// gamingFor: the gaming model's size this computer's test allows (-1 = none: MiDaS or off)
func gamingFor(tier int) int { return depth3d.GamingFor(tier) }

// gamingTier: the gaming model's size Game mode would use here (-1 = none installed)
func (s *Server) gamingTier(tier int) int {
	if s.Depth3D == nil {
		return -1
	}
	return s.Depth3D.Pk.GamingTier(tier)
}

// POST /admin/api/depth3d/gaming {"on": bool}: Game mode's gaming depth model. On: only where the
// test passed Distill (the gaming model is the same network, so it keeps up wherever Distill does;
// a computer that only manages MiDaS doesn't); its size for this computer is downloaded first if
// it isn't here (in the background: the setup page follows the download), then it's switched on.
func (s *Server) adDepth3DGaming(w http.ResponseWriter, r *http.Request) {
	var in struct {
		On bool `json:"on"`
	}
	readJSON(r, &in)
	c := s.Cfg.Snapshot()
	if !in.On {
		s.Cfg.Update(func(c *config.Config) { c.Depth3DGaming = false })
		writeJSON(w, map[string]bool{"on": false})
		return
	}
	want := depth3d.GamingFor(c.Depth3DTier())
	if want < 0 {
		bad(w, "The gaming model needs a computer fast enough for Distill-Any-Depth (Big Top's 2D-to-3D test "+
			"picked MiDaS, the lightest, here).")
		return
	}
	on := func() {
		s.Cfg.Update(func(c *config.Config) { c.Depth3DGaming = true })
		s.Depth3D.PreloadGame()
	}
	if s.Depth3D.Pk.GamingTier(c.Depth3DTier()) == want {
		on()
		writeJSON(w, map[string]bool{"on": true})
		return
	}
	go func() {
		if err := s.Depth3D.Pk.InstallGaming([]int{want}); err != nil {
			log.Printf("2D to 3D: the gaming model: %v", err)
			return
		}
		if cs := s.Cfg.Snapshot(); s.Depth3D.Pk.GamingTier(cs.Depth3DTier()) < 0 {
			log.Printf("2D to 3D: the gaming model: not in the 2D-to-3D packages yet")
			return
		}
		on()
	}()
	writeJSON(w, map[string]bool{"started": true})
}

// POST /admin/api/depth3d/test: measure, pick and save, in the background
func (s *Server) adDepth3DTest(w http.ResponseWriter, r *http.Request) {
	d3t.Lock()
	if d3t.t.Running {
		d3t.Unlock()
		bad(w, "The test is already running.")
		return
	}
	d3t.t = d3Test{Running: true, Step: "Getting ready"}
	d3t.Unlock()
	go s.runDepth3DTest()
	writeJSON(w, map[string]bool{"started": true})
}

// POST /admin/api/depth3d/off
func (s *Server) adDepth3DOff(w http.ResponseWriter, r *http.Request) {
	s.Cfg.Update(func(c *config.Config) { c.Depth3D, c.Depth3DFps, c.Depth3DOld, c.Depth3DNew = "", 0, 0, 0 })
	s.Depth3D.SetTier(-1)
	writeJSON(w, map[string]bool{"ok": true})
}

// POST /admin/api/setup/done: the first-run setup was finished (or skipped)
func (s *Server) adSetupDone(w http.ResponseWriter, r *http.Request) {
	s.Cfg.Update(func(c *config.Config) { c.SetupDone = true })
	writeJSON(w, map[string]bool{"ok": true})
}

func d3Step(f string, a ...any) {
	d3t.Lock()
	d3t.t.Step = fmt.Sprintf(f, a...)
	d3t.Unlock()
}

func (s *Server) runDepth3DTest() {
	res, pick, err := s.depth3DTest()
	d3t.Lock()
	d3t.t.Results = res
	d3t.Unlock()
	finish := func(e error) {
		d3t.Lock()
		d3t.t.Running, d3t.t.Done, d3t.t.Step = false, true, ""
		if e != nil {
			d3t.t.Error = e.Error()
		}
		d3t.Unlock()
	}
	if err != nil {
		log.Printf("2D to 3D test: %v", err)
		finish(err)
		return
	}
	s.Cfg.Update(func(c *config.Config) {
		c.Depth3DTests = nil // every size measured: Settings can pick one by hand
		for _, r := range res {
			if r.Error == "" && r.Fps > 0 {
				c.Depth3DTests = append(c.Depth3DTests, config.Depth3DTier{Tier: tierName(r.Tier), Fps: r.Fps, Old: r.Old, New: r.New})
			}
		}
		c.Depth3D, c.Depth3DFps, c.Depth3DOld, c.Depth3DNew = tierName(pick.Tier), pick.Fps, pick.Old, pick.New
		c.Depth3DWeb, c.Depth3DWebSpd, c.Depth3DWebSlow = "", 0, false
		if pick.Tier < 0 {
			c.Depth3DFps, c.Depth3DOld, c.Depth3DNew = 0, 0, 0
		}
	})
	s.Depth3D.SetTier(pick.Tier)
	log.Printf("2D to 3D test: picked %q (converter %.0f fps, Old 3DS %.2fx, New 3DS %.2fx)",
		tierName(pick.Tier), pick.Fps, pick.Old, pick.New)
	if pick.Tier >= 0 {
		// the browser: bigger eyes and a heavier encode -- its own size, from the 3DS's down
		wt, wspd, eye, ok, tried := s.depth3DWebTest(pick.Tier)
		d3t.Lock()
		d3t.t.Web = tried
		d3t.Unlock()
		s.Cfg.Update(func(c *config.Config) {
			c.Depth3DWeb, c.Depth3DWebSpd, c.Depth3DWebEye, c.Depth3DWebSlow = tierName(wt), wspd, eye, wspd > 0 && !ok
		})
		log.Printf("2D to 3D test: the browser uses %q at %dp (%.2fx)", tierName(wt), eye, wspd)
	}
	d3Step("Timing every depth model for the phone apps")
	s.MeasureDepthModels()
	finish(nil)
}

var measuring sync.Mutex

// MeasureDepthModels times every installed depth size (each loaded, timed and unloaded again) and
// keeps the numbers: the phone apps are offered only the ones that keep up here. Run after the
// 2D-to-3D test, and at start when a setup from before has none.
func (s *Server) MeasureDepthModels() {
	if !measuring.TryLock() {
		return
	}
	defer measuring.Unlock()
	sp := map[string]float64{}
	for _, t := range installedTiers(s.Depth3D.Pk.Status(), 0) {
		fps, err := s.Depth3D.Measure(t, 10)
		if err != nil {
			log.Printf("2D to 3D: timing %s: %v", tierLabel(t), err)
			continue
		}
		sp[tierName(t)] = fps
		log.Printf("2D to 3D: %s manages %.0f frames a second here", tierLabel(t), fps)
	}
	s.Cfg.Update(func(c *config.Config) { c.Depth3DSpeeds = sp })
	s.appStreamTest()
	// every size was loaded to be timed: keep only the ones in use
	c := s.Cfg.Snapshot()
	app, _ := s.AppPick()
	keep := []int{c.Depth3DTier(), c.Depth3DWebTier(), app}
	if c.Depth3DGaming {
		keep = append(keep, s.Depth3D.Pk.GamingTier(c.Depth3DTier()))
	}
	s.Depth3D.Unload(keep...)
}

// appStreamTest: the phone apps' 2D made 3D live -- their own stream (depth, eyes drawn side by
// side, encoded) on the HEVC test clip, eyes 1080p then 720p, the sharpest depth size first: the
// first that keeps up is kept (AppPick). Picture first: on glasses a sharper picture shows more than
// a finer depth. Skipped while someone watches 2D made 3D (the old result stays).
func (s *Server) appStreamTest() {
	cands := s.AppTiers()
	if s.AppStreamSpeed == nil || len(cands) == 0 {
		return
	}
	need := webMinHEVC
	path, err := s.Media.SpeedClipHEVC()
	if err != nil {
		need = webMin
		if path, err = s.Media.SpeedClip(); err != nil {
			return
		}
	}
	m, err := s.Media.Probe(path)
	if err != nil {
		return
	}
	save := func(t, h int, spd float64) {
		log.Printf("2D to 3D for the apps: %s with %dp eyes (%.2fx real time)", tierLabel(t), h, spd)
		s.Cfg.Update(func(c *config.Config) { c.AppTier, c.AppEyeH = tierName(t), h })
	}
	for _, eye := range []int{1080, 720} {
		for _, t := range cands {
			spd, err := s.AppStreamSpeed(path, m, t, eye, need)
			if err != nil {
				log.Printf("2D to 3D app stream test %s at %dp: %v", tierLabel(t), eye, err)
				if errors.Is(err, appserver.ErrStreamBusy) {
					return
				}
				continue
			}
			log.Printf("2D to 3D app stream test: %s at %dp: %.2fx", tierLabel(t), eye, spd)
			if spd >= need {
				save(t, eye, spd)
				return
			}
		}
	}
	save(cands[len(cands)-1], 720, 0) // nothing keeps up: the lightest, the smaller picture
}

// AppPick: the apps' stream test result (-1, 0: not tested)
func (s *Server) AppPick() (int, int) {
	c := s.Cfg.Snapshot()
	if c.AppTier == "" || c.AppEyeH <= 0 {
		return -1, 0
	}
	return tierNum(c.AppTier), c.AppEyeH
}

// AppTiers: the installed depth sizes that keep up for the phone apps, sharpest first (nil: not
// timed yet -- every size is offered).
func (s *Server) AppTiers() []int {
	c := s.Cfg.Snapshot()
	if len(c.Depth3DSpeeds) == 0 {
		return nil
	}
	// a smaller model of the same kind is never slower: one that keeps up vouches for those below it
	// (a single short timing can come out low)
	fastest := map[bool]int{} // Large or not -> the widest that keeps up
	for n, f := range c.Depth3DSpeeds {
		if t := tierNum(n); t > 0 && f >= depth3d.AppNeedFps {
			l := t >= depth3d.LargeTier
			fastest[l] = max(fastest[l], t%depth3d.LargeTier)
		}
	}
	var out []int
	for _, t := range installedTiers(s.Depth3D.Pk.Status(), 0) {
		if t%depth3d.LargeTier <= fastest[t >= depth3d.LargeTier] {
			out = append(out, t)
		}
	}
	if len(out) == 0 { // nothing keeps up: the fastest, rather than nothing
		best, bf := -1, 0.0
		for n, f := range c.Depth3DSpeeds {
			if t := tierNum(n); t > 0 && f > bf {
				best, bf = t, f
			}
		}
		if best > 0 {
			out = []int{best}
		}
	}
	return out
}

// depth3DTest: each installed size, finest first, until one streams fast enough for both kinds of
// 3DS (else the best for either); MiDaS (downloaded then) when no Distill size can.
func (s *Server) depth3DTest() ([]d3Result, d3Result, error) {
	none := d3Result{Tier: -1}
	if !s.Media.Available() {
		return nil, none, fmt.Errorf("FFmpeg isn't installed on this computer")
	}
	path, err := s.Media.SpeedClip()
	if err != nil {
		return nil, none, err
	}
	m, err := s.Media.Probe(path)
	if err != nil {
		return nil, none, err
	}
	j := media.Job{Path: path, Media: m, Audio: -1, Burn: -1}
	ctx := context.Background()
	var results []d3Result
	var best d3Result
	best.Tier = -1
	score := func(r d3Result) int { // both kinds > Old 3DS > New 3DS
		n := 0
		if r.Old >= config.Depth3DMin {
			n += 2
		}
		if r.New >= config.Depth3DMin {
			n++
		}
		return n
	}
	try := func(tier int) d3Result {
		r := d3Result{Tier: tier}
		name := tierLabel(tier)
		d3Step("Loading the %s model (the first load can take a while)", name)
		prev := s.Depth3D.Tier()
		s.Depth3D.SetTier(tier)
		defer s.Depth3D.SetTier(prev)
		frames := 120
		if tier > depth3d.LargeTier {
			frames = 30 // the Large model: a few seconds is enough to tell
		}
		r.Fps, r.Device, err = s.Depth3D.Bench(tier, frames)
		if err != nil {
			r.Error = err.Error()
			return r
		}
		if r.Fps < 12 { // can't keep up with film even with depth and eyes overlapping (at most 2x)
			return r
		}
		conv := func(w, h, ow, oh int) (media.Converter3D, error) { return s.Depth3D.Converter(w, h, ow, oh) }
		dur := int64(media.SpeedClipMs)
		if s.Media.MoflexEncoder() != "" {
			d3Step("Old 3DS stream with %s", name)
			if r.Old, err = s.Media.Speed3D(ctx, j, true, conv, dur, 60*time.Second); err != nil {
				r.Error = err.Error()
			}
		}
		d3Step("New 3DS stream with %s", name)
		if r.New, err = s.Media.Speed3D(ctx, j, false, conv, dur, 60*time.Second); err != nil && r.Error == "" {
			r.Error = err.Error()
		}
		return r
	}
	st := s.Depth3D.Pk.Status()
	for _, t := range installedTiers(st, d3Max3DS) {
		r := try(t)
		results = append(results, r)
		if score(r) > score(best) {
			best = r
		}
		if score(r) == 3 {
			break
		}
	}
	if score(best) == 0 { // no Distill size can: MiDaS, the light one
		if !st.MiDaS {
			d3Step("Downloading MiDaS (the lighter model)")
			if err := s.Depth3D.Pk.Install(d3Tiers, true); err != nil {
				return results, none, err
			}
		}
		r := try(0)
		results = append(results, r)
		if score(r) > 0 {
			best = r
		}
	}
	if score(best) == 0 {
		// nothing fast enough: keep the size that came closest, so a 3DS can still turn 2D to 3D
		// on by hand (it warns that this computer tested too slow); none ran at all = off
		best = none
		for _, r := range results {
			if r.Error == "" && r.Fps > 0 && (best.Tier < 0 || max(r.Old, r.New) > max(best.Old, best.New)) {
				best = r
			}
		}
	}
	return results, best, nil
}

// webMin: what a browser stream must manage on the test clip. The clip is H.264; a real film is
// often HEVC, and the browser's bigger eyes take every core while FFmpeg decodes it -- measured on
// an M4, a 1080p HEVC film streamed at ~0.6x the clip's speed (448: 1.42x on the clip, 0.85x on the
// film; 392 streamed the film at full speed). The 3DS streams are far less affected (1.68x / 1.33x).
const webMin = 2.0

// webMinHEVC: the same measured on the 10-bit HEVC clip (the decode's cost is in the number): the
// 3DS's margin
const webMinHEVC = config.Depth3DMin

// depth3DWebTest: the browser's 2D to 3D -- the biggest picture (WebEyeHeights) at which some
// installed depth size keeps up, and at it the finest such size (else the fastest tried). Picture
// first: the browser shows up to 1080p per eye, where a sharper picture shows more than a finer depth.
// ok: the size returned reached the clip's bar (else it is only the fastest tried).
func (s *Server) depth3DWebTest(from int) (int, float64, int, bool, []d3Web) {
	// the HEVC clip: what a real film costs to decode, so a small margin is enough; else the H.264
	// clip and the old margin
	need := webMinHEVC
	d3Step("Making the HEVC test clip")
	path, err := s.Media.SpeedClipHEVC()
	if err != nil {
		log.Printf("2D to 3D browser test: no HEVC clip (%v): the H.264 one", err)
		need = webMin
		if path, err = s.Media.SpeedClip(); err != nil {
			return from, 0, 0, false, nil
		}
	}
	m, err := s.Media.Probe(path)
	if err != nil {
		return from, 0, 0, false, nil
	}
	st := s.Depth3D.Pk.Status()
	cand := installedTiers(st, 0)
	if st.MiDaS || from == 0 {
		cand = append(cand, 0)
	}
	var tried []d3Web
	benched := map[int]float64{}
	best, bestSpd, bestEye := from, 0.0, media.WebEyeHeights[len(media.WebEyeHeights)-1]
	for _, eye := range media.WebEyeHeights {
		for _, t := range cand {
			name := tierLabel(t)
			fps, ok := benched[t]
			if !ok {
				d3Step("Loading the %s model", name)
				f, _, err := s.Depth3D.Bench(t, 10) // loaded before the timing (CoreML: ~10 s)
				if err != nil {
					log.Printf("2D to 3D browser test %s: %v", name, err)
					f = -1
				}
				benched[t], fps = f, f
			}
			if fps < 12 { // failed, or too slow for film even overlapped: not worth a stream test
				continue
			}
			d3Step("Browser stream at %dp with %s", eye, name)
			tt := t
			conv := func(w, h, ow, oh int) (media.Converter3D, error) { return s.Depth3D.ConverterAt(tt, w, h, ow, oh) }
			spd, err := s.Media.SpeedWeb3D(context.Background(), m, path, conv, eye, int64(media.SpeedClipMs), 60*time.Second, s.DataDir)
			if err != nil {
				log.Printf("2D to 3D browser test %s at %dp: %v", name, eye, err)
				continue
			}
			tried = append(tried, d3Web{t, spd, eye})
			if spd > bestSpd {
				best, bestSpd, bestEye = t, spd, eye
			}
			if spd >= need {
				return t, spd, eye, true, tried
			}
			if fps > 4*24*need {
				break // the depth was far from the limit: the picture is too big here, not the model
			}
		}
	}
	return best, bestSpd, bestEye, false, tried
}

// depth3DModels: the depth sizes installed, finest first, with their names (Settings' choices)
func (s *Server) depth3DModels() []map[string]string {
	if s.Depth3D == nil {
		return nil
	}
	st := s.Depth3D.Pk.Status()
	var out []map[string]string
	for _, t := range installedTiers(st, 0) {
		out = append(out, map[string]string{"tier": tierName(t), "label": tierLabel(t)})
	}
	if st.MiDaS {
		out = append(out, map[string]string{"tier": "midas", "label": "MiDaS (lightest)"})
	}
	return out
}

func hasTier(s []int, t int) bool {
	for _, x := range s {
		if x == t {
			return true
		}
	}
	return false
}
