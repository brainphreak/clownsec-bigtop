package media

import (
	"bufio"
	"context"
	"io"
)

// Pipelined: a converter whose two halves can work on different frames at once -- the depth model
// (the graphics chip) on the next frames while the eyes (the processor) are drawn for this one.
// depth3d.Converter is one; a frame then costs the slower half, not both (a bigger depth model,
// or the browser's bigger pictures, keep up where they wouldn't one after the other).
type Pipelined interface {
	Converter3D
	Depth(img []byte, dst []float32) error
	EyesFrom(img []byte, dep []float32, sbs []byte) error
	DepthLen() int
}

// convertFrames reads inSize-byte RGB24 frames from r, converts each into an outSize-byte side by
// side frame and hands it to out, in order. It returns at the end of r (nil), when out fails
// (nil: the encoder went away) or when the converter fails (its error).
func convertFrames(ctx context.Context, r io.Reader, conv Converter3D, inSize, outSize int, out func([]byte) error) error {
	br := bufio.NewReaderSize(r, inSize*2)
	sbs := make([]byte, outSize)
	p, ok := conv.(Pipelined)
	if !ok {
		img := make([]byte, inSize)
		for {
			if _, err := io.ReadFull(br, img); err != nil {
				return nil
			}
			if err := conv.Frame(img, sbs); err != nil {
				return err
			}
			if out(sbs) != nil {
				return nil
			}
		}
	}

	type frame struct {
		img []byte
		dep []float32
	}
	const ahead = 2
	free := make(chan frame, ahead+3)
	for i := 0; i < cap(free); i++ {
		free <- frame{make([]byte, inSize), make([]float32, p.DepthLen())}
	}
	ready := make(chan frame, ahead)
	derr := make(chan error, 1)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() { // read + depth
		defer close(ready)
		for {
			var f frame
			select {
			case f = <-free:
			case <-ctx.Done():
				return
			}
			if _, err := io.ReadFull(br, f.img); err != nil {
				return
			}
			if err := p.Depth(f.img, f.dep); err != nil {
				derr <- err
				return
			}
			select {
			case ready <- f:
			case <-ctx.Done():
				return
			}
		}
	}()
	for f := range ready { // eyes + out
		if err := p.EyesFrom(f.img, f.dep, sbs); err != nil {
			return err
		}
		if out(sbs) != nil {
			return nil
		}
		free <- f
	}
	select {
	case err := <-derr:
		return err
	default:
		return nil
	}
}
