package appserver

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// VITURE glasses on this computer (internal/glasses): the VR page shows its theater on them, the
// view following the head.
//
//	GET  /api/glasses           what's plugged in, installed, on
//	POST /api/glasses           {on, six}: tracking on (VITURE's library downloaded first if need be;
//	                            the glasses switch to 3D) / off
//	POST /api/glasses/recenter  the tracking's origin here
//	GET  /api/glasses/pose      the head, ~90 times a second (server-sent events: {q, p, stable, six, t})

func (s *Server) glassesRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/glasses", s.glassesStatus)
	m.HandleFunc("POST /api/glasses", s.glassesSet)
	m.HandleFunc("POST /api/glasses/recenter", s.glassesRecenter)
	m.HandleFunc("GET /api/glasses/pose", s.glassesPose)
}

func (s *Server) glassesStatus(w http.ResponseWriter, r *http.Request) {
	if s.Glasses == nil {
		writeJSON(w, map[string]bool{"supported": false})
		return
	}
	writeJSON(w, s.Glasses.Status())
}

func (s *Server) glassesSet(w http.ResponseWriter, r *http.Request) {
	if s.Glasses == nil {
		fail(w, http.StatusNotFound, errors.New("glasses aren't available here"))
		return
	}
	var q struct {
		On  bool `json:"on"`
		Six bool `json:"six"`
	}
	if err := readJSON(r, &q); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if !q.On {
		s.Glasses.Stop()
	} else if err := s.Glasses.Start(q.Six); err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, s.Glasses.Status())
}

func (s *Server) glassesRecenter(w http.ResponseWriter, r *http.Request) {
	if s.Glasses != nil {
		s.Glasses.Recenter()
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) glassesPose(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if s.Glasses == nil || !ok {
		fail(w, http.StatusNotFound, errors.New("glasses aren't available here"))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	s.Glasses.Use()
	defer s.Glasses.Done()
	t := time.NewTicker(time.Second / 90)
	defer t.Stop()
	off := 0
	for {
		select {
		case <-r.Context().Done():
			return
		case <-t.C:
		}
		p, ok := s.Glasses.Pose()
		if !ok {
			if off++; off%90 == 1 { // (once a second: still here, tracking off)
				fmt.Fprint(w, "event: off\ndata: {}\n\n")
				fl.Flush()
			}
			continue
		}
		off = 0
		b, _ := json.Marshal(p)
		if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
			return
		}
		fl.Flush()
	}
}
