package appserver

// The library, from Big Top: libraries of folders (Movies / TV shows / mixed), the scanner's
// titles, shows grouped by season, films with their extras, posters, info edits, matching against
// TMDB, and where each browser got to in each video.

import (
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/brainphreak/clownsec-bigtop/internal/library"
	"github.com/brainphreak/clownsec-bigtop/internal/stream"
	"github.com/brainphreak/clownsec-bigtop/internal/tmdb"
)

func (s *Server) libraryRoutes(m *http.ServeMux) {
	m.HandleFunc("POST /api/libraries", s.addLibrary)
	m.HandleFunc("PUT /api/libraries/{id}", s.editLibrary)
	m.HandleFunc("DELETE /api/libraries/{id}", s.deleteLibrary)
	m.HandleFunc("GET /api/libraries/{id}/items", gzipped(s.libItems))
	m.HandleFunc("GET /api/browse", s.browse)
	m.HandleFunc("POST /api/scan", s.scanNow)
	m.HandleFunc("POST /api/scan/stop", s.scanStop)
	m.HandleFunc("GET /api/items/{id}", s.itemInfo)
	m.HandleFunc("PUT /api/items/{id}", s.editItem)
	m.HandleFunc("GET /api/items/{id}/poster", s.itemPoster)
	m.HandleFunc("POST /api/items/{id}/poster", s.uploadItemPoster)
	m.HandleFunc("POST /api/items/{id}/match", s.matchItem)
	m.HandleFunc("POST /api/items/{id}/progress", s.progress)
	m.HandleFunc("POST /api/items/{id}/watched", s.watched)
	m.HandleFunc("PUT /api/shows/{id}", s.editShow)
	m.HandleFunc("GET /api/shows/{id}/poster", s.showPoster)
	m.HandleFunc("POST /api/shows/{id}/poster", s.uploadShowPoster)
	m.HandleFunc("POST /api/shows/{id}/match", s.matchShow)
	m.HandleFunc("GET /api/search", s.searchTMDB)
}

// gzipped: a big library's list is tens of MB of JSON; about a tenth of that compressed
func gzipped(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			h(w, r)
			return
		}
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Add("Vary", "Accept-Encoding")
		gz, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
		defer gz.Close()
		h(gzWriter{w, gz}, r)
	}
}

type gzWriter struct {
	http.ResponseWriter
	gz *gzip.Writer
}

func (g gzWriter) Write(b []byte) (int, error) { return g.gz.Write(b) }

func bad(w http.ResponseWriter, msg string) { fail(w, http.StatusBadRequest, errors.New(msg)) }

func clientID(r *http.Request) string {
	c := r.URL.Query().Get("client")
	if c == "" || len(c) > 64 {
		c = "default"
	}
	return c
}

func fileFormat(path string) string {
	return strings.ToUpper(strings.TrimPrefix(filepath.Ext(path), "."))
}

// libraries: what the page lists, with counts (caller holds no lock)
func (s *Server) libraries() []map[string]any {
	s.Store.RLock()
	defer s.Store.RUnlock()
	out := []map[string]any{}
	for _, l := range s.Store.DB.Libraries {
		n, miss := 0, 0
		for _, it := range s.Store.DB.Items {
			if it.Lib == l.ID {
				if it.Missing != 0 {
					miss++
				} else {
					n++
				}
			}
		}
		out = append(out, map[string]any{"id": l.ID, "name": l.Name, "folders": l.Folders, "type": l.Type, "videos": n, "missing": miss})
	}
	return out
}

// ----- libraries

type libIn struct {
	Name    string   `json:"name"`
	Folders []string `json:"folders"`
	Type    string   `json:"type"` // "" mixed, "tv", "movies"
}

func (in *libIn) check() string {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return "Give the library a name."
	}
	var f []string
	for _, p := range in.Folders {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		st, err := os.Stat(p)
		if err != nil || !st.IsDir() {
			return "Can't open the folder " + p
		}
		f = append(f, filepath.Clean(p))
	}
	if len(f) == 0 {
		return "Add at least one folder."
	}
	in.Folders = f
	return ""
}

func (s *Server) addLibrary(w http.ResponseWriter, r *http.Request) {
	var in libIn
	if err := readJSON(r, &in); err != nil {
		bad(w, err.Error())
		return
	}
	if msg := in.check(); msg != "" {
		bad(w, msg)
		return
	}
	s.Store.Lock()
	id := library.ShowID("lib", in.Name+time.Now().String())[:8]
	s.Store.DB.Libraries = append(s.Store.DB.Libraries, &library.Library{ID: id, Name: in.Name, Folders: in.Folders, Type: library.LibType(in.Type)})
	s.Store.Unlock()
	s.Store.Save()
	s.Scanner.StartLibs(false, []string{id})
	writeJSON(w, map[string]string{"id": id})
}

func (s *Server) editLibrary(w http.ResponseWriter, r *http.Request) {
	var in libIn
	if err := readJSON(r, &in); err != nil {
		bad(w, err.Error())
		return
	}
	if msg := in.check(); msg != "" {
		bad(w, msg)
		return
	}
	s.Store.Lock()
	l := s.Store.Lib(r.PathValue("id"))
	if l != nil {
		l.Name, l.Folders, l.Type = in.Name, in.Folders, library.LibType(in.Type)
	}
	s.Store.Unlock()
	if l == nil {
		http.NotFound(w, r)
		return
	}
	s.Store.Save()
	s.Scanner.StartLibs(false, []string{l.ID})
	w.WriteHeader(http.StatusNoContent)
}

// Removing a library forgets its videos (the files themselves are never touched).
func (s *Server) deleteLibrary(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.Store.Lock()
	libs := s.Store.DB.Libraries[:0]
	for _, l := range s.Store.DB.Libraries {
		if l.ID != id {
			libs = append(libs, l)
		}
	}
	s.Store.DB.Libraries = libs
	for k, it := range s.Store.DB.Items {
		if it.Lib == id {
			delete(s.Store.DB.Items, k)
		}
	}
	for k, sh := range s.Store.DB.Shows {
		if sh.Lib == id {
			delete(s.Store.DB.Shows, k)
		}
	}
	s.Store.Unlock()
	s.Store.Save()
	w.WriteHeader(http.StatusNoContent)
}

// scanNow: ?lib=<id> scans that library only; ?refresh=1 reads every file's info again.
func (s *Server) scanNow(w http.ResponseWriter, r *http.Request) {
	var ids []string
	if id := r.URL.Query().Get("lib"); id != "" {
		ids = []string{id}
	}
	writeJSON(w, map[string]bool{"started": s.Scanner.StartLibs(r.URL.Query().Get("refresh") == "1", ids)})
}

func (s *Server) scanStop(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]bool{"stopping": s.Scanner.Stop()})
}

// A folder picker for the page: the folders inside path ("" = the drives / top level).
func (s *Server) browse(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	type D struct {
		Name string `json:"name"`
		Path string `json:"path"`
	}
	dirs := []D{}
	if p == "" {
		if runtime.GOOS == "windows" {
			for c := 'A'; c <= 'Z'; c++ {
				d := string(c) + `:\`
				if _, err := os.Stat(d); err == nil {
					dirs = append(dirs, D{d, d})
				}
			}
		} else {
			home, _ := os.UserHomeDir()
			dirs = append(dirs, D{"Home", home}, D{"/", "/"})
			if runtime.GOOS == "darwin" {
				dirs = append(dirs, D{"Volumes (drives and shares)", "/Volumes"})
			} else {
				dirs = append(dirs, D{"/media", "/media"}, D{"/mnt", "/mnt"})
			}
		}
		writeJSON(w, map[string]any{"path": "", "parent": "", "dirs": dirs})
		return
	}
	ents, err := os.ReadDir(p)
	if err != nil {
		bad(w, "Can't open "+p)
		return
	}
	for _, e := range ents {
		n := e.Name()
		if strings.HasPrefix(n, ".") || strings.HasPrefix(n, "$") {
			continue
		}
		if e.IsDir() {
			dirs = append(dirs, D{n, filepath.Join(p, n)})
		}
	}
	sort.Slice(dirs, func(i, j int) bool { return strings.ToLower(dirs[i].Name) < strings.ToLower(dirs[j].Name) })
	parent := filepath.Dir(p)
	if parent == p {
		parent = ""
	}
	writeJSON(w, map[string]any{"path": p, "parent": parent, "dirs": dirs})
}

// ----- browsing

// groupMembers: every present film and extra by group id. Caller holds a read lock.
func (s *Server) groupMembers() map[string][]*library.Item {
	g := map[string][]*library.Item{}
	for _, it := range s.Store.DB.Items {
		if it.Group != "" && it.Missing == 0 {
			g[it.Group] = append(g[it.Group], it)
		}
	}
	return g
}

// sortGroup: the film(s) first, then the extras by kind (trailers, featurettes, ...) and title.
func sortGroup(m []*library.Item) {
	sort.Slice(m, func(i, j int) bool {
		a, b := m[i], m[j]
		if (a.Extra == "") != (b.Extra == "") {
			return a.Extra == ""
		}
		if a.Extra != b.Extra {
			return library.ExtraOrder(a.Extra) < library.ExtraOrder(b.Extra)
		}
		if ta, tb := library.Norm(a.Info().Title), library.Norm(b.Info().Title); ta != tb {
			return ta < tb
		}
		return a.Path < b.Path
	})
}

func kindOf(it *library.Item, libType string) string {
	if k := it.Info().Kind; k != "" {
		return library.KindOf(k)
	}
	return library.DefaultKind(libType)
}

// GET /api/libraries/{id}/items: everything the page needs to browse a library -- its titles, its
// shows, its films' extras -- with this browser's place in each.
func (s *Server) libItems(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.Store.RLock()
	defer s.Store.RUnlock()
	type I struct {
		ID       string       `json:"id"`
		Path     string       `json:"path"`
		Missing  bool         `json:"missing,omitempty"`
		Info     library.Info `json:"info"`
		Detected library.Info `json:"detected"`
		Edit     library.Info `json:"edit"`
		Source   string       `json:"source"`
		Poster   bool         `json:"poster"`
		PosterBy string       `json:"posterBy,omitempty"`
		ShowID   string       `json:"showId,omitempty"`
		Kind     string       `json:"kind"`
		Added    int64        `json:"added"`
		Fmt      string       `json:"fmt"`
		DurMs    int64        `json:"dur,omitempty"`
		W        int          `json:"w,omitempty"`
		H        int          `json:"h,omitempty"`
		Pos      int64        `json:"pos,omitempty"`
		Watched  bool         `json:"watched,omitempty"`
		Extra    string       `json:"extra,omitempty"`
		Label    string       `json:"label,omitempty"`
		Group    string       `json:"group,omitempty"`
		Foreign  bool         `json:"foreign,omitempty"`
		Conv3D   *conv3d      `json:"conv3d,omitempty"` // a 3D version made ahead (or being made)
	}
	type G struct {
		Main   string   `json:"main,omitempty"`
		Title  string   `json:"title,omitempty"`
		Year   int      `json:"year,omitempty"`
		Extras []string `json:"extras"`
		Here   bool     `json:"here"`
	}
	type S struct {
		ID       string       `json:"id"`
		Info     library.Info `json:"info"`
		Detected library.Info `json:"detected"`
		Edit     library.Info `json:"edit"`
		Poster   bool         `json:"poster"`
		PosterBy string       `json:"posterBy,omitempty"`
	}
	items, shows := []I{}, []S{}
	prog := s.Store.DB.Progress[clientID(r)]
	var jobs map[string]stream.Job
	if s.Jobs != nil {
		jobs = s.Jobs.ForItems()
	}
	libType := ""
	if l := s.Store.Lib(id); l != nil {
		libType = l.Type
	}
	members := s.groupMembers()
	groups := map[string]*G{}
	foreign := map[string]bool{}
	for gid, m := range members {
		sortGroup(m)
		mine := false
		for _, it := range m {
			if it.Lib == id {
				mine = true
			}
		}
		if !mine {
			continue
		}
		g := &G{Extras: []string{}}
		if m[0].Extra == "" {
			g.Main, g.Here = m[0].ID, m[0].Lib == id
		} else if m[0].Lib == id { // extras without their film: named after the film's folder
			var p library.Parsed
			if l := s.Store.Lib(m[0].Lib); l != nil {
				if _, _, d := library.ExtraOf(m[0].Path, l.Folders); d != "" {
					p = library.ParseName(filepath.Base(d) + ".mkv")
				}
			}
			g.Title, g.Year, g.Here = p.Title, p.Year, true
		}
		for _, it := range m {
			if it.Extra != "" {
				g.Extras = append(g.Extras, it.ID)
				if it.Lib != id && g.Main != "" && g.Here {
					foreign[it.ID] = true
				}
			}
		}
		groups[gid] = g
	}
	for _, it := range s.Store.DB.Items {
		if it.Lib != id && !foreign[it.ID] {
			continue
		}
		x := I{ID: it.ID, Path: it.Path, Missing: it.Missing != 0, Info: it.Info(), Detected: it.Detected,
			Edit: it.Edit, Source: it.Source, Poster: it.Poster != "", PosterBy: it.PosterBy,
			Kind: kindOf(it, libType), Added: it.Added, Fmt: fileFormat(it.Path)}
		if it.Media != nil {
			x.DurMs, x.W, x.H = it.Media.DurMs, it.Media.W, it.Media.H
		}
		if a := app3D(it.Path, x.Info.Is3D); a != x.Info.Is3D {
			x.Info.Is3D, x.W = a, x.W*2
		}
		if p := prog[it.ID]; p != nil {
			x.Pos, x.Watched = p.PosMs, p.Watched
		}
		if j, ok := jobs[it.ID]; ok {
			x.Conv3D = &conv3d{State: j.State, Progress: j.Progress, Tier: j.Tier, H: j.H, Job: j.ID}
		}
		if it.IsEpisode() {
			x.ShowID = library.ShowID(id, x.Info.Show)
			x.Kind = "episode"
		}
		x.Extra, x.Group, x.Foreign = it.Extra, it.Group, it.Lib != id
		if it.Extra != "" {
			x.Label = library.ExtraName(it.Extra, x.Info.Title)
		}
		items = append(items, x)
	}
	for _, sh := range s.Store.DB.Shows {
		if sh.Lib == id {
			shows = append(shows, S{sh.ID, sh.Info(), sh.Detected, sh.Edit, sh.Poster != "", sh.PosterBy})
		}
	}
	writeJSON(w, map[string]any{"items": items, "shows": shows, "groups": groups})
}

// GET /api/items/{id}: one video, with this browser's place in it (for Resume).
func (s *Server) itemInfo(w http.ResponseWriter, r *http.Request) {
	s.Store.RLock()
	defer s.Store.RUnlock()
	it := s.Store.DB.Items[r.PathValue("id")]
	if it == nil {
		http.NotFound(w, r)
		return
	}
	in := it.Info()
	out := map[string]any{"id": it.ID, "title": in.Title, "is3d": app3D(it.Path, in.Is3D), "fmt": fileFormat(it.Path)}
	if it.IsEpisode() {
		out["show"], out["season"], out["episode"] = in.Show, in.Season, in.Episode
	}
	if it.Media != nil {
		out["dur"] = it.Media.DurMs
	}
	if p := s.Store.DB.Progress[clientID(r)][it.ID]; p != nil {
		out["pos"], out["watched"] = p.PosMs, p.Watched
	}
	writeJSON(w, out)
}

// ----- posters

func (s *Server) sendPoster(w http.ResponseWriter, r *http.Request, fn string) {
	if fn == "" {
		http.NotFound(w, r)
		return
	}
	pw, _ := strconv.Atoi(r.URL.Query().Get("w"))
	ph, _ := strconv.Atoi(r.URL.Query().Get("h"))
	p, err := s.Posters.Sized(fn, pw, ph)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "max-age=300")
	http.ServeFile(w, r, p)
}

func (s *Server) itemPoster(w http.ResponseWriter, r *http.Request) {
	s.Store.RLock()
	fn := ""
	if it := s.Store.DB.Items[r.PathValue("id")]; it != nil {
		fn = it.Poster
	}
	s.Store.RUnlock()
	s.sendPoster(w, r, fn)
}

func (s *Server) showPoster(w http.ResponseWriter, r *http.Request) {
	s.Store.RLock()
	fn := ""
	if sh := s.Store.DB.Shows[r.PathValue("id")]; sh != nil {
		fn = sh.Poster
	}
	s.Store.RUnlock()
	s.sendPoster(w, r, fn)
}

func (s *Server) uploadItemPoster(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(io.LimitReader(r.Body, 16<<20))
	if err != nil {
		bad(w, err.Error())
		return
	}
	id := r.PathValue("id")
	s.Store.RLock()
	ok := s.Store.DB.Items[id] != nil
	s.Store.RUnlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	fn, err := s.Posters.SaveBytes(id, data)
	if err != nil {
		bad(w, "That isn't a JPEG or PNG image.")
		return
	}
	s.Store.Lock()
	if it := s.Store.DB.Items[id]; it != nil {
		it.Poster, it.PosterBy = fn, "user"
	}
	s.Store.Unlock()
	s.Store.Dirty()
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) uploadShowPoster(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(io.LimitReader(r.Body, 16<<20))
	if err != nil {
		bad(w, err.Error())
		return
	}
	id := r.PathValue("id")
	s.Store.RLock()
	ok := s.Store.DB.Shows[id] != nil
	s.Store.RUnlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	fn, err := s.Posters.SaveBytes("show-"+id, data)
	if err != nil {
		bad(w, "That isn't a JPEG or PNG image.")
		return
	}
	s.Store.Lock()
	if sh := s.Store.DB.Shows[id]; sh != nil {
		sh.Poster, sh.PosterBy = fn, "user"
	}
	s.Store.Unlock()
	s.Store.Dirty()
	w.WriteHeader(http.StatusNoContent)
}

// ----- edits

func (s *Server) editItem(w http.ResponseWriter, r *http.Request) {
	var in library.Info
	if err := readJSON(r, &in); err != nil {
		bad(w, err.Error())
		return
	}
	switch in.Is3D {
	case "", "2d", "hsbs", "fsbs", "hou", "fou":
	case "3d":
		in.Is3D = "hsbs"
	default:
		in.Is3D = ""
	}
	if in.Kind != "" {
		in.Kind = library.KindOf(in.Kind)
	}
	s.Store.Lock()
	it := s.Store.DB.Items[r.PathValue("id")]
	if it != nil {
		it.Edit = in
	}
	s.Store.Unlock()
	if it == nil {
		http.NotFound(w, r)
		return
	}
	s.Store.Dirty()
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) editShow(w http.ResponseWriter, r *http.Request) {
	var in library.Info
	if err := readJSON(r, &in); err != nil {
		bad(w, err.Error())
		return
	}
	s.Store.Lock()
	sh := s.Store.DB.Shows[r.PathValue("id")]
	if sh != nil {
		sh.Edit = in
	}
	s.Store.Unlock()
	if sh == nil {
		http.NotFound(w, r)
		return
	}
	s.Store.Dirty()
	w.WriteHeader(http.StatusNoContent)
}

// ----- TMDB

var reTmdbPick = regexp.MustCompile(`^tmdb:(movie|tvshow):(\d+)$`)

// GET /api/search?q=&tv=1: TMDB's matches for a title, "Title (1994)", or an IMDb id.
func (s *Server) searchTMDB(w http.ResponseWriter, r *http.Request) {
	type C struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		Year  int    `json:"year"`
		Type  string `json:"type"`
		Art   string `json:"art"`
	}
	q := r.URL.Query().Get("q")
	tvOnly := r.URL.Query().Get("tv") == "1"
	out := []C{}
	c := s.Scanner.TMDB()
	if c == nil {
		bad(w, "TMDB lookups are turned off in Settings.")
		return
	}
	if strings.TrimSpace(q) != "" {
		hits, err := c.Lookup(q)
		if err != nil && len(hits) == 0 && !errors.Is(err, tmdb.ErrNotFound) {
			log.Printf("TMDB search: %v", err)
		}
		for _, h := range hits {
			t, art := "movie", ""
			if h.TV {
				t = "tvshow"
			} else if tvOnly {
				continue
			}
			if h.Poster != "" {
				art = "https://image.tmdb.org/t/p/w154" + h.Poster
			}
			out = append(out, C{fmt.Sprintf("tmdb:%s:%d", t, h.ID), h.Title, h.Year, t, art})
		}
	}
	writeJSON(w, out)
}

func (s *Server) matchItem(w http.ResponseWriter, r *http.Request) {
	m := reTmdbPick.FindStringSubmatch(r.URL.Query().Get("pick"))
	if m == nil {
		bad(w, "Pick a TMDB result.")
		return
	}
	c := s.Scanner.TMDB()
	if c == nil {
		bad(w, "TMDB lookups are turned off in Settings.")
		return
	}
	n, _ := strconv.Atoi(m[2])
	info, err := c.Details(n, m[1] == "tvshow")
	if err != nil {
		bad(w, "TMDB: "+err.Error())
		return
	}
	id := r.PathValue("id")
	var fn string
	if info.Poster != "" {
		if b, err := c.Poster(info.Poster); err == nil {
			fn, _ = s.Posters.SaveBytes(id, b)
		}
	}
	s.Store.Lock()
	it := s.Store.DB.Items[id]
	if it != nil {
		ed := it.Edit
		ed.Title, ed.Year, ed.Summary = info.Title, info.Year, info.Overview
		ed.Genres, ed.Runtime = strings.Join(info.Genres, ", "), info.Runtime
		it.Edit, it.TMDB, it.TmdbVer = ed, n, library.TmdbVer
		if fn != "" {
			it.Poster, it.PosterBy = fn, "user"
		}
	}
	s.Store.Unlock()
	if it == nil {
		http.NotFound(w, r)
		return
	}
	s.Store.Dirty()
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) matchShow(w http.ResponseWriter, r *http.Request) {
	m := reTmdbPick.FindStringSubmatch(r.URL.Query().Get("pick"))
	if m == nil {
		bad(w, "Pick a TMDB result.")
		return
	}
	c := s.Scanner.TMDB()
	if c == nil {
		bad(w, "TMDB lookups are turned off in Settings.")
		return
	}
	n, _ := strconv.Atoi(m[2])
	info, err := c.Details(n, true)
	if err != nil {
		bad(w, "TMDB: "+err.Error())
		return
	}
	id := r.PathValue("id")
	ed := library.Info{Title: info.Title, Year: info.Year, Summary: info.Overview, Genres: strings.Join(info.Genres, ", ")}
	var fn string
	if info.Poster != "" {
		if b, err := c.Poster(info.Poster); err == nil {
			fn, _ = s.Posters.SaveBytes("show-"+id, b)
		}
	}
	s.Store.Lock()
	sh := s.Store.DB.Shows[id]
	if sh != nil {
		sh.Edit = ed
		sh.TMDB, sh.TmdbVer = &library.ShowTMDB{ID: n, Year: info.Year, Summary: info.Overview, Genres: ed.Genres}, library.TmdbVer
		if fn != "" {
			sh.Poster, sh.PosterBy = fn, "user"
		}
	}
	s.Store.Unlock()
	if sh == nil {
		http.NotFound(w, r)
		return
	}
	s.Store.Dirty()
	w.WriteHeader(http.StatusNoContent)
}

// ----- watch progress (per browser, like each 3DS in Big Top)

// POST /api/items/{id}/progress?pos=ms&dur=ms&state=playing|paused|stopped. Stopping within the
// last tenth (or two minutes) marks it watched and clears the resume point.
func (s *Server) progress(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	pos, _ := strconv.ParseInt(q.Get("pos"), 10, 64)
	dur, _ := strconv.ParseInt(q.Get("dur"), 10, 64)
	client := clientID(r)
	s.Store.Lock()
	it := s.Store.DB.Items[r.PathValue("id")]
	if it == nil {
		s.Store.Unlock()
		http.NotFound(w, r)
		return
	}
	if dur <= 0 {
		dur = int64(it.Info().Runtime) * 60000
	}
	m := s.Store.DB.Progress[client]
	if m == nil {
		m = map[string]*library.Progress{}
		s.Store.DB.Progress[client] = m
	}
	p := m[it.ID]
	if p == nil {
		p = &library.Progress{}
		m[it.ID] = p
	}
	p.PosMs, p.Updated = pos, time.Now().Unix()
	s.touchClient(client) // the app is still there (paused, its stream fetches nothing)
	if dur > 0 && q.Get("state") == "stopped" && (pos >= dur*9/10 || dur-pos < 120000) {
		p.Watched, p.PosMs = true, 0
	}
	s.Store.Unlock()
	s.Store.Dirty()
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) watched(w http.ResponseWriter, r *http.Request) {
	on := r.URL.Query().Get("on") != "0"
	client := clientID(r)
	s.Store.Lock()
	it := s.Store.DB.Items[r.PathValue("id")]
	if it != nil {
		m := s.Store.DB.Progress[client]
		if m == nil {
			m = map[string]*library.Progress{}
			s.Store.DB.Progress[client] = m
		}
		m[it.ID] = &library.Progress{Watched: on, Updated: time.Now().Unix()}
	}
	s.Store.Unlock()
	if it == nil {
		http.NotFound(w, r)
		return
	}
	s.Store.Dirty()
	w.WriteHeader(http.StatusNoContent)
}
