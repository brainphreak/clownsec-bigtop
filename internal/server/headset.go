package server

import (
	"fmt"
	"net"
	"net/http"
	"regexp"
)

// VR headsets' browsers (Meta Quest, Pico, Wolvic on others): sent to the VR player, which needs
// the secure port -- WebXR only runs on https pages (or the computer itself).
var headsetUA = regexp.MustCompile(`(?i)OculusBrowser|Quest|Pico|Wolvic|VR Browser`)

func headset(r *http.Request) bool { return headsetUA.MatchString(r.UserAgent()) }

// toSecureApp redirects to path on this computer's https port (the next one up), or just to path
// when this is already it.
func (s *Server) toSecureApp(w http.ResponseWriter, r *http.Request, path string) {
	if r.TLS != nil {
		http.Redirect(w, r, path, http.StatusFound)
		return
	}
	host := r.Host
	if h, _, err := net.SplitHostPort(r.Host); err == nil {
		host = h
	}
	if net.ParseIP(host) != nil && net.ParseIP(host).To4() == nil {
		host = "[" + host + "]"
	}
	http.Redirect(w, r, fmt.Sprintf("https://%s:%d%s", host, s.Cfg.Snapshot().Port+1, path), http.StatusFound)
}
