package appserver

import (
	"errors"
	"net/http"
	"path/filepath"

	"github.com/brainphreak/clownsec-bigtop/internal/stream"
)

// conv3d: an item's 3D version, in the library listing
type conv3d struct {
	State    string  `json:"state"` // queued, running, done, failed
	Progress float64 `json:"progress"`
	Tier     int     `json:"tier"`
	H        int     `json:"h,omitempty"`
	Job      string  `json:"job"`
}

// Resolve: an item's file, for a conversion
func (s *Server) Resolve(id string) (stream.Source, error) {
	p, m, err := s.media(id)
	if err != nil {
		return stream.Source{}, err
	}
	return stream.Source{Path: p, Media: m, Name: s.titleOf(id, filepath.Base(p))}, nil
}

// GET /api/convert: the queue
func (s *Server) convList(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"jobs": s.Jobs.List(), "models": modelChoices(s.Pk.Status())})
}

// POST /api/convert {id, tier, height, look}: make a 2D video 3D in full, ahead of time
func (s *Server) convAdd(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID     string       `json:"id"`
		Tier   *int         `json:"tier"`
		Height int          `json:"height"`
		Look   *stream.Look `json:"look"`
	}
	if err := readJSON(r, &req); err != nil {
		bad(w, err.Error())
		return
	}
	if _, _, err := s.media(req.ID); err != nil {
		fail(w, 404, err)
		return
	}
	tier := s.Cfg.Snapshot().Tier
	if req.Tier != nil {
		tier = *req.Tier
	}
	if tier < 0 {
		fail(w, 400, errors.New("pick a depth model (2D to 3D is off)"))
		return
	}
	look := stream.DefaultLook()
	if req.Look != nil {
		look = *req.Look
	}
	writeJSON(w, s.Jobs.Add(req.ID, s.titleOf(req.ID, req.ID), tier, req.Height, look))
}

// DELETE /api/convert/{id}[?file=1]: stop / forget a conversion (file=1: delete the 3D version too)
func (s *Server) convRemove(w http.ResponseWriter, r *http.Request) {
	if !s.Jobs.Remove(r.PathValue("id"), r.URL.Query().Get("file") == "1") {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}
