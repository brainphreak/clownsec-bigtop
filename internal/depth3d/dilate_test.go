package depth3d

import (
	"math/rand"
	"testing"
)

// the straightforward edge fix, to check the fast one against
func dilateNaive(d []float32, w, h, r int) []float32 {
	out := make([]float32, len(d))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			m := d[y*w+x]
			for k := -r; k <= r; k++ {
				if xx := x + k; xx >= 0 && xx < w && d[y*w+xx] > m {
					m = d[y*w+xx]
				}
			}
			out[y*w+x] = m
		}
	}
	return out
}

func TestDilateH(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for _, c := range []struct{ w, h, r int }{{1, 3, 1}, {7, 2, 3}, {50, 4, 1}, {64, 5, 29}, {1920, 3, 29}, {31, 2, 40}} {
		d := make([]float32, c.w*c.h)
		for i := range d {
			d[i] = rng.Float32()
		}
		want := dilateNaive(d, c.w, c.h, c.r)
		tmp := make([]float32, len(d))
		dilateH(d, tmp, c.w, c.h, c.r)
		for i := range d {
			if d[i] != want[i] {
				t.Fatalf("w=%d h=%d r=%d: at %d got %v want %v", c.w, c.h, c.r, i, d[i], want[i])
			}
		}
	}
}

func BenchmarkDilateH1080(b *testing.B) {
	w, h := 1920, 1080
	d, tmp := make([]float32, w*h), make([]float32, w*h)
	for i := range d {
		d[i] = rand.Float32()
	}
	for i := 0; i < b.N; i++ {
		dilateH(d, tmp, w, h, 29)
	}
}
