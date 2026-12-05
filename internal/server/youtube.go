package server

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/brainphreak/clownsec-bigtop/internal/library"
	"github.com/brainphreak/clownsec-bigtop/internal/youtube"
)

// YouTube on the 3DS: the YouTube library is always listed, and its first row searches. A search
// lists its videos as rows of type "ytvideo" (id = the video's id; poster as any item's); picking
// one asks /api/youtube/item/{video}, which adds it to the library and gives its row (type
// "movie"), played like any other.

// ytRow: the YouTube library's first row
func ytSearchRow() Entry {
	return Entry{Type: "ytsearch", ID: "search", Title: "> Search YouTube...",
		Summary: "Type what to look for, or a YouTube link. The videos you pick are added here, " +
			"and play in 2D, in their own 3D or made 3D."}
}

// ytLibrary (read lock held): the YouTube library's rows -- search, then the newest first
func (s *Server) ytLibrary(w http.ResponseWriter, r *http.Request) {
	client := clientID(r)
	list := []Entry{}
	for _, it := range s.Store.DB.Items {
		if it.Lib == library.YouTubeLib && it.Missing == 0 {
			list = append(list, s.itemEntry(it, client, false))
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Added > list[j].Added })
	list = append([]Entry{ytSearchRow()}, list...)
	total, page := pageOf(r, list)
	writeJSON(w, map[string]any{"total": total, "items": page})
}

// GET /api/youtube/search?q=: YouTube's videos for q (or a link's)
func (s *Server) apiYTSearch(w http.ResponseWriter, r *http.Request) {
	if s.YouTube == nil {
		http.Error(w, "YouTube isn't available", http.StatusNotFound)
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		http.Error(w, "nothing to search for", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	var vs []youtube.Video
	var err error
	if strings.Contains(q, "youtube.com/") || strings.Contains(q, "youtu.be/") {
		vs, err = s.YouTube.Tools.Link(ctx, q, 100)
	} else {
		vs, err = s.YouTube.Tools.Search(ctx, q, 30)
	}
	if err != nil {
		http.Error(w, "YouTube: "+err.Error(), http.StatusBadGateway)
		return
	}
	s.YouTube.Mark(vs)
	list := []Entry{}
	for _, v := range vs {
		meta := []string{}
		if v.Channel != "" {
			meta = append(meta, v.Channel)
		}
		if v.Live {
			meta = append(meta, "LIVE")
		} else if v.DurSec > 0 {
			meta = append(meta, fmt.Sprintf("%d:%02d", v.DurSec/60, v.DurSec%60))
		}
		if v.Views > 0 {
			meta = append(meta, views(v.Views))
		}
		if v.Item != "" {
			meta = append(meta, "in your library")
		}
		sum := strings.Join(meta, " - ")
		if v.Desc != "" {
			sum += ". " + v.Desc
		}
		lay := youtube.Layout(v.Title)
		list = append(list, Entry{Type: "ytvideo", ID: v.ID, Title: v.Title, Year: v.Year, Runtime: (v.DurSec + 59) / 60,
			Summary: sum, Is3D: lay != "", Layout: lay, Poster: true, Kind: "movie"})
	}
	writeJSON(w, map[string]any{"total": len(list), "items": list})
}

func views(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM views", float64(n)/1e6)
	case n >= 1000:
		return fmt.Sprintf("%dK views", n/1000)
	}
	return fmt.Sprintf("%d views", n)
}

// GET /api/youtube/item/{video}: the video's row in the library (added now if it isn't there)
func (s *Server) apiYTItem(w http.ResponseWriter, r *http.Request) {
	if s.YouTube == nil {
		http.Error(w, "YouTube isn't available", http.StatusNotFound)
		return
	}
	vid := r.PathValue("video")
	id := youtube.ItemID(vid)
	s.Store.RLock()
	have := s.Store.DB.Items[id] != nil
	s.Store.RUnlock()
	if !have {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
		defer cancel()
		v, err := s.YouTube.Tools.Info(ctx, vid) // also finds its streams: it plays sooner
		if err != nil {
			http.Error(w, "YouTube: "+err.Error(), http.StatusBadGateway)
			return
		}
		s.YouTube.Add([]youtube.Video{v})
	}
	s.Store.RLock()
	defer s.Store.RUnlock()
	it := s.Store.DB.Items[id]
	if it == nil {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, map[string]any{"total": 1, "items": []Entry{s.itemEntry(it, clientID(r), false)}})
}

// ytPoster: a search result's poster (its id is the video's)
func (s *Server) ytPoster(vid string) string {
	if s.YouTube == nil {
		return ""
	}
	fn, _ := s.YouTube.Poster(vid)
	return fn
}
