package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"fmt"
	"html"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Remote access: watching from outside the home. Devices on the home network (and on a VPN such as
// Tailscale) work as always, with no key. Anything else -- a request that came in through a port
// forwarded on the router -- is turned away unless remote access is on and it brings the access
// key: as ?key=, an X-BigTop-Key header, or the bt_key cookie a browser gets after typing it once.
// The setup page's settings never work from outside, key or not.

var privateNets = func() []*net.IPNet {
	var out []*net.IPNet
	for _, c := range []string{
		"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", // home networks
		"100.64.0.0/10",               // carrier-grade NAT range: Tailscale and similar VPNs
		"169.254.0.0/16", "fe80::/10", // link-local
		"fc00::/7", // IPv6 unique local
	} {
		_, n, _ := net.ParseCIDR(c)
		out = append(out, n)
	}
	return out
}()

// remoteIP: the client's address, and whether it is outside the home network.
func remoteIP(r *http.Request) (string, bool) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return host, true
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	if ip.IsLoopback() {
		return host, false
	}
	for _, n := range privateNets {
		if n.Contains(ip) {
			return host, false
		}
	}
	return host, true
}

func isOutside(r *http.Request) bool { _, out := remoteIP(r); return out }

// NewRemoteKey: 8 characters a 3DS keyboard types easily (no 0/o, 1/l/i).
func NewRemoteKey() string {
	const abc = "abcdefghjkmnpqrstuvwxyz23456789"
	b := make([]byte, 8)
	rand.Read(b)
	for i := range b {
		b[i] = abc[int(b[i])%len(abc)]
	}
	return string(b)
}

// normKey: the key as typed -- case, spaces and dashes don't matter.
func normKey(k string) string {
	k = strings.ToLower(k)
	return strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' {
			return -1
		}
		return r
	}, k)
}

// failed keys: an address that gets it wrong too often is shut out for a while
var keyFails = struct {
	sync.Mutex
	m map[string]*failRec
}{m: map[string]*failRec{}}

type failRec struct {
	n     int
	first time.Time
	until time.Time
}

const (
	maxKeyFails = 10
	failWindow  = 10 * time.Minute
	blockFor    = 5 * time.Minute
)

func blocked(ip string) bool {
	keyFails.Lock()
	defer keyFails.Unlock()
	f := keyFails.m[ip]
	return f != nil && time.Now().Before(f.until)
}

func noteFail(ip string) {
	keyFails.Lock()
	defer keyFails.Unlock()
	now := time.Now()
	if len(keyFails.m) > 4096 { // forget old ones
		for k, f := range keyFails.m {
			if now.After(f.until) && now.Sub(f.first) > failWindow {
				delete(keyFails.m, k)
			}
		}
	}
	f := keyFails.m[ip]
	if f == nil || now.Sub(f.first) > failWindow {
		f = &failRec{first: now}
		keyFails.m[ip] = f
	}
	f.n++
	if f.n >= maxKeyFails {
		f.until = now.Add(blockFor)
		log.Printf("remote access: %s typed a wrong key %d times -- shut out for %v (Settings can clear it)", ip, f.n, blockFor)
	}
}

func keyOK(given, want string) bool {
	g, w := normKey(given), normKey(want)
	return w != "" && len(g) == len(w) && subtle.ConstantTimeCompare([]byte(g), []byte(w)) == 1
}

// remoteGate lets home devices through, and outside ones only with the key.
func (s *Server) remoteGate(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip, outside := remoteIP(r)
		if !outside {
			h.ServeHTTP(w, r)
			return
		}
		c := s.Cfg.Snapshot()
		if !c.RemoteOn || c.RemoteKey == "" {
			http.Error(w, "Remote access is off: turn it on in Big Top's Settings on the computer it runs on.", http.StatusForbidden)
			return
		}
		if blocked(ip) {
			http.Error(w, "Too many wrong keys: try again later.", http.StatusTooManyRequests)
			return
		}
		given := r.URL.Query().Get("key")
		if given == "" {
			given = r.Header.Get("X-BigTop-Key")
		}
		if given == "" {
			if ck, err := r.Cookie("bt_key"); err == nil {
				given = ck.Value
			}
		}
		if keyOK(given, c.RemoteKey) {
			if r.URL.Path == "/" && r.URL.Query().Get("key") != "" { // a browser: remember it, and take it out of the address bar
				http.SetCookie(w, &http.Cookie{Name: "bt_key", Value: normKey(given), Path: "/", HttpOnly: true,
					SameSite: http.SameSiteLaxMode, MaxAge: 365 * 24 * 3600})
				http.Redirect(w, r, "/", http.StatusSeeOther)
				return
			}
			h.ServeHTTP(w, r)
			return
		}
		if given != "" {
			noteFail(ip)
		}
		if r.URL.Path == "/" { // a browser: ask for the key
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusUnauthorized)
			msg := ""
			if given != "" {
				msg = `<p style="color:#f77">That key isn't right.</p>`
			}
			fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>%s</title><body style="font-family:system-ui,sans-serif;background:#16121c;color:#eee;max-width:420px;margin:60px auto;padding:0 16px">
<h2>%s</h2><p>This Big Top needs its access key from outside the home.</p>%s
<form method="get" action="/"><input name="key" autofocus autocomplete="off" placeholder="access key" style="font-size:18px;padding:8px;width:60%%">
<button style="font-size:18px;padding:8px 14px">Open</button></form></body>`, html.EscapeString(c.Name), html.EscapeString(c.Name), msg)
			return
		}
		http.Error(w, "This Big Top needs its access key from outside the home.", http.StatusUnauthorized)
	})
}

// CheckKey: a key the user typed, as kept (lower case, no spaces or dashes), or why it can't be one.
// Letters and digits only, so it goes into a 3DS keyboard and a URL as is.
func CheckKey(k string) (string, string) {
	k = normKey(k)
	if len(k) < 6 || len(k) > 32 {
		return "", "The access key needs 6 to 32 letters or digits."
	}
	for _, r := range k {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return "", "The access key can only have letters and digits."
		}
	}
	return k, ""
}

// lockedOut: the addresses shut out now.
func lockedOut() []string {
	keyFails.Lock()
	defer keyFails.Unlock()
	var out []string
	now := time.Now()
	for ip, f := range keyFails.m {
		if now.Before(f.until) {
			out = append(out, ip)
		}
	}
	return out
}

// POST /admin/api/remote/unlock: let every shut-out address try again now.
func (s *Server) adRemoteUnlock(w http.ResponseWriter, r *http.Request) {
	keyFails.Lock()
	n := len(keyFails.m)
	keyFails.m = map[string]*failRec{}
	keyFails.Unlock()
	if n > 0 {
		log.Printf("remote access: lockouts cleared")
	}
	w.WriteHeader(http.StatusNoContent)
}

// GET /admin/api/netcheck[?port=1]: this home's internet address, as clownsec.com sees Big Top
// (IPv4: what a router forwards), and with port=1 whether Big Top's port answers from the internet
// -- clownsec.com/ip.php tries it, only ever against the address that asked.
func (s *Server) adNetCheck(w http.ResponseWriter, r *http.Request) {
	url := "https://www.clownsec.com/ip.php"
	if r.URL.Query().Get("port") == "1" {
		url += fmt.Sprintf("?check=%d", s.Cfg.Snapshot().Port)
	}
	tr := &http.Transport{DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 6 * time.Second}).DialContext(ctx, "tcp4", addr)
	}}
	cl := &http.Client{Transport: tr, Timeout: 15 * time.Second}
	resp, err := cl.Get(url)
	if err != nil {
		http.Error(w, "Couldn't ask clownsec.com: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
	f := strings.Fields(string(b))
	if resp.StatusCode != 200 || len(f) == 0 || net.ParseIP(f[0]) == nil {
		http.Error(w, "clownsec.com gave no address", http.StatusBadGateway)
		return
	}
	out := map[string]any{"ip": f[0]}
	if len(f) > 1 {
		out["port"] = f[1] // "open" (Big Top answered), "open-other" (something else did), "closed"
	}
	writeJSON(w, out)
}
