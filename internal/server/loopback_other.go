//go:build !windows && !darwin

package server

import "net/http"

const loopbackSupported = false

func loopbackRate() int { return 48000 }

func (s *Server) apiMirrorSound(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }
