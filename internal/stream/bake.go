package stream

// Baked streams: the 3D view drawn into the picture here, for players that can only show a plain
// video -- an iPhone (Safari puts only a <video> full screen, never a page's WebGL), VR players like
// Skybox / DeoVR / Moon Player, a TV. As Big Top does for the iPhone.
//
//   - a 3D file: FFmpeg cuts the eyes out of its layout and lays them out as asked;
//   - 2D to 3D: Big Top's CPU converter (depth3d.Converter) draws a full side-by-side frame, and the
//     same FFmpeg filter lays it out as asked.

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/brainphreak/clownsec-bigtop/internal/media"
	"log"
	"math"
	"os/exec"
	"strings"
	"time"
)

// Bake values: what the picture becomes.
var bakes = map[string]bool{"fsbs": true, "hsbs": true, "ou": true, "anaglyph": true, "2d": true}

// eyeAspect: one eye's shape (width / height) for a source layout of a sw x sh frame.
func eyeAspect(layout string, sw, sh int, sar float64) float64 {
	if sar <= 0 {
		sar = 1
	}
	w, h := float64(sw)*sar, float64(sh)
	switch layout {
	case "fsbs":
		return w / 2 / h
	case "fou":
		return w / (h / 2)
	}
	return w / h // 2D, half SBS, half OU: the eye is the whole frame's shape
}

// bakeSize: the eye size for a bake at height h (0 = the source eye's), and the frame it makes.
func bakeSize(bake string, ar float64, h int) (ew, eh, fw, fh int) {
	eh = h / 4 * 4
	ew = int(float64(eh)*ar+0.5) / 4 * 4
	switch bake {
	case "fsbs":
		return ew, eh, 2 * ew, eh
	}
	return ew, eh, ew, eh
}

// bakeGraph: an FFmpeg filter graph from input label in (layout lay) to [v]: the eyes ew x eh, laid
// out as bake asks.
func bakeGraph(in, lay, bake string, ew, eh int, pre string) string {
	var cut string
	switch lay {
	case "fou", "hou":
		cut = fmt.Sprintf("%s%ssplit[a][b];[a]crop=iw:ih/2:0:0[l0];[b]crop=iw:ih/2:0:ih/2[r0]", in, pre)
	default: // fsbs, hsbs
		cut = fmt.Sprintf("%s%ssplit[a][b];[a]crop=iw/2:ih:0:0[l0];[b]crop=iw/2:ih:iw/2:0[r0]", in, pre)
	}
	sc := func(w, h int) string {
		return fmt.Sprintf("[l0]scale=%d:%d:flags=bicubic,setsar=1[l];[r0]scale=%d:%d:flags=bicubic,setsar=1[r]", w, h, w, h)
	}
	switch bake {
	case "hsbs":
		return cut + ";" + sc(ew/2, eh) + ";[l][r]hstack[v]"
	case "ou":
		return cut + ";" + sc(ew, eh/2) + ";[l][r]vstack[v]"
	case "anaglyph":
		return cut + ";" + sc(ew, eh) + ";[l][r]hstack,stereo3d=sbsl:arcd[v]"
	case "2d": // the left eye alone
		return cut + ";" + sc(ew, eh) + ";[r]nullsink;[l]null[v]"
	}
	return cut + ";" + sc(ew, eh) + ";[l][r]hstack[v]"
}

// planBake sizes a baked stream (s.W x s.H = the frame sent).
func (s *Session) planBake(src Source, opt Options) error {
	if !bakes[opt.Bake] {
		return fmt.Errorf("unknown 3D view %q", opt.Bake)
	}
	lay := opt.Layout
	if opt.Depth {
		lay = "2d"
	}
	var ar float64
	var srcEyeH int
	if src.Live != nil { // the screen, fitted into 16:9 (plan)
		ar, srcEyeH = float64(s.W)/float64(s.H), s.H
	} else {
		md := src.Media
		ar, srcEyeH = eyeAspect(lay, md.W, md.H, md.SAR), md.H
		if lay == "fou" {
			srcEyeH = md.H / 2
		}
	}
	h := opt.Height
	if h <= 0 || h > srcEyeH {
		h = srcEyeH
	}
	for {
		ew, eh, fw, fh := bakeSize(opt.Bake, ar, h)
		if h264OK(fw, fh) && (!opt.Depth || h264OK(2*ew, eh)) {
			s.W, s.H, s.DepthH = fw, fh, 0
			s.eyeW, s.eyeH = ew, eh
			break
		}
		h -= h / 8
	}
	s.Baked = opt.Bake
	fps := s.fpsF()
	kbps := int(float64(s.W*s.H) * fps * 0.15 / 1000)
	s.Kbps = max(3000, min(kbps, 60000))
	return nil
}

// runBakedFile: a 3D file laid out as asked, in one FFmpeg.
func (m *Manager) runBakedFile(ctx context.Context, s *Session, src Source, opt Options, ff string, enc Encoder) error {
	a := []string{"-hide_banner", "-nostdin", "-v", "error"}
	a = append(a, input(src, opt)...)
	pre := fmt.Sprintf("fps=%s,", s.Fps)
	if src.Media.Interl {
		pre = "yadif," + pre
	}
	g := bakeGraph(fmt.Sprintf("[0:%d]", src.Media.Video), opt.Layout, opt.Bake, s.eyeW, s.eyeH, pre)
	a = append(a, "-filter_complex", g+";[v]format=yuv420p[vo]", "-map", "[vo]")
	if ai := audioIndex(src, opt); ai >= 0 {
		a = append(a, "-map", fmt.Sprintf("0:%d", ai), "-c:a", "aac", "-b:a", "192k", "-ac", "2")
	}
	a = append(a, enc.Args(s.Kbps, gop(s, false), false)...)
	a = append(a, hlsArgs(s.Dir, false)...)
	cmd := exec.CommandContext(ctx, ff, a...)
	var errb bytes.Buffer
	cmd.Stderr = &errb
	log.Printf("stream %s: baked %s from %s, %dx%d, %s %d kb/s", s.ID, opt.Bake, opt.Layout, s.W, s.H, enc.Name, s.Kbps)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(errb.String()))
	}
	return nil
}

// runBaked3D: 2D to 3D with the eyes drawn here (Big Top's converter), laid out as asked.
func (m *Manager) runBaked3D(ctx context.Context, s *Session, src Source, opt Options, ff string, enc Encoder) error {
	if m.Engine == nil || !m.Engine.Ready() {
		return errors.New("2D to 3D isn't set up (the depth model isn't installed)")
	}
	tier := opt.Tier
	if tier < 0 {
		tier = m.Engine.Tier()
	}
	W, H := s.eyeW, s.eyeH
	conv, err := m.Engine.ConverterAt(tier, W, H, 2*W, H)
	if err != nil {
		return err
	}
	lookVer := 0
	s.mu.Lock()
	s.Stats.Device, s.Stats.Every = m.Engine.Device(), 1
	s.mu.Unlock()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	da := []string{"-hide_banner", "-nostdin", "-v", "error"}
	da = append(da, input(src, opt)...)
	chain := fmt.Sprintf("fps=%s,scale=%d:%d:flags=bicubic,setsar=1", s.Fps, W, H)
	vmap := "0:v:0"
	if src.Live != nil {
		chain = fmt.Sprintf("fps=%s,scale=%d:%d:force_original_aspect_ratio=decrease:flags=bicubic,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1", s.Fps, W, H, W, H)
	} else {
		if src.Media.Interl {
			chain = "yadif," + chain
		}
		vmap = fmt.Sprintf("0:%d", src.Media.Video)
	}
	da = append(da, "-map", vmap, "-vf", chain, "-an", "-sn", "-dn",
		"-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1")
	dec := exec.CommandContext(ctx, ff, da...)
	var decErr bytes.Buffer
	dec.Stderr = &decErr
	dout, err := dec.StdoutPipe()
	if err != nil {
		return err
	}
	ea := []string{"-hide_banner", "-nostdin", "-v", "error",
		"-f", "rawvideo", "-pix_fmt", "rgb24", "-s", fmt.Sprintf("%dx%d", 2*W, H), "-framerate", s.Fps, "-i", "pipe:0"}
	ai := audioIndex(src, opt)
	if src.Live != nil {
		ai = -1
		if src.LiveAudio != nil {
			ea = append(ea, liveSound(src.LiveAudio)...)
		}
	} else if ai >= 0 {
		ea = append(ea, input(src, opt)...)
	}
	if opt.Bake == "fsbs" {
		ea = append(ea, "-vf", "format=yuv420p", "-map", "0:v")
	} else {
		ea = append(ea, "-filter_complex", bakeGraph("[0:v]", "fsbs", opt.Bake, W, H, "")+";[v]format=yuv420p[vo]", "-map", "[vo]")
	}
	if ai >= 0 {
		ea = append(ea, "-map", fmt.Sprintf("1:%d", ai), "-c:a", "aac", "-b:a", "192k", "-ac", "2")
		ea = append(ea, media.Shortest(ff)...)
	} else if src.Live != nil && src.LiveAudio != nil {
		ea = append(ea, "-map", "1:a:0", "-c:a", "aac", "-b:a", "192k", "-ac", "2")
	}
	ea = append(ea, enc.Args(s.Kbps, gop(s, s.Live), s.Live)...)
	ea = append(ea, hlsArgs(s.Dir, s.Live)...)
	encCmd := exec.CommandContext(ctx, ff, ea...)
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
	log.Printf("stream %s: baked 2D→3D %s, eyes %dx%d, %s %d kb/s, depth on %s", s.ID, opt.Bake, W, H, enc.Name, s.Kbps, m.Engine.Device())

	r := bufio.NewReaderSize(dout, W*H*3*2)
	t0 := time.Now()
	var st pipeStats
	_, loopErr := pipeFrames(ctx, r, conv, W, H, &st, func(n int64) {
		if !s.Live { // a screen comes as fast as it is shown
			s.pace(ctx, n, s.fpsF())
		}
		s.applyLook(&conv.S, &lookVer)
		if n%30 == 0 && n > 0 {
			el := time.Since(t0).Seconds()
			s.mu.Lock()
			s.Stats.Frames, s.Stats.DepthMs = n, math.Round(st.Slowest()*10)/10
			s.Stats.Speed = math.Round(float64(n)/s.fpsF()/el*100) / 100
			s.mu.Unlock()
		}
	}, func(sbs []byte) error {
		_, err := ein.Write(sbs)
		return err
	})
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
