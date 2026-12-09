package media

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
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

	// 3. encode -- encArgs: kbps and off are the H.264 stream's rate and the frame it starts at (a
	// 3DS that can't take the stream fast enough gets the rest from a new encoder at a lower rate),
	// nx where its picture and sound go on (nextTimes: right after the last encoder's)
	encArgs := func(kbps int, off int64, nx nextAt) ([]string, []string) {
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
		ja := j
		var aOff []string
		if off > 0 { // a new encoder part way in: the sound from where the last one's ended, on its time
			ja.StartMs = j.StartMs + nx.aFromMs
			aOff = []string{"-itsoffset", fmt.Sprintf("%.6f", nx.aIts)}
		}
		ein0, _, asel := srcIn(ja, 1, false, true, audio)
		if len(ein0) > 0 {
			ein0 = append(aOff, ein0...)
		}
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
			ea = append(ea, "-map", "0:v")
			if asel != "" {
				ea = append(ea, "-map", asel)
			}
			ea = append(ea, "-sn", "-dn", "-vf", "format=yuv420p",
				"-c:v", "libx264", "-preset", "veryfast", "-profile:v", "high", "-level", "4.0",
				"-b:v", fmt.Sprintf("%dk", kbps), "-g", "48")
			if off > 0 { // lowered to fit the 3DS's connection: peaks kept close to it too
				ea = append(ea, "-maxrate", fmt.Sprintf("%dk", kbps*5/4), "-bufsize", fmt.Sprintf("%dk", kbps))
			} else {
				ea = append(ea, "-maxrate", fmt.Sprintf("%dk", kbps*3/2), "-bufsize", fmt.Sprintf("%dk", kbps*2))
			}
			ea = append(ea, liveEnc(j, kbps)...)
			ea = append(ea, liveOut(j)...)
			ea = append(ea, gameOut(j)...)
			if asel != "" {
				ea = append(ea, "-c:a", "aac", "-ac", "2", "-ar", "48000", "-b:a", "128k")
				if off == 0 {
					ea = append(ea, soundFromStart(j)...)
				} else { // a new encoder's sound placed exactly where the last one's ended (padded or trimmed to it)
					ea = append(ea, "-af", fmt.Sprintf("aresample=48000:async=1:first_pts=%d", int64(math.Round(nx.aIts*48000))))
				}
			}
			if j.Live == nil {
				// (live: no -shortest -- it buffers up to 10 s to find the shorter stream, and a live
				// stream never ends: Game mode's 3D started 10 s late, a 15-a-second cap never started).
				// Its buffer cut to half a second (Shortest): with 10 s the picture coming through the
				// pipe left the encoder in bursts seconds apart, and the 3DS froze between them.
				ea = append(ea, Shortest(enc)...)
			}
			if off > 0 { // the same clock as the stream so far: the 3DS sees one stream
				ea = append(ea, "-output_ts_offset", fmt.Sprintf("%.6f", nx.ts))
			}
			ea = append(ea, "-f", "mpegts", "-muxdelay", "0", "-muxpreload", "0", "pipe:1")
		}
		return ea, cmdEnv
	}
	kbps0 := j.Kbps
	if kbps0 <= 0 {
		kbps0 = 1600 // 800x240 of two eyes
	}
	ea, cmdEnv := encArgs(kbps0, 0, nextAt{})
	gw := &gapWriter{w: w}
	if !moflex && j.Live == nil {
		gw.ts = &tsEnds{}
	}
	startEnc := func(ea, env []string) (*exec.Cmd, io.WriteCloser, *bytes.Buffer, error) {
		ec := exec.CommandContext(ctx, enc, ea...)
		hideWindow(ec)
		playbackPriority(ec)
		ec.Env = env
		ec.Stdout = gw
		eb := &bytes.Buffer{}
		ec.Stderr = &limited{eb, 4096}
		ec.WaitDelay = 3 * time.Second
		in, err := ec.StdinPipe()
		return ec, in, eb, err
	}
	ec, ein, encErr, err := startEnc(ea, cmdEnv)
	if err != nil {
		return err
	}
	dec.WaitDelay = 3 * time.Second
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
	t0, frames := time.Now(), int64(0)
	var eerr error
	var cerr error
	if j.Live != nil {
		go liveConvert(src, ein, conv, fw*fh*3, num, den, cancel, convErr)
		eerr = ec.Wait()
		cancel()
		dec.Wait()
		cerr = <-convErr
	} else {
		rc := rateCtl{fps: float64(num) / float64(den), kbps: kbps0, since: time.Now()}
		go func() {
			out := func(b []byte) error {
				if !moflex {
					if k := rc.check(frames, gw); k > 0 {
						// the 3DS takes the stream slower than it plays: the rest from a new encoder at
						// a rate that fits, on the same connection and clock (the old one finishes first)
						log.Printf("2D-to-3D stream %s: the 3DS takes only %d kb/s (%.2fx real time): %d kb/s from %.0f s on (was %d)",
							filepath.Base(j.Path), rc.lastKbps, rc.lastRate, k, float64(frames)/rc.fps, rc.kbps)
						ein.Close()
						ec.Wait()
						ea, env := encArgs(k, frames, gw.nextTimes(frames, rc.fps))
						nec, nin, neb, err := startEnc(ea, env)
						if err == nil {
							err = nec.Start()
						}
						if err != nil {
							return err
						}
						ec, ein, encErr = nec, nin, neb
						rc.switched(k)
					}
				}
				frames++
				_, err := ein.Write(b)
				return err
			}
			// depth of the next frames while this one's eyes are drawn (pipe3d.go)
			err := convertFrames(ctx, dout, conv, fw*fh*3, sbsW*sbsH*3, out)
			if err != nil {
				cancel()
			}
			ein.Close()
			eerr = ec.Wait()
			convErr <- err
		}()
		cerr = <-convErr
		cancel()
		dec.Wait()
	}
	if j.Live == nil && frames > 0 {
		// how it went: a 3DS that froze shows here as a long pause (the encoder had nothing to send)
		el := time.Since(t0)
		secs := float64(frames) * float64(den) / float64(num)
		sent, _ := gw.stats()
		log.Printf("2D-to-3D stream %s: %.0f s of video in %.0f s (%.2fx real time), %d kB sent, longest pause %.1f s at %.0f s",
			filepath.Base(j.Path), secs, el.Seconds(), secs/max(el.Seconds(), 0.001), sent/1000, gw.maxGap.Seconds(), gw.maxAt.Sub(t0).Seconds())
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
	w       io.Writer
	mu      sync.Mutex
	n       int64
	blocked time.Duration // inside Write: waiting for the reader (the 3DS) to take it
	last    time.Time
	maxGap  time.Duration
	maxAt   time.Time
	ts      *tsEnds // (an MPEG-TS stream: where its picture and sound end, for the next encoder)
}

// nextAt: where a new encoder's stream goes on -- its clock offset (the next picture's time), and
// its sound from the file's StartMs+aFromMs placed at aIts on its own clock.
type nextAt struct {
	ts      float64
	aFromMs int64
	aIts    float64
}

// aacPrime: an AAC encoder's first packet (its priming, 1024 samples at 48 kHz) is timed this much
// before the sound it starts with.
const aacPrime = 1024.0 / 48000

// nextTimes: from what the encoder that just finished sent (its last picture is frame frames-1),
// where the next one goes on, on the same clock: its first picture one frame after the last one,
// its first sound packet (the priming) where the last sound ended and the sound itself after it.
// Measured, not reckoned: the first encoder's clock starts ~0.08 s in (room for reordered
// pictures) and a later one's doesn't, and -shortest lets the sound run ~0.08 s past the picture.
func (g *gapWriter) nextTimes(frames int64, fps float64) nextAt {
	g.mu.Lock()
	defer g.mu.Unlock()
	nx := nextAt{ts: float64(frames) / fps}
	nx.aFromMs = int64(math.Round(nx.ts * 1000))
	if t := g.ts; t != nil {
		if t.vOK {
			base := float64(t.vEnd)/90000 - float64(frames-1)/fps // the clock at frame 0
			nx.ts = float64(t.vEnd)/90000 + 1/fps
			at := nx.ts
			if a, ok := t.soundEnd(); ok && float64(a)/90000-nx.ts > -0.5 && float64(a)/90000-nx.ts < 0.5 {
				at = float64(a) / 90000
			}
			ms := int64(math.Round((at + aacPrime - base) * 1000)) // the file's sound from there
			nx.aFromMs = ms
			nx.aIts = base + float64(ms)/1000 - nx.ts // on the new encoder's clock (it adds ts)
		}
		g.ts = &tsEnds{}
	}
	return nx
}

func (g *gapWriter) Write(p []byte) (int, error) {
	now := time.Now()
	n, err := g.w.Write(p)
	end := time.Now()
	g.mu.Lock()
	if !g.last.IsZero() && now.Sub(g.last) > g.maxGap {
		g.maxGap, g.maxAt = now.Sub(g.last), g.last
	}
	g.n += int64(n)
	if g.ts != nil {
		g.ts.feed(p[:n])
	}
	g.blocked += end.Sub(now)
	g.last = end
	g.mu.Unlock()
	return n, err
}

func (g *gapWriter) stats() (int64, time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.n, g.blocked
}

// rateCtl watches a 3DS stream for a connection too slow for it: over the last 10 seconds the
// pictures went out slower than they play (under 0.92x) while the stream mostly waited for the
// 3DS to take what it had (so not this computer being slow). Then a lower rate: 80% of what got
// through, less the sound -- a 3DS on a phone's hotspot took 1.1 Mbit/s of a 1.7 Mbit/s 3D
// stream and froze every few seconds. On a fast connection the 3DS takes it as it plays (1x) and
// nothing changes.
type rateCtl struct {
	fps      float64
	kbps     int
	since    time.Time // the start, or the last change: 12 s to settle (the 3DS fills its buffer first)
	samples  []rateSample
	lastKbps int // what got through, for the log
	lastRate float64
}

type rateSample struct {
	t       time.Time
	frames  int64
	bytes   int64
	blocked time.Duration
}

func (r *rateCtl) check(frames int64, gw *gapWriter) int {
	now := time.Now()
	if n := len(r.samples); n > 0 && now.Sub(r.samples[n-1].t) < time.Second {
		return 0
	}
	b, bl := gw.stats()
	r.samples = append(r.samples, rateSample{now, frames, b, bl})
	for len(r.samples) > 1 && now.Sub(r.samples[1].t) >= 10*time.Second {
		r.samples = r.samples[1:]
	}
	o := r.samples[0]
	dt := now.Sub(o.t).Seconds()
	if now.Sub(r.since) < 12*time.Second || dt < 10 {
		return 0
	}
	rate := float64(frames-o.frames) / r.fps / dt
	waited := (bl - o.blocked).Seconds() / dt
	got := float64(b-o.bytes) * 8 / 1000 / dt
	if rate >= 0.92 || waited < 0.6 {
		return 0
	}
	k := min(int(got*0.8)-160, r.kbps*3/4)
	if k < 300 {
		if r.kbps <= 300 {
			return 0
		}
		k = 300
	}
	r.lastKbps, r.lastRate = int(got), rate
	return k
}

func (r *rateCtl) switched(k int) {
	r.kbps, r.since, r.samples = k, time.Now(), nil
}

// tsEnds reads an MPEG-TS stream as it goes by for where its picture and sound end: the last
// picture's time (video, PID 0x100) and the end of the last sound (AAC in ADTS, PID 0x101: the last
// PES's time plus its frames, 1024 samples at 48 kHz each). FFmpeg's PIDs, the picture mapped first.
type tsEnds struct {
	part []byte
	vEnd int64
	vOK  bool
	aPTS int64
	aOK  bool
	aBuf []byte // the last sound PES's payload so far
}

func (t *tsEnds) feed(p []byte) {
	t.part = append(t.part, p...)
	b := t.part
	for len(b) >= 188 {
		if b[0] != 0x47 {
			b = b[1:] // (resync)
			continue
		}
		t.packet(b[:188])
		b = b[188:]
	}
	t.part = append(t.part[:0], b...)
}

func (t *tsEnds) packet(k []byte) {
	pid := int(k[1]&0x1f)<<8 | int(k[2])
	if pid != 0x100 && pid != 0x101 || k[3]&0x10 == 0 {
		return
	}
	start := k[1]&0x40 != 0
	pl := k[4:]
	if k[3]&0x20 != 0 {
		if int(k[4])+1 > len(pl) {
			return
		}
		pl = pl[int(k[4])+1:]
	}
	if start {
		if len(pl) < 9 || pl[0] != 0 || pl[1] != 0 || pl[2] != 1 {
			return
		}
		hl := int(pl[8])
		if len(pl) < 9+hl {
			return
		}
		var pts int64
		has := pl[7]&0x80 != 0 && hl >= 5
		if has {
			q := pl[9:]
			pts = int64(q[0]>>1&7)<<30 | int64(q[1])<<22 | int64(q[2]>>1)<<15 | int64(q[3])<<7 | int64(q[4]>>1)
		}
		pl = pl[9+hl:]
		if pid == 0x100 {
			if has && (!t.vOK || pts > t.vEnd) {
				t.vEnd, t.vOK = pts, true
			}
			return
		}
		if has {
			t.aPTS, t.aOK = pts, true
			t.aBuf = t.aBuf[:0]
		}
	}
	if pid == 0x101 && t.aOK {
		t.aBuf = append(t.aBuf, pl...)
	}
}

// soundEnd: where the sound ends (90 kHz)
func (t *tsEnds) soundEnd() (int64, bool) {
	if !t.aOK {
		return 0, false
	}
	return t.aPTS + int64(adtsFrames(t.aBuf))*1920, true
}

// adtsFrames counts the whole AAC frames in an ADTS run
func adtsFrames(b []byte) int {
	n := 0
	for len(b) >= 7 && b[0] == 0xff && b[1]&0xf0 == 0xf0 {
		l := int(b[3]&3)<<11 | int(b[4])<<3 | int(b[5]>>5)
		if l < 7 || l > len(b) {
			break
		}
		n++
		b = b[l:]
	}
	return n
}
