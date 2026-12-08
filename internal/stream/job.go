package stream

// Conversions: a 2D video made 3D in full, ahead of time, as fast as the computer manages (no need
// to keep up with playing, so any depth model at any size will do -- the best take hours). The
// result is a full side-by-side MP4 in the data folder; from then on the video plays in 3D from it.
// One conversion runs at a time (each uses the whole GPU); the queue is kept on disk, and one
// stopped by a restart starts again.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/brainphreak/clownsec-bigtop/internal/media"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Job: one conversion.
type Job struct {
	ID     string `json:"id"`
	Item   string `json:"item"` // the library item
	Name   string `json:"name"`
	Tier   int    `json:"tier"`   // depth model (depth3d tier)
	Height int    `json:"height"` // eye height (0 = the video's)
	Look   Look   `json:"look"`
	Out    string `json:"out,omitempty"` // the finished file

	State    string  `json:"state"`    // queued, running, done, failed
	Progress float64 `json:"progress"` // 0..1
	Speed    float64 `json:"speed"`    // x real time
	EtaSec   int     `json:"eta"`
	Err      string  `json:"error,omitempty"`
	Added    int64   `json:"added"`
	Finished int64   `json:"finished,omitempty"`
	DepthMs  float64 `json:"depthMs,omitempty"` // a frame's time in each stage (where the time goes)
	EyesMs   float64 `json:"eyesMs,omitempty"`
	Stages   string  `json:"stages,omitempty"`
	Paused   bool    `json:"paused,omitempty"` // waiting while someone watches live 3D (the graphics chip is theirs)
	W        int     `json:"w,omitempty"`      // the result: frame size
	H        int     `json:"h,omitempty"`
}

// Jobs: the queue.
type Jobs struct {
	M       *Manager
	Dir     string                            // where results go
	Resolve func(item string) (Source, error) // an item's file

	mu     sync.Mutex
	path   string
	list   []*Job
	cancel map[string]context.CancelFunc
	wake   chan struct{}
}

func NewJobs(m *Manager, dataDir string, resolve func(string) (Source, error)) *Jobs {
	j := &Jobs{M: m, Dir: filepath.Join(dataDir, "3d"), Resolve: resolve, path: filepath.Join(dataDir, "jobs.json"),
		cancel: map[string]context.CancelFunc{}, wake: make(chan struct{}, 1)}
	os.MkdirAll(j.Dir, 0o755)
	if b, err := os.ReadFile(j.path); err == nil {
		json.Unmarshal(b, &j.list)
	}
	for _, x := range j.list {
		if x.State == "running" {
			x.State = "queued" // stopped by a restart: again from the start
		}
	}
	go j.run()
	return j
}

func (j *Jobs) save() {
	b, _ := json.MarshalIndent(j.list, "", " ")
	tmp := j.path + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		os.Rename(tmp, j.path)
	}
}

// List: every job, queued first-come first.
func (j *Jobs) List() []Job {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := make([]Job, len(j.list))
	for i, x := range j.list {
		out[i] = *x
	}
	return out
}

// Done: the item's finished conversion (the newest), if any.
func (j *Jobs) Done(item string) *Job {
	j.mu.Lock()
	defer j.mu.Unlock()
	var best *Job
	for _, x := range j.list {
		if x.Item == item && x.State == "done" && (best == nil || x.Finished > best.Finished) {
			if _, err := os.Stat(x.Out); err == nil {
				c := *x
				best = &c
			}
		}
	}
	return best
}

// ForItems: each item's conversion state ("queued", "running", "done", ...), for the library.
func (j *Jobs) ForItems() map[string]Job {
	j.mu.Lock()
	defer j.mu.Unlock()
	m := map[string]Job{}
	for _, x := range j.list {
		if c, ok := m[x.Item]; ok && c.State == "done" && x.State != "done" {
			// a finished one stays what the item shows while a new one is made (it still plays)
			if x.State != "running" && x.State != "queued" {
				continue
			}
		}
		m[x.Item] = *x
	}
	return m
}

// Add queues a conversion.
func (j *Jobs) Add(item, name string, tier, height int, look Look) Job {
	b := make([]byte, 6)
	rand.Read(b)
	x := &Job{ID: hex.EncodeToString(b), Item: item, Name: name, Tier: tier, Height: height, Look: look,
		State: "queued", Added: time.Now().Unix()}
	j.mu.Lock()
	j.list = append(j.list, x)
	j.save()
	j.mu.Unlock()
	select {
	case j.wake <- struct{}{}:
	default:
	}
	return *x
}

// Remove stops a job (running or queued) and forgets it; withFile: its result is deleted too.
func (j *Jobs) Remove(id string, withFile bool) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	for i, x := range j.list {
		if x.ID != id {
			continue
		}
		if c := j.cancel[id]; c != nil {
			c()
		}
		if withFile && x.Out != "" {
			os.Remove(x.Out)
		}
		j.list = append(j.list[:i], j.list[i+1:]...)
		j.save()
		return true
	}
	return false
}

func (j *Jobs) next() *Job {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, x := range j.list {
		if x.State == "queued" {
			x.State, x.Err, x.Progress = "running", "", 0
			j.save()
			return x
		}
	}
	return nil
}

func (j *Jobs) run() {
	for {
		x := j.next()
		if x == nil {
			<-j.wake
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		j.mu.Lock()
		j.cancel[x.ID] = cancel
		j.mu.Unlock()
		t0 := time.Now()
		err := j.convert(ctx, x)
		removed := ctx.Err() != nil // (before cancel below, which would make every job look removed)
		cancel()
		j.mu.Lock()
		delete(j.cancel, x.ID)
		switch {
		case removed:
		case err != nil:
			x.State, x.Err = "failed", err.Error()
			log.Printf("3D conversion of %s failed: %v", x.Name, err)
		default:
			x.State, x.Progress, x.EtaSec, x.Finished = "done", 1, 0, time.Now().Unix()
			log.Printf("3D conversion of %s done in %s (%.2fx real time): %s", x.Name, time.Since(t0).Round(time.Second), x.Speed, x.Out)
		}
		j.save()
		j.mu.Unlock()
	}
}

func (j *Jobs) update(x *Job, f func()) {
	j.mu.Lock()
	f()
	j.mu.Unlock()
}

// hevcArgs: the result's picture -- HEVC where the computer has a hardware encoder for it (half
// the size of H.264 for the same picture; iPhones, Androids and TVs all play it), else H.264.
func hevcArgs(enc Encoder, kbps int) []string {
	b, mx, buf := fmt.Sprintf("%dk", kbps), fmt.Sprintf("%dk", kbps*3/2), fmt.Sprintf("%dk", kbps*2)
	switch enc.Name {
	case "h264_nvenc":
		return []string{"-c:v", "hevc_nvenc", "-preset", "p6", "-rc", "vbr", "-b:v", b, "-maxrate", mx, "-bufsize", buf, "-profile:v", "main", "-tag:v", "hvc1"}
	case "h264_videotoolbox":
		return []string{"-c:v", "hevc_videotoolbox", "-b:v", b, "-maxrate", mx, "-bufsize", buf, "-allow_sw", "1", "-tag:v", "hvc1"}
	case "h264_amf":
		return []string{"-c:v", "hevc_amf", "-quality", "quality", "-rc", "vbr_peak", "-b:v", b, "-maxrate", mx, "-tag:v", "hvc1"}
	case "h264_qsv":
		return []string{"-c:v", "hevc_qsv", "-preset", "slower", "-b:v", b, "-maxrate", mx, "-bufsize", buf, "-tag:v", "hvc1"}
	}
	return []string{"-c:v", "libx264", "-preset", "medium", "-crf", "19", "-maxrate", fmt.Sprintf("%dk", kbps*3), "-bufsize", fmt.Sprintf("%dk", kbps*4), "-profile:v", "high"}
}

// mp4Audio: tracks an MP4 can carry as they are
var mp4Audio = map[string]bool{"aac": true, "ac3": true, "eac3": true, "mp3": true, "alac": true}

func (j *Jobs) convert(ctx context.Context, x *Job) error {
	m := j.M
	if m.Engine == nil || !m.Engine.Ready() {
		return errors.New("2D to 3D isn't set up (the depth model isn't installed)")
	}
	src, err := j.Resolve(x.Item)
	if err != nil {
		return err
	}
	md := src.Media
	if md == nil || md.Video < 0 || md.W <= 0 {
		return errors.New("no picture in this file")
	}
	ff := m.FFmpeg()
	if ff == "" {
		return errors.New("FFmpeg isn't installed")
	}
	num, den := 24000, 1001
	if md.FpsNum > 0 && md.FpsDen > 0 {
		num, den = md.FpsNum, md.FpsDen
	}
	fps := float64(num) / float64(den)
	W, H := size(md.W, md.H, md.SAR, x.Height)
	for !h264OK(2*W, H) {
		W, H = size(md.W, md.H, md.SAR, H-H/8)
	}
	conv, err := m.Engine.ConverterAt(x.Tier, W, H, 2*W, H)
	if err != nil {
		return err
	}
	conv.S.Strength, conv.S.Conv, conv.S.Edge = x.Look.Strength, x.Look.Conv, max(0, x.Look.Edge)
	if x.Look.Swap {
		conv.S.Strength = -conv.S.Strength
	}
	enc := PickEncoder(ff)
	// a stored copy: more than a stream's 0.15 bits a pixel (HEVC: as good as H.264 at ~2x)
	kbps := int(float64(2*W*H) * fps * 0.12 / 1000)
	kbps = max(6000, min(kbps, 80000))

	os.MkdirAll(j.Dir, 0o755)
	out := filepath.Join(j.Dir, fmt.Sprintf("%s-%d-%dp-%s.mp4", x.Item, x.Tier, H, x.ID))
	part := out + ".part.mp4"
	defer os.Remove(part)

	da := append([]string{"-hide_banner", "-nostdin", "-v", "error"}, media.InputArgs(src.Path, 0)...)
	chain := fmt.Sprintf("fps=%d/%d,scale=%d:%d:flags=bicubic,setsar=1", num, den, W, H)
	if md.Interl {
		chain = "yadif," + chain
	}
	da = append(da, "-map", fmt.Sprintf("0:%d", md.Video), "-vf", chain, "-an", "-sn", "-dn",
		"-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1")
	dec := exec.CommandContext(ctx, ff, da...)
	media.Watched(dec)
	var decErr bytes.Buffer
	dec.Stderr = &decErr
	dout, err := dec.StdoutPipe()
	if err != nil {
		return err
	}
	ea := []string{"-hide_banner", "-nostdin", "-v", "error", "-y",
		"-f", "rawvideo", "-pix_fmt", "rgb24", "-s", fmt.Sprintf("%dx%d", 2*W, H), "-framerate", fmt.Sprintf("%d/%d", num, den), "-i", "pipe:0",
		"-i", src.Path, "-map", "0:v", "-vf", "format=yuv420p"}
	ea = append(ea, hevcArgs(enc, kbps)...)
	// sound: a stereo AAC every device plays, then the film's own tracks where MP4 can hold them
	ai := audioIndex(src, Options{Audio: -1})
	na := 0
	if ai >= 0 {
		ea = append(ea, "-map", fmt.Sprintf("1:%d", ai), fmt.Sprintf("-c:a:%d", na), "aac", fmt.Sprintf("-b:a:%d", na), "192k", fmt.Sprintf("-ac:a:%d", na), "2")
		na++
		for _, t := range md.Audio {
			if mp4Audio[t.Codec] && (t.Channels > 2 || t.Index != ai) {
				ea = append(ea, "-map", fmt.Sprintf("1:%d", t.Index), fmt.Sprintf("-c:a:%d", na), "copy")
				if t.Lang != "" {
					ea = append(ea, fmt.Sprintf("-metadata:s:a:%d", na), "language="+t.Lang)
				}
				na++
			}
		}
		ea = append(ea, media.Shortest(ff)...)
	}
	ea = append(ea, "-metadata", "title="+x.Name+" (3D)", "-metadata:s:v:0", "stereo_mode=left_right",
		"-movflags", "+faststart", "-f", "mp4", part)
	encCmd := exec.CommandContext(ctx, ff, ea...)
	media.Watched(encCmd)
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
		dec.Process.Kill()
		dec.Wait()
		return err
	}
	log.Printf("3D conversion of %s: eyes %dx%d at %.3f fps, depth tier %d on %s, %s %d kb/s -> %s",
		x.Name, W, H, fps, x.Tier, m.Engine.Device(), enc.Name, kbps, out)

	total := float64(md.DurMs) / 1000 * fps
	r := bufio.NewReaderSize(dout, W*H*3*2)
	t0 := time.Now()
	var st pipeStats
	var paused time.Duration
	_, loopErr := pipeFrames(ctx, r, conv, W, H, &st, func(n int64) {
		if n%24 == 0 && m.DepthBusy() {
			// live viewing comes first: a conversion beside it would make it stutter
			t := time.Now()
			j.update(x, func() { x.Paused = true })
			log.Printf("3D conversion of %s: paused while a video plays in 3D", x.Name)
			for m.DepthBusy() && ctx.Err() == nil {
				time.Sleep(time.Second)
			}
			paused += time.Since(t)
			j.update(x, func() { x.Paused = false })
			log.Printf("3D conversion of %s: going on", x.Name)
		}
		if n%48 != 0 || n == 0 {
			return
		}
		sp := float64(n) / fps / (time.Since(t0) - paused).Seconds()
		j.update(x, func() {
			x.Speed = math.Round(sp*100) / 100
			x.DepthMs = math.Round(math.Float64frombits(st.depth.Load())*10) / 10
			x.EyesMs = math.Round(math.Float64frombits(st.eyes.Load())*10) / 10
			x.Stages = st.String()
			if total > 0 {
				x.Progress = math.Min(float64(n)/total, 0.999)
				x.EtaSec = int((total - float64(n)) / fps / math.Max(sp, 0.001))
			}
		})
	}, func(sbs []byte) error {
		_, err := ein.Write(sbs)
		return err
	})
	ein.Close()
	derr := dec.Wait()
	eerr := encCmd.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	switch {
	case loopErr != nil:
		return loopErr
	case eerr != nil:
		return fmt.Errorf("encoder: %v: %s", eerr, strings.TrimSpace(encErr.String()))
	case derr != nil:
		return fmt.Errorf("decoder: %v: %s", derr, strings.TrimSpace(decErr.String()))
	}
	if err := os.Rename(part, out); err != nil {
		return err
	}
	j.update(x, func() { x.Out, x.W, x.H = out, 2*W, H })
	return nil
}
