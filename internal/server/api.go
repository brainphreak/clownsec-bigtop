// Package server is Big Top's HTTP side: the API the 3DS uses (/api), the setup page and its
// API (/, /admin/api), and the video files themselves.
package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/brainphreak/clownsec-bigtop/internal/catalog"
	"github.com/brainphreak/clownsec-bigtop/internal/config"
	"github.com/brainphreak/clownsec-bigtop/internal/depth3d"
	"github.com/brainphreak/clownsec-bigtop/internal/library"
	"github.com/brainphreak/clownsec-bigtop/internal/media"
	"github.com/brainphreak/clownsec-bigtop/internal/poster"
	"github.com/brainphreak/clownsec-bigtop/internal/scan"
	"github.com/brainphreak/clownsec-bigtop/internal/update"
	"github.com/brainphreak/clownsec-bigtop/internal/youtube"
)

type Server struct {
	Cfg     *config.Config
	Store   *library.Store
	Scanner *scan.Scanner
	Posters *poster.Store
	Catalog *catalog.Catalog
	Version string
	Updater *update.Updater
	Media   *media.Tool     // FFmpeg: MP4/MKV/AVI streaming
	Depth3D *depth3d.Engine // 2D to 3D for the streams (conv3d=1)
	DataDir string
	Quit    func()                     // stop Big Top (the setup page's Quit button)
	Restart func(newPath string) error // start this new build and exit (after an update)
	App     http.Handler               // the phone apps' and VR player's side, under /app/ (appserver)
	YouTube *youtube.Lib               // YouTube videos in the library (youtube.go; nil: none)
	// AppStreamSpeed: the apps' own stream timed on a clip (appserver.StreamSpeed)
	AppStreamSpeed func(clip string, m *library.Media, tier, eyeH int, need float64) (float64, error)
}

func (s *Server) Handler() http.Handler {
	m := http.NewServeMux()
	// ---- the 3DS ----
	m.HandleFunc("GET /api/server", s.apiServer)
	m.HandleFunc("GET /api/nettest", s.apiNetTest)
	m.HandleFunc("GET /api/libraries", s.apiLibraries)
	m.HandleFunc("GET /api/libraries/{id}", s.apiLibrary)
	m.HandleFunc("GET /api/shows/{id}", s.apiShow)
	m.HandleFunc("GET /api/shows/{id}/seasons/{n}", s.apiSeason)
	m.HandleFunc("GET /api/shows/{id}/poster", s.apiShowPoster)
	m.HandleFunc("GET /api/groups/{id}", s.apiGroup)
	m.HandleFunc("GET /api/items/{id}", s.apiItem)
	m.HandleFunc("GET /api/items/{id}/poster", s.apiItemPoster)
	m.HandleFunc("GET /api/items/{id}/file", s.apiFile)
	m.HandleFunc("GET /api/items/{id}/stream.ts", s.apiStream)
	m.HandleFunc("GET /api/items/{id}/stream.moflex", s.apiStreamMoflex)
	m.HandleFunc("GET /api/items/{id}/subs", s.apiSubs)
	m.HandleFunc("GET /api/items/{id}/subs/{n}", s.apiSubFile)
	m.HandleFunc("POST /api/items/{id}/progress", s.apiProgress)
	m.HandleFunc("POST /api/items/{id}/watched", s.apiWatched)
	// the browser player
	m.HandleFunc("GET /api/items/{id}/web", s.apiWeb)
	m.HandleFunc("GET /api/web/{sid}/{name}", s.apiWebFile)
	m.HandleFunc("POST /api/web/{sid}/stop", s.apiWebStop)
	m.HandleFunc("GET /api/items/{id}/websubs", s.apiWebSubs)
	m.HandleFunc("GET /api/items/{id}/websubs/{n}", s.apiWebSub)
	m.HandleFunc("GET /api/web/{sid}/alt.pcm", s.apiWebAltPCM)
	m.HandleFunc("GET /api/mirror/sound.pcm", s.apiMirrorSound) // this computer's FFmpeg only
	m.HandleFunc("GET /api/youtube/search", s.apiYTSearch)
	m.HandleFunc("GET /api/youtube/item/{video}", s.apiYTItem)
	// ---- the setup page ----
	s.adminRoutes(m)
	// ---- the phone apps (iPhone, Android) and the VR / XR player ----
	if s.App != nil {
		app := http.StripPrefix("/app", s.App)
		m.HandleFunc("/app/", func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet && headset(r) && r.TLS == nil && (r.URL.Path == "/app/" || r.URL.Path == "/app/index.html") {
				s.toSecureApp(w, r, r.URL.RequestURI())
				return
			}
			app.ServeHTTP(w, r)
		})
		m.Handle("GET /app", http.RedirectHandler("/app/", http.StatusMovedPermanently))
	}
	return logRequests(s.remoteGate(m))
}

// ---- what the 3DS gets ----

// Entry is one row of a list: a movie, a show, or an episode. Kept flat and small -- a 3DS parses it.
type Entry struct {
	Type    string `json:"type"` // "movie", "show", "episode", "group" (a film with extras)
	ID      string `json:"id"`
	Title   string `json:"title"`
	Year    int    `json:"year,omitempty"`
	Summary string `json:"summary,omitempty"`
	Genres  string `json:"genres,omitempty"`
	Runtime int    `json:"runtime,omitempty"`
	Is3D    bool   `json:"is3d"`
	Layout  string `json:"layout,omitempty"` // non-moflex 3D: "hsbs" / "fsbs"
	Poster  bool   `json:"poster"`
	Season  int    `json:"season,omitempty"`
	Episode int    `json:"episode,omitempty"`
	Pos     int64  `json:"pos,omitempty"` // resume point, ms
	Watched bool   `json:"watched,omitempty"`
	Size    int64  `json:"size,omitempty"`
	Super   bool   `json:"super,omitempty"`
	Format  string `json:"fmt,omitempty"`   // the file's container: "MOFLEX", "MP4", "MKV", ...
	Live    bool   `json:"live,omitempty"`  // mirroring: no end, no seeking, no resume point
	Mouse   bool   `json:"mouse,omitempty"` // mirroring: the 3DS can steer this computer's mouse
	// mirroring: the token the 3DS puts in its input packets (UDP, discovery port; /api/items only)
	InputToken string `json:"inputToken,omitempty"`
	Kind       string `json:"kind,omitempty"`     // movies: "movie", "short", "musicvideo"
	Added      int64  `json:"added,omitempty"`    // unix time first found
	Episodes   int    `json:"episodes,omitempty"` // shows/seasons: how many; groups: how many extras
	Seen       int    `json:"seen,omitempty"`     // ...and how many watched
	Audio      string `json:"audio,omitempty"`
	AltAudio   string `json:"altAudio,omitempty"` // every trailer audio track's language, space-separated
	Subs       string `json:"subs,omitempty"`
	Versions   string `json:"versions,omitempty"` // video versions ("COLOR, B&W"): the main one first
	File       string `json:"file,omitempty"`
	// not moflex: the 3DS plays /stream.ts (H.264 + AAC MPEG-TS, New 3DS) instead of /file
	Stream      bool       `json:"stream,omitempty"`
	DurMs       int64      `json:"dur,omitempty"`
	AudioTracks []TrackOut `json:"audioTracks,omitempty"` // stream.ts?audio=n
	BurnSubs    []TrackOut `json:"burnSubs,omitempty"`    // stream.ts?burn=n (picture subtitles)
	StreamErr   string     `json:"streamErr,omitempty"`   // why it can't be streamed now (shown on the 3DS)
	// Conv3D: a 2D stream that can be converted to 3D (stream.ts / stream.moflex with conv3d=1)
	// when the server can (/api/server conv3dOld / conv3dNew)
	Conv3D bool `json:"conv3d,omitempty"`
	// Party: Watching together's code (the 3DS joins it: plays in step with the others)
	Party string `json:"party,omitempty"`
}

// groupsOK: the console lists films with extras as groups (X-BigTop-Features: groups). An older
// player gets every file as its own entry, as before.
func groupsOK(r *http.Request) bool {
	return strings.Contains(r.Header.Get("X-BigTop-Features"), "groups") || r.URL.Query().Get("groups") == "1"
}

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
		if ta, tb := sortKey(a.Info().Title), sortKey(b.Info().Title); ta != tb {
			return ta < tb
		}
		return a.Path < b.Path
	})
}

func clientID(r *http.Request) string {
	c := r.Header.Get("X-BigTop-Client")
	if c == "" {
		c = r.URL.Query().Get("client")
	}
	if c == "" || len(c) > 64 {
		c = "default"
	}
	return c
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && s[n]&0xC0 == 0x80 { // not mid UTF-8 character
		n--
	}
	return s[:n] + "..."
}

// kindOf: a title's kind -- its own (detected or edited), else its catalog entry's (titles matched
// before Big Top recorded kinds), else a movie.
func (s *Server) kindOf(it *library.Item) string {
	if k := it.Info().Kind; k != "" {
		return library.KindOf(k)
	}
	if it.Catalog != "" && s.Catalog != nil {
		if e := s.Catalog.ByID(it.Catalog); e != nil {
			return library.KindOf(e.Type)
		}
	}
	return "movie"
}

// fileFormat: a file's container as shown to people ("MOFLEX", "MP4", "MKV", ...).
func fileFormat(path string) string {
	return strings.ToUpper(strings.TrimPrefix(filepath.Ext(path), "."))
}

// itemEntry: caller holds a read lock.
func (s *Server) itemEntry(it *library.Item, client string, full bool) Entry {
	in := it.Info()
	e := Entry{Type: "movie", ID: it.ID, Title: in.Title, Year: in.Year, Genres: in.Genres,
		Runtime: in.Runtime, Is3D: library.Stereo3D(in.Is3D), Poster: it.Poster != "", Size: it.Size, Super: it.Super,
		Kind: s.kindOf(it), Added: it.Added}
	switch in.Is3D {
	case "hsbs", "fsbs":
		e.Layout = in.Is3D
	case "hou", "fou": // the 3DS has no over/under: Big Top sends it side by side (media.OUFilter)
		e.Layout = "fsbs"
	}
	if it.IsEpisode() {
		e.Type, e.Season, e.Episode = "episode", in.Season, in.Episode
		if e.Title == "" {
			e.Title = "Episode " + strconv.Itoa(in.Episode)
		}
	}
	if it.Extra != "" {
		e.Title = library.ExtraName(it.Extra, in.Title)
	}
	if e.Title == "" {
		e.Title = strings.TrimSuffix(filepath.Base(it.Path), filepath.Ext(it.Path))
	}
	e.Format = fileFormat(it.Path)
	e.Summary = in.Summary
	if !full {
		e.Summary = clip(e.Summary, 400)
	} else {
		e.Audio, e.AltAudio, e.Subs, e.File = it.Audio, it.AltAudio, strings.Join(it.Subs, " "), filepath.Base(it.Path)
		if len(it.AltAudios) > 0 { // a library scanned before multi-track files keeps only AltAudio
			e.AltAudio = strings.Join(it.AltAudios, " ")
		}
		e.Versions = strings.Join(it.Versions, ", ")
	}
	if !library.IsMoflex(it.Path) {
		e.Stream = true
		e.Conv3D = !library.Stereo3D(in.Is3D)
		if full && !s.Media.Available() {
			e.StreamErr = "This video needs FFmpeg on the Big Top computer. Open Big Top's setup page to get it."
		} else if full && it.Media == nil {
			e.StreamErr = "Big Top can't read this video file."
		}
		if m := it.Media; m != nil {
			e.DurMs = m.DurMs
			if full {
				e.AudioTracks = trackList(m.Audio, true)
				e.BurnSubs = trackList(burnable(m), false)
			}
		}
	}
	if p := s.Store.DB.Progress[client][it.ID]; p != nil {
		e.Pos, e.Watched = p.PosMs, p.Watched
	}
	return e
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func (s *Server) apiServer(w http.ResponseWriter, r *http.Request) {
	c := s.Cfg.Snapshot()
	// 2D to 3D: conv3d = it can be asked for (set up here); conv3dOld / conv3dNew = this computer's
	// setup test showed it streams fast enough for that kind of 3DS (the 3DS offers it then, and
	// otherwise lets it be turned on by hand with a warning)
	avail := s.Depth3D != nil && s.Depth3D.Ready()
	old, nw := c.Conv3D()
	writeJSON(w, map[string]any{"service": "clownsec-bigtop", "name": c.Name, "id": c.ID, "version": s.Version,
		"conv3d": avail, "conv3dOld": avail && old, "conv3dNew": avail && nw})
}

// GET /api/nettest?kb=n: n KB (at most 32 MB, default 4 MB) of data that doesn't compress, for the
// 3DS's connection test -- how fast and how steadily this computer's data reaches it over Wi-Fi.
func (s *Server) apiNetTest(w http.ResponseWriter, r *http.Request) {
	kb, _ := strconv.Atoi(r.URL.Query().Get("kb"))
	if kb <= 0 {
		kb = 4096
	}
	if kb > 32768 {
		kb = 32768
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.Itoa(kb*1024))
	w.Header().Set("Cache-Control", "no-store")
	buf := make([]byte, 64*1024)
	x := uint32(2463534242)
	for i := 0; i+4 <= len(buf); i += 4 { // xorshift: noise, so nothing on the way can shrink it
		x ^= x << 13
		x ^= x >> 17
		x ^= x << 5
		buf[i], buf[i+1], buf[i+2], buf[i+3] = byte(x), byte(x>>8), byte(x>>16), byte(x>>24)
	}
	for left := kb * 1024; left > 0; {
		n := len(buf)
		if n > left {
			n = left
		}
		if _, err := w.Write(buf[:n]); err != nil {
			return
		}
		left -= n
	}
}

func (s *Server) apiLibraries(w http.ResponseWriter, r *http.Request) {
	s.Store.RLock()
	defer s.Store.RUnlock()
	type L struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Movies int    `json:"movies"`
		Shows  int    `json:"shows"`
	}
	out := []L{}
	for _, l := range s.Store.DB.Libraries {
		x := L{ID: l.ID, Name: l.Name}
		shows := map[string]bool{}
		for _, it := range s.Store.DB.Items {
			if it.Lib != l.ID || it.Missing != 0 {
				continue
			}
			if it.IsEpisode() {
				shows[library.ShowID(l.ID, it.Info().Show)] = true
			} else if it.Extra == "" {
				x.Movies++
			}
		}
		x.Shows = len(shows)
		out = append(out, x)
	}
	if s.YouTube != nil && s.Store.Lib(library.YouTubeLib) == nil { // there to search, before anything's added
		out = append(out, L{ID: library.YouTubeLib, Name: "YouTube"})
	}
	if n := len(s.partyEntries(clientID(r))); n > 0 {
		out = append(out, L{ID: partyLib, Name: "Watching together", Movies: n})
	}
	if s.mirrorOK(r) {
		if n := len(s.mirrorEntries()); n > 0 {
			out = append(out, L{ID: mirrorLib, Name: "Mirroring", Movies: n})
		}
	}
	writeJSON(w, out)
}

// sortKey orders titles the way a shelf does: "The Matrix" under M.
func sortKey(t string) string { return library.Norm(t) }

// pageOf applies ?start=&size= (the 3DS asks in pages when a list is big).
func pageOf[T any](r *http.Request, all []T) (int, []T) {
	start, _ := strconv.Atoi(r.URL.Query().Get("start"))
	size, _ := strconv.Atoi(r.URL.Query().Get("size"))
	if start < 0 || start > len(all) {
		start = len(all)
	}
	end := len(all)
	if size > 0 && start+size < end {
		end = start + size
	}
	return len(all), all[start:end]
}

// A library: its movies and its shows, together, by title.
func (s *Server) apiLibrary(w http.ResponseWriter, r *http.Request) {
	id, client := r.PathValue("id"), clientID(r)
	if id == mirrorLib {
		s.apiMirrorList(w, r)
		return
	}
	s.Store.RLock()
	defer s.Store.RUnlock()
	if id == partyLib {
		list := s.partyEntriesLocked(client)
		total, page := pageOf(r, list)
		writeJSON(w, map[string]any{"total": total, "items": page})
		return
	}
	if id == library.YouTubeLib && s.YouTube != nil {
		s.ytLibrary(w, r)
		return
	}
	if s.Store.Lib(id) == nil {
		http.NotFound(w, r)
		return
	}
	var list []Entry
	shows := map[string]*Entry{}
	grouped := groupsOK(r)
	var members map[string][]*library.Item
	inGroup := map[string]bool{}
	if grouped {
		members = s.groupMembers()
	}
	for _, it := range s.Store.DB.Items {
		if it.Lib != id || it.Missing != 0 {
			continue
		}
		if grouped && it.Group != "" && !it.IsEpisode() {
			inGroup[it.Group] = true
			continue
		}
		if !it.IsEpisode() {
			list = append(list, s.itemEntry(it, client, false))
			continue
		}
		sid := library.ShowID(id, it.Info().Show)
		e := shows[sid]
		if e == nil {
			e = s.showEntry(sid, it.Info().Show)
			shows[sid] = e
		}
		e.Episodes++
		if library.Stereo3D(it.Info().Is3D) {
			e.Is3D = true // a show is 3D when its episodes are (any of them)
		}
		if p := s.Store.DB.Progress[client][it.ID]; p != nil && p.Watched {
			e.Seen++
		}
	}
	for _, e := range shows {
		list = append(list, *e)
	}
	for gid := range inGroup {
		if e, ok := s.groupEntry(gid, id, members[gid], client); ok {
			list = append(list, e)
		}
	}
	sort.Slice(list, func(i, j int) bool {
		a, b := sortKey(list[i].Title), sortKey(list[j].Title)
		if a != b {
			return a < b
		}
		return list[i].Year < list[j].Year
	})
	total, page := pageOf(r, list)
	writeJSON(w, map[string]any{"total": total, "items": page})
}

// groupEntry: a film with extras, as one row of library lib -- the film's own row (its id, so
// its poster and info are the film's) with type "group". It is listed in the film's library; a
// group whose film is nowhere to be found is listed under its extras' library, named after their
// folder. ok = false: list it elsewhere. Caller holds a read lock.
func (s *Server) groupEntry(gid, lib string, m []*library.Item, client string) (Entry, bool) {
	sortGroup(m)
	if len(m) == 0 {
		return Entry{}, false
	}
	extras := 0
	for _, it := range m {
		if it.Extra != "" {
			extras++
		}
	}
	var e Entry
	if main := m[0]; main.Extra == "" {
		if main.Lib != lib {
			return Entry{}, false
		}
		e = s.itemEntry(main, client, false)
	} else {
		if main.Lib != lib {
			return Entry{}, false
		}
		var p library.Parsed // named after the film's folder ("Angel (1983) {imdb-...}")
		if l := s.Store.Lib(main.Lib); l != nil {
			if _, _, d := library.ExtraOf(main.Path, l.Folders); d != "" {
				p = library.ParseName(filepath.Base(d) + ".mkv")
			}
		}
		e = Entry{ID: gid, Title: p.Title, Year: p.Year, Kind: "movie", Added: main.Added}
		for _, it := range m {
			if it.Added > e.Added {
				e.Added = it.Added
			}
		}
	}
	e.Type, e.Episodes = "group", extras
	if e.Title == "" {
		e.Title = "Extras"
	}
	return e, true
}

// A film with extras: the film (or films, a folder may hold more than one) and its extras.
// {id} is the group's row id: the film's item id, or the group id when there is no film.
func (s *Server) apiGroup(w http.ResponseWriter, r *http.Request) {
	id, client := r.PathValue("id"), clientID(r)
	s.Store.RLock()
	defer s.Store.RUnlock()
	gid := id
	if it := s.Store.DB.Items[id]; it != nil && it.Group != "" {
		gid = it.Group
	}
	m := s.groupMembers()[gid]
	if len(m) == 0 {
		http.NotFound(w, r)
		return
	}
	sortGroup(m)
	out := make([]Entry, 0, len(m))
	for _, it := range m {
		out = append(out, s.itemEntry(it, client, false))
	}
	writeJSON(w, map[string]any{"total": len(out), "items": out})
}

// showEntry: caller holds a read lock.
func (s *Server) showEntry(sid, fallbackTitle string) *Entry {
	e := &Entry{Type: "show", ID: sid, Title: fallbackTitle}
	if sh := s.Store.DB.Shows[sid]; sh != nil {
		in := sh.Info()
		if in.Title != "" {
			e.Title = in.Title
		}
		e.Year, e.Summary, e.Genres, e.Poster = in.Year, clip(in.Summary, 400), in.Genres, sh.Poster != ""
	}
	return e
}

func (s *Server) episodes(sid, client string) []*library.Item {
	var eps []*library.Item
	for _, it := range s.Store.DB.Items {
		if it.Missing == 0 && it.IsEpisode() && library.ShowID(it.Lib, it.Info().Show) == sid {
			eps = append(eps, it)
		}
	}
	sort.Slice(eps, func(i, j int) bool {
		a, b := eps[i].Info(), eps[j].Info()
		if a.Season != b.Season {
			return seasonOrder(a.Season) < seasonOrder(b.Season)
		}
		if a.Episode != b.Episode {
			return a.Episode < b.Episode
		}
		return eps[i].Path < eps[j].Path // unnumbered ones (a TV library's "Extras"): by file name
	})
	return eps
}

// A show: its seasons.
func (s *Server) apiShow(w http.ResponseWriter, r *http.Request) {
	sid, client := r.PathValue("id"), clientID(r)
	s.Store.RLock()
	defer s.Store.RUnlock()
	eps := s.episodes(sid, client)
	if len(eps) == 0 {
		http.NotFound(w, r)
		return
	}
	show := s.showEntry(sid, eps[0].Info().Show)
	if sh := s.Store.DB.Shows[sid]; sh != nil {
		show.Summary = sh.Info().Summary
	}
	var seasons []Entry
	for _, it := range eps {
		n := it.Info().Season
		if len(seasons) == 0 || seasons[len(seasons)-1].Season != n {
			seasons = append(seasons, Entry{Type: "season", ID: sid + "/" + strconv.Itoa(n),
				Title: seasonTitle(n), Season: n, Poster: show.Poster, Summary: clip(show.Summary, 400)})
		}
		x := &seasons[len(seasons)-1]
		x.Episodes++
		if library.Stereo3D(it.Info().Is3D) {
			x.Is3D, show.Is3D = true, true
		}
		if p := s.Store.DB.Progress[client][it.ID]; p != nil && p.Watched {
			x.Seen++
		}
	}
	writeJSON(w, map[string]any{"show": show, "seasons": seasons})
}

// seasonOrder puts season 0 (the specials) after the numbered seasons, as the 3DS player does,
// so a show starts at S01E01 and plays straight through before its specials.
func seasonOrder(n int) int {
	if n == 0 {
		return 1 << 30
	}
	return n
}

// seasonTitle: season 0 holds the specials.
func seasonTitle(n int) string {
	if n == 0 {
		return "Specials"
	}
	return "Season " + strconv.Itoa(n)
}

// A season: its episodes.
func (s *Server) apiSeason(w http.ResponseWriter, r *http.Request) {
	sid, client := r.PathValue("id"), clientID(r)
	n, _ := strconv.Atoi(r.PathValue("n"))
	s.Store.RLock()
	defer s.Store.RUnlock()
	out := []Entry{}
	for _, it := range s.episodes(sid, client) {
		if it.Info().Season == n {
			out = append(out, s.itemEntry(it, client, false))
		}
	}
	writeJSON(w, map[string]any{"total": len(out), "items": out})
}

func (s *Server) item(w http.ResponseWriter, r *http.Request) *library.Item {
	it := s.Store.DB.Items[r.PathValue("id")]
	if it == nil {
		http.NotFound(w, r)
	}
	return it
}

func (s *Server) apiItem(w http.ResponseWriter, r *http.Request) {
	if isMirror(r.PathValue("id")) {
		s.apiMirrorItem(w, r)
		return
	}
	if s.Media.Available() {
		if _, m, _ := s.mediaOf(r.PathValue("id")); m != nil { // tracks for the page; subtitles readied
			go s.prefetchSubs(r.PathValue("id"))
		}
	}
	s.Store.RLock()
	defer s.Store.RUnlock()
	if it := s.item(w, r); it != nil {
		writeJSON(w, s.itemEntry(it, clientID(r), true))
	}
}

// posters: ?w=&h= gives exactly that size (stretched, never cropped)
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

func (s *Server) apiItemPoster(w http.ResponseWriter, r *http.Request) {
	s.Store.RLock()
	it := s.Store.DB.Items[r.PathValue("id")]
	fn := ""
	if it != nil {
		fn = it.Poster
	}
	s.Store.RUnlock()
	if it == nil && len(r.PathValue("id")) == 11 { // a YouTube search's video
		fn = s.ytPoster(r.PathValue("id"))
	}
	s.sendPoster(w, r, fn)
}

func (s *Server) apiShowPoster(w http.ResponseWriter, r *http.Request) {
	s.Store.RLock()
	sh := s.Store.DB.Shows[r.PathValue("id")]
	fn := ""
	if sh != nil {
		fn = sh.Poster
	}
	s.Store.RUnlock()
	s.sendPoster(w, r, fn)
}

// The video itself, with Range: a seek on the 3DS is a request from that byte on.
func (s *Server) apiFile(w http.ResponseWriter, r *http.Request) {
	s.Store.RLock()
	it := s.Store.DB.Items[r.PathValue("id")]
	path := ""
	if it != nil && it.Missing == 0 {
		path = it.Path
	}
	s.Store.RUnlock()
	if path == "" {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		http.Error(w, "the file can't be opened", http.StatusNotFound)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, "", st.ModTime(), f)
}

// Where a console is in a video: ?pos=ms&dur=ms&state=playing|paused|stopped. Within the last
// tenth (or two minutes) of the video, stopping marks it watched and clears the resume point.
func (s *Server) apiProgress(w http.ResponseWriter, r *http.Request) {
	if isMirror(r.PathValue("id")) { // live: nothing to resume
		w.WriteHeader(http.StatusNoContent)
		return
	}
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
	if dur > 0 && q.Get("state") == "stopped" && (pos >= dur*9/10 || dur-pos < 120000) {
		p.Watched, p.PosMs = true, 0
	}
	s.Store.Unlock()
	s.Store.Dirty()
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) apiWatched(w http.ResponseWriter, r *http.Request) {
	if isMirror(r.PathValue("id")) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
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
