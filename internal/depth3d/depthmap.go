package depth3d

// Depth maps for the full-resolution path: instead of drawing the eyes here (Big Top's CPU warp at
// the 3DS's 400x240), the stream carries the picture and its depth, and the device's GPU draws the
// eyes at its own resolution. See docs/PLAN.md.

// Mapper turns frames into depth maps of a fixed size (it keeps state between frames: the depth is
// smoothed over time, as for the 3DS).
type Mapper struct {
	c      *Converter
	DW, DH int // the depth map's size
}

// Mapper: a depth mapper for one stream of pw x ph pictures, writing dw x dh maps (any shape: the
// device stretches the map back over the picture).
func (e *Engine) Mapper(tier, pw, ph, dw, dh int, set Settings) (*Mapper, error) {
	s, err := e.session(tier, pw, ph) // the model closest to the picture's shape
	if err != nil {
		return nil, err
	}
	return NewMapper(s, dw, dh, set), nil
}

func NewMapper(s *Session, dw, dh int, set Settings) *Mapper {
	return &Mapper{c: NewConverterSize(s, dw, dh, 0, 0, set), DW: dw, DH: dh}
}

// Settings: the mapper's settings (only Edit, Still and EMA matter here: strength and convergence
// are applied on the device).
func (m *Mapper) Settings() *Settings { return &m.c.S }

// FromYUV420 estimates the depth of one yuv420p frame (w x h, planes y, u, v; limited range).
func (m *Mapper) FromYUV420(y, u, v []byte, w, h int) error {
	c := m.c
	resizeYUV(y, u, v, w, h, c.small, c.sess.W, c.sess.H)
	return c.estimate()
}

// Write puts the last depth into dst, a luma plane of stride bytes per row, as DW x DH 8-bit values
// in limited range (16 far .. 235 near: decoded by the device as 0..1). Near depth spreads Edge
// pixels sideways (the edge fix), so an outline moves with its object.
func (m *Mapper) Write(dst []byte, stride int) {
	c := m.c
	resizeF(c.depth, c.sess.W, c.sess.H, c.full, c.W, c.H)
	if c.S.Edge > 0 {
		e := int(float32(c.S.Edge)*float32(c.W)/400 + 0.5)
		dilateH(c.full, c.tmp, c.W, c.H, max(1, e))
	}
	rows(c.H, func(ya, yb int) {
		for y := ya; y < yb; y++ {
			src := c.full[y*c.W : (y+1)*c.W]
			out := dst[y*stride : y*stride+c.W]
			for x, d := range src {
				out[x] = byte(16 + clamp01(d)*219 + 0.5)
			}
		}
	})
}

// resizeYUV: bilinear on luma, nearest on chroma, yuv420p (BT.709 limited range) -> float RGB 0..1
func resizeYUV(yp, up, vp []byte, sw, sh int, dst []float32, dw, dh int) {
	fx, fy := float32(sw)/float32(dw), float32(sh)/float32(dh)
	cw := (sw + 1) / 2
	ch := (sh + 1) / 2
	rows(dh, func(ya, yb int) {
		for y := ya; y < yb; y++ {
			sy := (float32(y)+0.5)*fy - 0.5
			y0, ty := split(sy, sh)
			y1 := min(y0+1, sh-1)
			cy := min(int((float32(y)+0.5)*fy)/2, ch-1)
			for x := 0; x < dw; x++ {
				sx := (float32(x)+0.5)*fx - 0.5
				x0, tx := split(sx, sw)
				x1 := min(x0+1, sw-1)
				a := float32(yp[y0*sw+x0])*(1-tx) + float32(yp[y0*sw+x1])*tx
				b := float32(yp[y1*sw+x0])*(1-tx) + float32(yp[y1*sw+x1])*tx
				lum := (a*(1-ty) + b*ty - 16) / 219
				cx := min(int((float32(x)+0.5)*fx)/2, cw-1)
				cb := (float32(up[cy*cw+cx]) - 128) / 224
				cr := (float32(vp[cy*cw+cx]) - 128) / 224
				o := (y*dw + x) * 3
				dst[o] = clamp01(lum + 1.5748*cr)
				dst[o+1] = clamp01(lum - 0.1873*cb - 0.4681*cr)
				dst[o+2] = clamp01(lum + 1.8556*cb)
			}
		}
	})
}
