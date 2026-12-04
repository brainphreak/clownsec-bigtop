package media

import (
	"strings"
	"testing"

	"github.com/brainphreak/clownsec-bigtop/internal/library"
)

func TestOverUnderFor3DS(t *testing.T) {
	m := &library.Media{W: 1920, H: 2160, Video: 0, FpsNum: 24, FpsDen: 1}
	for _, c := range []struct {
		ou     string
		stereo bool
		w, h   int
	}{
		{"fou", true, 3840, 1080}, {"fou", false, 1920, 1080},
		{"hou", true, 3840, 2160}, {"hou", false, 1920, 2160},
	} {
		got := OUMedia(m, c.ou, c.stereo)
		if got.W != c.w || got.H != c.h {
			t.Errorf("%s stereo=%v: %dx%d, want %dx%d", c.ou, c.stereo, got.W, got.H, c.w, c.h)
		}
	}
	j := Job{Path: "x.mp4", Media: OUMedia(m, "fou", true), Stereo: true, OU: "fou", Audio: -1, Burn: -1}
	if a := strings.Join(Args(j), " "); !strings.Contains(a, "stereo3d=abl:sbsl,scale=800:224") {
		t.Errorf("stream.ts args: %s", a)
	}
	if a := strings.Join(MoflexArgs(j, "fsbs", 0), " "); !strings.Contains(a, "stereo3d=abl:sbsl") {
		t.Errorf("moflex args: %s", a)
	}
	if OUFilter("hsbs", true) != "" {
		t.Error("side by side needs no rearranging")
	}
}
