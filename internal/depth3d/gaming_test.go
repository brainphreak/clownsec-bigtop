package depth3d

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

// The gaming model installs on request only, stays out of the 3DS's own model choice, and Game mode
// gets the biggest gaming size no bigger than the size the test passed.
func TestGamingModel(t *testing.T) {
	files := map[string][]byte{}
	file := func(name string, b []byte) File {
		files[name] = b
		h := sha256.Sum256(b)
		return File{File: name, Size: int64(len(b)), SHA256: hex.EncodeToString(h[:])}
	}
	var zb bytes.Buffer
	zw := zip.NewWriter(&zb)
	w, _ := zw.Create("lib.so")
	w.Write([]byte("runtime"))
	zw.Close()
	man := Manifest{Version: 1, Runtime: map[string]RuntimePkg{Platform(): {File: file("rt.zip", zb.Bytes()), Lib: "lib.so"}}}
	add := func(name string, tier, h, w int) {
		man.Models = append(man.Models, Model{File: file(name+"_"+itoa(tier)+"_"+itoa(h)+".onnx", []byte(name+itoa(tier)+itoa(h))),
			Name: name, Tier: tier, H: h, W: w, Input: "image", Output: "depth"})
	}
	for _, t := range []int{322, 392, 448} {
		add("distill", t, t*9/16, t)
		add("distill", t, t*3/4, t)
		add("gaming", t, t*9/16, t)
		add("gaming", t, t*3/4, t)
	}
	add("midas", 256, 256, 256)
	files["depth3d.json"], _ = json.Marshal(man)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, ok := files[filepath.Base(r.URL.Path)]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	}))
	defer srv.Close()
	old := Sources
	Sources = []string{srv.URL + "/"}
	defer func() { Sources = old }()

	p := NewPackages(t.TempDir())
	if err := p.Install([]int{322, 392, 448}, true); err != nil {
		t.Fatal(err)
	}
	if st := p.Status(); len(st.Gaming) != 0 || len(st.Models) != 3 {
		t.Fatalf("after the usual install: gaming %v, models %v", st.Gaming, st.Models)
	}
	if g := p.GamingTier(392); g != -1 {
		t.Fatalf("gaming tier before its install = %d", g)
	}
	if err := p.InstallGaming([]int{392}); err != nil {
		t.Fatal(err)
	}
	st := p.Status()
	if len(st.Gaming) != 1 || st.Gaming[0] != 392 || len(st.Models) != 3 {
		t.Fatalf("after the gaming install: gaming %v, models %v", st.Gaming, st.Models)
	}
	if m, _, ok := p.Model(392, 16, 9); !ok || m.Name != "distill" {
		t.Fatalf("the 3DS's model = %+v %v", m, ok)
	}
	if m, _, ok := p.Model(0, 16, 9); !ok || m.Name != "midas" {
		t.Fatalf("MiDaS = %+v %v", m, ok)
	}
	if m, _, ok := p.ModelNamed("gaming", 392, 4, 3); !ok || m.Name != "gaming" || m.H != 294 {
		t.Fatalf("gaming 4:3 = %+v %v", m, ok)
	}
	for _, c := range []struct{ tier, want int }{{392, 392}, {448, 392}, {518, 392}, {LargeTier + 770, 392}, {322, -1}, {0, -1}, {-1, -1}} {
		if g := p.GamingTier(c.tier); g != c.want {
			t.Errorf("GamingTier(%d) = %d, want %d", c.tier, g, c.want)
		}
	}
	for _, c := range []struct{ tier, want int }{{322, 322}, {392, 392}, {448, 448}, {518, 448}, {LargeTier + 448, 448}, {0, -1}, {-1, -1}} {
		if g := GamingFor(c.tier); g != c.want {
			t.Errorf("GamingFor(%d) = %d, want %d", c.tier, g, c.want)
		}
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }
