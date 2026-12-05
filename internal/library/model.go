package library

import (
	"crypto/sha1"
	"encoding/hex"
	"path/filepath"
	"strconv"
	"strings"
)

// Library is a named set of folders (like a Plex library). Type says what it holds (tvname.go):
// "" mixed -- movies and TV episodes share it and the file names decide; "tv"; "movies".
type Library struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Folders []string `json:"folders"`
	Type    string   `json:"type,omitempty"`
}

// NameKey: how a library's files are read -- an item read another way (the type changed, or the
// TV name rules did) is identified again on the next scan. Mixed libraries keep "".
func (l *Library) NameKey() string {
	switch ParseMode(l.Type) {
	case TypeTV:
		return "tv" + strconv.Itoa(TVNameVer)
	case TypeMovies:
		return "movies"
	}
	return ""
}

// Info is one layer of metadata. The scanner fills Detected from the file (super moflex trailer,
// Clownsec catalog, file name); Edit holds what the user typed in Big Top's page, and wins
// field by field. Empty / zero means "not set".
type Info struct {
	Title    string `json:"title,omitempty"`
	Year     int    `json:"year,omitempty"`
	Summary  string `json:"summary,omitempty"`
	Genres   string `json:"genres,omitempty"`  // "Animation, Family"
	Runtime  int    `json:"runtime,omitempty"` // minutes
	Is3D     string `json:"is3d,omitempty"`    // "", "2d", "3d" (moflex: stereo is in the file), "hsbs", "fsbs" (other formats: how the frame splits)
	Show     string `json:"show,omitempty"`    // episodes: the show's title
	ShowYear int    `json:"showYear,omitempty"`
	Season   int    `json:"season,omitempty"`
	Episode  int    `json:"episode,omitempty"`
	EpTitle  string `json:"epTitle,omitempty"`
	Kind     string `json:"kind,omitempty"`   // not an episode: "movie", "short", "musicvideo" ("" = movie)
	InShow   bool   `json:"inShow,omitempty"` // a TV library's file: its show's even with no S/E number
}

// Kinds a title can be (TV episodes are grouped into shows instead).
var Kinds = []string{"movie", "documentary", "short", "musicvideo", "home"}

// KindOf normalises a kind; anything unknown is a movie.
func KindOf(k string) string {
	for _, x := range Kinds {
		if k == x {
			return k
		}
	}
	return "movie"
}

// over lays the set fields of top over base.
func over(base, top Info) Info {
	r := base
	if top.Title != "" {
		r.Title = top.Title
	}
	if top.Year != 0 {
		r.Year = top.Year
	}
	if top.Summary != "" {
		r.Summary = top.Summary
	}
	if top.Genres != "" {
		r.Genres = top.Genres
	}
	if top.Runtime != 0 {
		r.Runtime = top.Runtime
	}
	if top.Is3D != "" {
		r.Is3D = top.Is3D
	}
	if top.Show != "" {
		r.Show = top.Show
	}
	if top.ShowYear != 0 {
		r.ShowYear = top.ShowYear
	}
	if top.Season != 0 {
		r.Season = top.Season
	}
	if top.Episode != 0 {
		r.Episode = top.Episode
	}
	if top.EpTitle != "" {
		r.EpTitle = top.EpTitle
	}
	if top.Kind != "" {
		r.Kind = top.Kind
	}
	return r
}

// Item is one video file.
type Item struct {
	ID          string `json:"id"`
	Lib         string `json:"lib"`
	Path        string `json:"path"`
	Size        int64  `json:"size"`
	MTime       int64  `json:"mtime"`
	Fingerprint string `json:"fp"`
	Missing     int64  `json:"missing,omitempty"` // unix time the file was last not found (0 = present)
	Added       int64  `json:"added"`
	Checked3D   bool   `json:"c3d,omitempty"` // a moflex whose own frames were checked for 3D (once)
	Rules3D     int    `json:"r3d,omitempty"` // the 3D rules (Rules3DVer) this file was last identified with

	Detected  Info     `json:"detected"`
	Edit      Info     `json:"edit"`
	Source    string   `json:"source"`            // where Detected came from: "super", "catalog", "filename"
	Catalog   string   `json:"catalog,omitempty"` // matched Clownsec catalog entry id
	Super     bool     `json:"super,omitempty"`
	Audio     string   `json:"audio,omitempty"`     // in-band audio language ("ENG")
	AltAudio  string   `json:"altAudio,omitempty"`  // the trailer's second audio track
	AltAudios []string `json:"altAudios,omitempty"` // every trailer audio track (2, 3, ...)
	Versions  []string `json:"versions,omitempty"`  // video versions: the main one's label first, then the alternates
	Subs      []string `json:"subs,omitempty"`      // trailer subtitle languages
	ShowDesc  string   `json:"showDesc,omitempty"`  // a super moflex episode: its show's description
	Poster    string   `json:"poster,omitempty"`    // file in the posters folder
	PosterBy  string   `json:"posterBy,omitempty"`  // "super", "catalog", "user"
	Media     *Media   `json:"media,omitempty"`     // not moflex: what ffprobe found (nil = not probed yet)
	// Plex-style extras (extras.go): Extra is the kind ("interview", "trailer", ...; "" = not an
	// extra); Group is set on every film and extra in a movie folder that has extras (GroupID)
	Extra string `json:"extra,omitempty"`
	Group string `json:"group,omitempty"`
	// TMDB: the movie's TMDB id when its info came from there; TmdbVer: looked up (once per file,
	// whatever came of it -- a miss isn't asked again every scan)
	TMDB    int `json:"tmdb,omitempty"`
	TmdbVer int `json:"tmdbv,omitempty"`
	// Named: the library's NameKey this file was identified under
	Named string `json:"named,omitempty"`
}

// Media is a non-moflex file's streams, as ffprobe reports them. Big Top transcodes these to the
// H.264 + AAC MPEG-TS the 3DS plays.
type Media struct {
	DurMs  int64   `json:"dur"`
	Video  int     `json:"video"` // stream index of the picture (-1 = none)
	W      int     `json:"w,omitempty"`
	H      int     `json:"h,omitempty"`
	SAR    float64 `json:"sar,omitempty"`        // pixel aspect (DVD rips: != 1)
	Interl bool    `json:"interlaced,omitempty"` // needs deinterlacing
	Audio  []Track `json:"audio,omitempty"`
	Subs   []Track `json:"subs,omitempty"`
	Probed int64   `json:"probed"`         // the file's mtime when probed
	FpsNum int     `json:"fpsn,omitempty"` // frame rate (FpsNum/FpsDen), 0 = unknown
	FpsDen int     `json:"fpsd,omitempty"`
	Ver    int     `json:"ver,omitempty"` // what the probe recorded (older entries are probed again)
}

// Rules3DVer: bump when the 3D rules change (name tags, the frame's shape), so files identified
// before are identified once more on the next scan.
const Rules3DVer = 3 // 2: a frame is double-wide over 3:1, not 2.7:1 (2.76:1 films were taken for 3D); 3: a "2D" tag wins, the shape corrects half/full

// ShapeLayout: the frame's shape over what the name says about half and full. A double-wide
// frame (over 3:1: two 16:9 halves are 3.55:1, the widest films 2.76:1) is full side-by-side
// whatever the name says; a "full SBS" frame under 2:1 would have eyes narrower than square, so it
// is half; over/under the same way (a full OU frame is about square or taller, a half one wide).
func ShapeLayout(is3d string, w, h int) string {
	if w <= 0 || h <= 0 {
		return is3d
	}
	r := float64(w) / float64(h)
	switch {
	case r > 3:
		return "fsbs"
	case is3d == "fsbs" && r < 2:
		return "hsbs"
	case is3d == "fou" && r > 1.5:
		return "hou"
	case is3d == "hou" && r < 1:
		return "fou"
	}
	return is3d
}

// ProbeVer: bump when Probe records something new, so entries from before are probed again.
const ProbeVer = 1

// Track is one audio or subtitle stream inside a file.
type Track struct {
	Index    int    `json:"i"` // ffmpeg stream index
	Codec    string `json:"codec"`
	Lang     string `json:"lang,omitempty"`
	Title    string `json:"title,omitempty"`
	Channels int    `json:"ch,omitempty"`
	Default  bool   `json:"default,omitempty"`
	Forced   bool   `json:"forced,omitempty"`
	Image    bool   `json:"image,omitempty"` // a picture subtitle (PGS, DVD): can only be burned in
}

// Stereo3D: any of the 3D values.
func Stereo3D(v string) bool {
	return v == "3d" || v == "hsbs" || v == "fsbs" || v == "hou" || v == "fou"
}

// IsMoflex: a moflex carries its own 3D layout; other formats need half/full SBS said.
func IsMoflex(path string) bool { return strings.EqualFold(filepath.Ext(path), ".moflex") }

// YouTubeLib: the library YouTube videos are added to (internal/youtube); its items' paths are
// "yt:" + the video's id -- not files: nothing scans them, FFmpeg reads them through Big Top.
const YouTubeLib = "youtube"

// IsRemote: an item that isn't a file on this computer (a YouTube video)
func IsRemote(path string) bool { return strings.HasPrefix(path, "yt:") }

// Info is the item's metadata as shown: detected, with the user's edits on top.
func (it *Item) Info() Info { return over(it.Detected, it.Edit) }

// IsEpisode: an item is a TV episode once it has a show and a season or episode number
// (a special can be episode 0 of a season, or any episode of season 0). A TV library's file with
// no number it could read is still its show's (InShow), listed with the specials.
func (it *Item) IsEpisode() bool {
	in := it.Info()
	return in.Show != "" && (in.Season > 0 || in.Episode > 0 || in.InShow)
}

// Show groups episodes. Its id comes from the library + show title, so it is stable.
type Show struct {
	ID       string `json:"id"`
	Lib      string `json:"lib"`
	Detected Info   `json:"detected"`
	Edit     Info   `json:"edit"`
	Catalog  string `json:"catalog,omitempty"`
	Poster   string `json:"poster,omitempty"`
	PosterBy string `json:"posterBy,omitempty"`
	// TMDB: what TMDB said about a show the catalog doesn't know (looked up once)
	TMDB    *ShowTMDB `json:"tmdb,omitempty"`
	TmdbVer int       `json:"tmdbv,omitempty"`
}

type ShowTMDB struct {
	ID      int    `json:"id"`
	Year    int    `json:"year,omitempty"`
	Summary string `json:"summary,omitempty"`
	Genres  string `json:"genres,omitempty"`
}

// TmdbVer: bump when the TMDB lookup changes, so files looked up before are looked up again.
const TmdbVer = 1

func (s *Show) Info() Info { return over(s.Detected, s.Edit) }

// Progress is one console's place in one item.
type Progress struct {
	PosMs   int64 `json:"pos"`
	Watched bool  `json:"watched,omitempty"`
	Updated int64 `json:"t"`
}

func hashID(parts ...string) string {
	h := sha1.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}

// ShowID is the id a show gets in a library.
func ShowID(lib, title string) string { return hashID("show", lib, Norm(title)) }

// Norm folds a title for matching: lower case, letters and digits only, "&" as "and",
// a leading "the " dropped.
func Norm(s string) string {
	s = strings.ToLower(strings.ReplaceAll(s, "&", " and "))
	var b strings.Builder
	space := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r > 127 {
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteRune(r)
			space = false
		} else {
			space = true
		}
	}
	return strings.TrimPrefix(b.String(), "the ")
}
