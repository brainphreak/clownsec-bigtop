package stream

import (
	"context"
	"fmt"
	"io"
	"math"
	"sync/atomic"
	"time"

	"github.com/brainphreak/clownsec-bigtop/internal/depth3d"
)

// pipeStats: each stage's time a frame (ms, smoothed), readable while the pipeline runs.
type pipeStats struct {
	depth, eyes       atomic.Uint64 // the stages
	read, draw, write atomic.Uint64 // their parts: the decoder's frame, the eyes drawn, the encoder taking them
	waitIn, waitOut   atomic.Uint64 // the eyes waiting for a frame; depth waiting for room
}

// String: where a frame's time goes, for the log
func (p *pipeStats) String() string {
	g := func(v *atomic.Uint64) float64 { return math.Round(math.Float64frombits(v.Load())*10) / 10 }
	return fmt.Sprintf("read %.1f depth %.1f (waiting for room %.1f) | waiting for a frame %.1f, eyes %.1f, encoder %.1f ms",
		g(&p.read), g(&p.depth), g(&p.waitOut), g(&p.waitIn), g(&p.draw), g(&p.write))
}

func (p *pipeStats) add(v *atomic.Uint64, d time.Duration) {
	ms := float64(d.Microseconds()) / 1000
	old := math.Float64frombits(v.Load())
	if old != 0 {
		ms = old*0.95 + ms*0.05
	}
	v.Store(math.Float64bits(ms))
}

// Slowest: the slower stage's time a frame (what the pipeline costs a frame).
func (p *pipeStats) Slowest() float64 {
	return math.Max(math.Float64frombits(p.read.Load()),
		math.Max(math.Float64frombits(p.depth.Load()), math.Float64frombits(p.eyes.Load())))
}

// pipeFrames turns the rgb24 W x H frames read from r into side-by-side frames for out, in three
// stages at once -- the next frame read, the depth model (GPU) on one, the eyes (CPU) drawn for the
// one before -- so a frame costs the slowest stage, not all three. each(n) runs before frame n's eyes (pacing, new 3D
// settings). It returns the frames done.
func pipeFrames(ctx context.Context, r io.Reader, conv *depth3d.Converter, W, H int, st *pipeStats,
	each func(n int64), out func(sbs []byte) error) (int64, error) {
	type frame struct {
		img []byte
		dep []float32
	}
	const depthAhead = 2
	const nbuf = depthAhead + 4 // read ahead, in depth, waiting for the eyes, in the eyes
	free := make(chan frame, nbuf)
	for i := 0; i < nbuf; i++ {
		free <- frame{make([]byte, W*H*3), make([]float32, conv.DepthLen())}
	}
	decoded := make(chan frame, 1)
	ready := make(chan frame, depthAhead)
	errc := make(chan error, 2)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() { // stage one: the decoder's frames read (copying 6 MB a frame is not free)
		defer close(decoded)
		for {
			var f frame
			select {
			case f = <-free:
			case <-ctx.Done():
				return
			}
			t := time.Now()
			_, err := io.ReadFull(r, f.img)
			st.add(&st.read, time.Since(t))
			if err != nil {
				if err != io.EOF && err != io.ErrUnexpectedEOF {
					errc <- err
				}
				return
			}
			select {
			case decoded <- f:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() { // stage two: depth (the graphics chip)
		defer close(ready)
		for f := range decoded {
			t := time.Now()
			if err := conv.Depth(f.img, f.dep); err != nil {
				errc <- err
				cancel()
				return
			}
			st.add(&st.depth, time.Since(t))
			t = time.Now()
			select {
			case ready <- f:
				st.add(&st.waitOut, time.Since(t))
			case <-ctx.Done():
				return
			}
		}
	}()
	sbs := make([]byte, 2*W*H*3)
	var n int64
	tw := time.Now()
	for f := range ready { // stage three: eyes, out
		st.add(&st.waitIn, time.Since(tw))
		each(n)
		t := time.Now()
		if err := conv.EyesFrom(f.img, f.dep, sbs); err != nil {
			return n, err
		}
		t2 := time.Now()
		st.add(&st.draw, t2.Sub(t))
		if err := out(sbs); err != nil {
			return n, err
		}
		st.add(&st.write, time.Since(t2))
		st.add(&st.eyes, time.Since(t))
		free <- f
		n++
		tw = time.Now()
	}
	select {
	case err := <-errc:
		return n, err
	default:
	}
	return n, nil
}
