package media

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Converted 3D: a 2D video streamed in 3D, its depth estimated as it plays (internal/depth3d).
//
//	ffmpeg (decode, from the start time, fitted into 400x240)  -> raw RGB frames
//	the converter (Go)                                        -> full side-by-side 800x240 frames
//	the encoder: libx264 MPEG-TS (New 3DS) or the moflex encoder (Old 3DS), the audio taken from
//	the file itself, from the same start time
//
// The decode keeps the source's frame rate (50/60 fps are halved, as for every stream).

// Converter3D makes the two eyes of a frame: img is RGB24 w x h (as asked of NewConverter3D),
// sbs RGB24 800x240, left eye first.
type Converter3D interface {
	Frame(img, sbs []byte) error
}

// NewConverter3D makes a converter for one stream (it keeps state between frames): w x h pictures
// into an outW x outH side-by-side frame.
type NewConverter3D func(w, h, outW, outH int) (Converter3D, error)

const sbsW, sbsH = 800, 240

// Transcode3D streams j converted to 3D: MPEG-TS (H.264 800x240 full side-by-side + AAC) or, with
// moflex, a 3D moflex for an Old 3DS (q: its quantizer, 0 = the per-frame one).
func (t *Tool) Transcode3D(ctx context.Context, j Job, moflex bool, q int, newConv NewConverter3D, w io.Writer) error {
	ff, _ := t.Paths()
	if ff == "" {
		return errors.New("ffmpeg not found")
	}
	enc := ff
	if moflex {
		if enc = t.MoflexEncoder(); enc == "" {
			return errors.New("the moflex encoder isn't installed")
		}
	}
	m := j.Media
	fw, fh := Size(m, false) // the picture inside 400x240 (its pixel aspect applied, never enlarged)
	conv, err := newConv(fw, fh, sbsW, sbsH)
	if err != nil {
		return err
	}
	num, den := m.FpsNum, m.FpsDen
	if num <= 0 || den <= 0 {
		num, den = 24000, 1001
	}
	if float64(num)/float64(den) > 30.5 && !j.Game { // (Game mode mirroring: up to 60 for the least delay)
		den *= 2
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// 1. decode
	da := []string{"-hide_banner", "-nostdin", "-v", "error"}
	din, dvsel, _ := srcIn(j, 0, true, false, -1)
	da = append(da, din...)
	var chain []string
	if m.Interl {
		chain = append(chain, "yadif")
	}
	chain = append(chain, fmt.Sprintf("fps=%d/%d", num, den), fmt.Sprintf("scale=%d:%d:flags=area", fw, fh), "setsar=1")
	if j.Burn >= 0 {
		da = append(da, "-filter_complex", fmt.Sprintf("[0:%d][0:%d]overlay=(W-w)/2:H-h,%s[v]",
			m.Video, j.Burn, strings.Join(chain, ",")), "-map", "[v]")
	} else {
		da = append(da, "-map", dvsel, "-vf", strings.Join(chain, ","))
	}
	if j.DurMs > 0 {
		da = append(da, "-t", fmt.Sprintf("%.3f", float64(j.DurMs)/1000))
	}
	da = append(da, "-an", "-sn", "-dn", "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1")
	dec := exec.CommandContext(ctx, ff, da...)
	hideWindow(dec)
	playbackPriority(dec)
	var decErr bytes.Buffer
	dec.Stderr = &limited{&decErr, 4096}
	dout, err := dec.StdoutPipe()
	if err != nil {
		return err
	}

	// 3. encode
	ea := []string{"-hide_banner", "-nostdin", "-v", "error"}
	if j.Live != nil {
		ea = append(ea, LiveIn...)
	}
	if j.Live != nil && j.Game { // the pictures stamped as they come out of the converter
		ea = append(ea, gameClock...)
		ea = append(ea, wallClock...)
	}
	ea = append(ea, "-f", "rawvideo", "-pix_fmt", "rgb24", "-s", fmt.Sprintf("%dx%d", sbsW, sbsH),
		"-framerate", fmt.Sprintf("%d/%d", num, den), "-i", "pipe:0")
	audio := pickAudio(j)
	ein0, _, asel := srcIn(j, 1, false, true, audio)
	if !(j.Live != nil && j.Game) {
		ein0 = plainClock(ein0) // the pictures come through the pipe timed from 0: the sound too
	}
	if j.Live == nil || asel != "" { // a file is opened for its sound; a live source only if it has some
		ea = append(ea, ein0...)
	}
	var cmdEnv []string
	if moflex {
		// the eyes interleaved L,R,L,R at twice the rate: the moflex 3D layout (as for a full SBS file)
		tb := fmt.Sprintf("settb=expr=1/(2*(%d/%d))", num, den)
		fc := fmt.Sprintf("[0:v]split=2[l0][r0];[l0]crop=400:240:0:0,format=yuv420p,%s,setpts=2*N[l];"+
			"[r0]crop=400:240:400:0,format=yuv420p,%s,setpts=2*N+1[r];[l][r]interleave=nb_inputs=2[v]", tb, tb)
		ea = append(ea, "-filter_complex", fc, "-map", "[v]", "-r", fmt.Sprintf("%d/%d", 2*num, den),
			"-mo_layout", "0", "-mo_interleave_input_double_rate", "1")
		if asel != "" {
			ea = append(ea, "-map", asel)
		}
		if q < 12 || q > 59 {
			q = MoflexQ
		}
		ea = append(ea, "-sn", "-dn", "-c:v", "mobiclip", "-mobiclip", "1",
			"-qp", fmt.Sprint(12+(q-12)%6), "-mobi_qyx", fmt.Sprint((q-12)/6),
			"-preset", "medium", "-me_method", "hex", "-g", "240", "-keyint_min", "48")
		if asel != "" {
			ea = append(ea, "-c:a", "pcm_s16le", "-ar", "44100", "-ac", "2", "-mo_audio", "adpcm")
			ea = append(ea, soundFromStart(j)...)
		}
		ea = append(ea, liveOut(j)...)
		if j.Live == nil { // (live: never -- it buffers to find the shorter stream, and live never ends)
			ea = append(ea, Shortest(enc)...)
		}
		ea = append(ea, "-mo_live", "1", "-f", "moflex", "pipe:1")
		cmdEnv = append(os.Environ(), moflexEnv...)
		if t.FastMoflex() {
			cmdEnv = append(cmdEnv, moflexFastSubme)
		} else {
			cmdEnv = append(cmdEnv, moflexSubme)
		}
		cmdEnv = append(cmdEnv, moflexAQ...)
		cmdEnv = append(cmdEnv, "MOBI_DUAL_EYES=1")
	} else {
		kbps := j.Kbps
		if kbps <= 0 {
			kbps = 1600 // 800x240 of two eyes
		}
		ea = append(ea, "-map", "0:v")
		if asel != "" {
			ea = append(ea, "-map", asel)
		}
		ea = append(ea, "-sn", "-dn", "-vf", "format=yuv420p",
			"-c:v", "libx264", "-preset", "veryfast", "-profile:v", "high", "-level", "4.0",
			"-b:v", fmt.Sprintf("%dk", kbps), "-maxrate", fmt.Sprintf("%dk", kbps*3/2),
			"-bufsize", fmt.Sprintf("%dk", kbps*2), "-g", "48")
		ea = append(ea, liveEnc(j, kbps)...)
		ea = append(ea, liveOut(j)...)
		ea = append(ea, gameOut(j)...)
		if asel != "" {
			ea = append(ea, "-c:a", "aac", "-ac", "2", "-ar", "48000", "-b:a", "128k")
			ea = append(ea, soundFromStart(j)...)
		}
		if j.Live == nil {
			// (live: no -shortest -- it buffers up to 10 s to find the shorter stream, and a live
			// stream never ends: Game mode's 3D started 10 s late, a 15-a-second cap never started).
			// Its buffer cut to half a second (Shortest): with 10 s the picture coming through the
			// pipe left the encoder in bursts seconds apart, and the 3DS froze between them.
			ea = append(ea, Shortest(enc)...)
		}
		ea = append(ea, "-f", "mpegts", "-muxdelay", "0", "-muxpreload", "0", "pipe:1")
	}
	ec := exec.CommandContext(ctx, enc, ea...)
	hideWindow(ec)
	playbackPriority(ec)
	ec.Env = cmdEnv
	gw := &gapWriter{w: w}
	ec.Stdout = gw
	var encErr bytes.Buffer
	ec.Stderr = &limited{&encErr, 4096}
	ein, err := ec.StdinPipe()
	if err != nil {
		return err
	}
	dec.WaitDelay, ec.WaitDelay = 3*time.Second, 3*time.Second
	if err := dec.Start(); err != nil {
		return err
	}
	var src io.Reader = dout
	if j.Live != nil {
		// the encoder opens the computer's sound the moment it starts, but the screen grabber takes
		// a moment to deliver its first picture -- and each counts its time from its own first
		// piece, so starting both together put the sound that far ahead of the picture. Start
		// the encoder (and so the sound) when the first picture is here.
		br := bufio.NewReaderSize(dout, fw*fh*3*2)
		if _, err := br.Peek(fw * fh * 3); err != nil {
			cancel()
			dec.Wait()
			if ctx.Err() != nil && decErr.Len() == 0 {
				return nil // stopped before it began
			}
			return fmt.Errorf("decode: %s", strings.TrimSpace(decErr.String()))
		}
		src = br
	}
	if err := ec.Start(); err != nil {
		cancel()
		dec.Wait()
		return err
	}

	// 2. convert, frame by frame, between the two
	convErr := make(chan error, 1)
	t0, frames := time.Now(), 0
	if j.Live != nil {
		go liveConvert(src, ein, conv, fw*fh*3, num, den, cancel, convErr)
	} else {
		go func() {
			defer ein.Close()
			// depth of the next frames while this one's eyes are drawn (pipe3d.go)
			err := convertFrames(ctx, dout, conv, fw*fh*3, sbsW*sbsH*3, func(b []byte) error { frames++; _, err := ein.Write(b); return err })
			if err != nil {
				cancel()
			}
			convErr <- err
		}()
	}
	eerr := ec.Wait()
	cancel()
	dec.Wait()
	cerr := <-convErr
	if j.Live == nil && frames > 0 {
		// how it went: a 3DS that froze shows here as a long pause (the encoder had nothing to send)
		el := time.Since(t0)
		secs := float64(frames) * float64(den) / float64(num)
		log.Printf("2D-to-3D stream %s: %.0f s of video in %.0f s (%.2fx real time), %d kB sent, longest pause %.1f s at %.0f s",
			filepath.Base(j.Path), secs, el.Seconds(), secs/max(el.Seconds(), 0.001), gw.n/1000, gw.maxGap.Seconds(), gw.maxAt.Sub(t0).Seconds())
	}
	if ctx.Err() != nil && cerr == nil && eerr != nil && encErr.Len() == 0 {
		return nil // stopped on purpose
	}
	switch {
	case cerr != nil:
		return fmt.Errorf("2D to 3D: %w", cerr)
	case eerr != nil && encErr.Len() > 0:
		return fmt.Errorf("%v: %s", eerr, strings.TrimSpace(encErr.String()))
	case decErr.Len() > 0:
		return fmt.Errorf("decode: %s", strings.TrimSpace(decErr.String()))
	}
	return nil
}

// pickAudio: the job's audio track, else the file's default (-1 = none)
func pickAudio(j Job) int {
	m := j.Media
	if j.Audio >= 0 {
		return j.Audio
	}
	if len(m.Audio) == 0 {
		return -1
	}
	for _, t := range m.Audio {
		if t.Default {
			return t.Index
		}
	}
	return m.Audio[0].Index
}

// Speed3D: how fast this computer makes a converted stream -- seconds of video per second of work
// (1 = exactly real time), over durMs of j, the converter and the encoder running together as in
// a real stream. A run still going at limit stops there and counts what it managed.
func (t *Tool) Speed3D(ctx context.Context, j Job, moflex bool, newConv NewConverter3D, durMs int64, limit time.Duration) (float64, error) {
	j.DurMs = durMs
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	t0 := time.Now()
	err := t.Transcode3D(ctx, j, moflex, 0, newConv, io.Discard)
	el := time.Since(t0)
	if err != nil {
		return 0, err
	}
	if ctx.Err() != nil {
		el = limit
	}
	return float64(durMs) / 1000 / el.Seconds(), nil
}

// liveConvert is the converter loop for a live picture (mirroring): it always converts the newest
// picture the capture has made and skips any it couldn't keep up with -- converting each in turn,
// a slower depth model let them queue for seconds -- and keeps the encoder's pictures on the wall
// clock (repeating one when the conversion took longer than a picture lasts).
func liveConvert(dout io.Reader, ein io.WriteCloser, conv Converter3D, size, num, den int,
	cancel context.CancelFunc, convErr chan<- error) {
	defer ein.Close()
	var mu sync.Mutex
	latest := make([]byte, size)
	seq, done := 0, false
	go func() { // the capture's pictures as they come: only the newest is kept
		r := bufio.NewReaderSize(dout, size*2)
		buf := make([]byte, size)
		for {
			if _, err := io.ReadFull(r, buf); err != nil {
				mu.Lock()
				done = true
				mu.Unlock()
				return
			}
			mu.Lock()
			copy(latest, buf)
			seq++
			mu.Unlock()
		}
	}()
	img := make([]byte, size)
	sbs := make([]byte, sbsW*sbsH*3)
	fps := float64(num) / float64(den)
	var start time.Time
	used, written := 0, 0
	for {
		mu.Lock()
		s, d := seq, done
		if s > used {
			copy(img, latest)
		}
		mu.Unlock()
		if s == used {
			if d {
				convErr <- nil
				return
			}
			time.Sleep(2 * time.Millisecond)
			continue
		}
		used = s
		if err := conv.Frame(img, sbs); err != nil {
			convErr <- err
			cancel()
			return
		}
		if start.IsZero() {
			start = time.Now()
		}
		n := max(1, int(time.Since(start).Seconds()*fps)+1-written)
		for ; n > 0; n-- {
			if _, err := ein.Write(sbs); err != nil {
				convErr <- nil // the encoder stopped (the 3DS went away)
				return
			}
			written++
		}
	}
}

// gapWriter passes a stream on and keeps its longest pause: the time between one write's end and
// the next one's start, when the encoder had nothing to send (a 3DS reading slowly makes a write
// take longer, not a pause).
type gapWriter struct {
	w      io.Writer
	n      int64
	last   time.Time
	maxGap time.Duration
	maxAt  time.Time
}

func (g *gapWriter) Write(p []byte) (int, error) {
	now := time.Now()
	if !g.last.IsZero() && now.Sub(g.last) > g.maxGap {
		g.maxGap, g.maxAt = now.Sub(g.last), g.last
	}
	n, err := g.w.Write(p)
	g.n += int64(n)
	g.last = time.Now()
	return n, err
}
