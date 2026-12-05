package appserver

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/brainphreak/clownsec-bigtop/internal/youtube"
)

// YouTube in the library: search, add a link (a video, a playlist, a channel), take one out. An
// added video plays like any file (internal/youtube).
func (s *Server) youtubeRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/youtube", s.ytStatus)
	m.HandleFunc("GET /api/youtube/search", s.ytSearch)
	m.HandleFunc("POST /api/youtube/add", s.ytAdd)
	m.HandleFunc("DELETE /api/youtube/items/{id}", s.ytRemove)
}

func (s *Server) ytStatus(w http.ResponseWriter, r *http.Request) {
	if s.YouTube == nil {
		fail(w, 404, errNoYT)
		return
	}
	writeJSON(w, s.YouTube.Tools.Status())
}

type ytErr string

func (e ytErr) Error() string { return string(e) }

const errNoYT = ytErr("YouTube isn't available in this Big Top")

// GET /api/youtube/search?q=&n=: YouTube's results (a link: the videos it names)
func (s *Server) ytSearch(w http.ResponseWriter, r *http.Request) {
	if s.YouTube == nil {
		fail(w, 404, errNoYT)
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		bad(w, "nothing to search for")
		return
	}
	n, _ := strconv.Atoi(r.URL.Query().Get("n"))
	n = max(1, min(n, 50))
	if r.URL.Query().Get("n") == "" {
		n = 24
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute) // the first time: yt-dlp's download too
	defer cancel()
	var vs []youtube.Video
	var err error
	if isLink(q) {
		vs, err = s.YouTube.Tools.Link(ctx, q, 200)
	} else {
		vs, err = s.YouTube.Tools.Search(ctx, q, n)
	}
	if err != nil {
		fail(w, 502, err)
		return
	}
	s.YouTube.Mark(vs)
	writeJSON(w, map[string]any{"videos": vs})
}

func isLink(q string) bool {
	return strings.Contains(q, "youtube.com/") || strings.Contains(q, "youtu.be/")
}

// POST /api/youtube/add {"videos":[...]} (from a search) or {"link":"..."}: the items
func (s *Server) ytAdd(w http.ResponseWriter, r *http.Request) {
	if s.YouTube == nil {
		fail(w, 404, errNoYT)
		return
	}
	var req struct {
		Videos []youtube.Video `json:"videos"`
		Link   string          `json:"link"`
	}
	if err := readJSON(r, &req); err != nil {
		bad(w, err.Error())
		return
	}
	vs := req.Videos
	if req.Link != "" {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
		defer cancel()
		var err error
		if vs, err = s.YouTube.Tools.Link(ctx, req.Link, 200); err != nil {
			fail(w, 502, err)
			return
		}
	}
	if len(vs) == 0 {
		bad(w, "no videos")
		return
	}
	writeJSON(w, map[string]any{"items": s.YouTube.Add(vs), "lib": "youtube"})
}

func (s *Server) ytRemove(w http.ResponseWriter, r *http.Request) {
	if s.YouTube == nil || !s.YouTube.Remove(r.PathValue("id")) {
		http.NotFound(w, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
