package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/brainphreak/clownsec-bigtop/internal/config"
)

func gateFor(t *testing.T, on bool, key string) http.Handler {
	cfg, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg.Update(func(c *config.Config) { c.RemoteOn, c.RemoteKey = on, key })
	s := &Server{Cfg: cfg}
	return s.remoteGate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
}

func status(h http.Handler, from, url string, hdr map[string]string) int {
	r := httptest.NewRequest("GET", url, nil)
	r.RemoteAddr = from
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code
}

func TestRemoteGate(t *testing.T) {
	off := gateFor(t, false, "")
	for _, a := range []string{"192.168.1.5:1", "10.0.0.2:1", "127.0.0.1:1", "[::1]:1", "100.101.1.2:1", "[fe80::1]:1"} {
		if c := status(off, a, "/api/libraries", nil); c != 200 {
			t.Errorf("home %s: %d", a, c)
		}
	}
	if c := status(off, "8.8.8.8:1", "/api/libraries", nil); c != 403 {
		t.Errorf("outside, remote off: %d", c)
	}
	on := gateFor(t, true, "abcdefgh")
	cases := []struct {
		url  string
		hdr  map[string]string
		want int
	}{
		{"/api/libraries", nil, 401},
		{"/api/libraries?key=abcdefgh", nil, 200},
		{"/api/libraries?key=ABCD-EFGH", nil, 200},
		{"/api/libraries", map[string]string{"X-BigTop-Key": "abcdefgh"}, 200},
		{"/api/libraries", map[string]string{"Cookie": "bt_key=abcdefgh"}, 200},
		{"/api/libraries?key=abcdefgx", nil, 401},
		{"/?key=abcdefgh", nil, 303},
		{"/", nil, 401},
	}
	for _, c := range cases {
		if got := status(on, "203.0.113.9:5", c.url, c.hdr); got != c.want {
			t.Errorf("%s %v: got %d want %d", c.url, c.hdr, got, c.want)
		}
	}
	// a home device needs no key even with remote access on
	if c := status(on, "192.168.1.5:1", "/api/libraries", nil); c != 200 {
		t.Errorf("home with remote on: %d", c)
	}
	// too many wrong keys: shut out, even with the right one after
	for i := 0; i < maxKeyFails; i++ {
		status(on, "198.51.100.7:1", "/api/libraries?key=wrongkey", nil)
	}
	if c := status(on, "198.51.100.7:1", "/api/libraries?key=abcdefgh", nil); c != 429 {
		t.Errorf("after %d wrong keys: %d", maxKeyFails, c)
	}
}

func TestCheckKeyAndUnlock(t *testing.T) {
	for k, ok := range map[string]bool{"Pizza Night 77": true, "abc12": false, "hello!world": false, "my-dog-rex": true} {
		if _, msg := CheckKey(k); (msg == "") != ok {
			t.Errorf("CheckKey(%q): %q", k, msg)
		}
	}
	on := gateFor(t, true, "pizzanight77")
	if c := status(on, "203.0.113.50:1", "/api/libraries?key=PIZZA-night77", nil); c != 200 {
		t.Errorf("own key typed differently: %d", c)
	}
	for i := 0; i < maxKeyFails; i++ {
		status(on, "203.0.113.60:1", "/api/libraries?key=nopenope", nil)
	}
	if len(lockedOut()) == 0 {
		t.Fatal("not locked out")
	}
	s := &Server{}
	s.adRemoteUnlock(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil))
	if c := status(on, "203.0.113.60:1", "/api/libraries?key=pizzanight77", nil); c != 200 {
		t.Errorf("after unlock: %d", c)
	}
}
