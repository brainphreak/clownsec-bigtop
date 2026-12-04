package appserver

import (
	"encoding/json"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/brainphreak/clownsec-bigtop/internal/library"
	"github.com/brainphreak/clownsec-bigtop/internal/media"
	"github.com/brainphreak/clownsec-bigtop/internal/poster"
	"github.com/brainphreak/clownsec-bigtop/internal/scan"
)

// OpenLibrary opens the library (<data>/library.json), the posters and the scanner. The first time,
// it starts from Big Top's library when Big Top is on this computer -- its titles, the info and
// posters it found, the user's edits, and what was watched -- so a big library isn't read again
// from scratch (moflex files, which this app doesn't play, are left out). Else the folders of the
// first version become libraries: a folder named like "TV" holds TV shows, the rest movies.
func OpenLibrary(dir string, cfg *Config, mt *media.Tool) (*library.Store, *poster.Store, *scan.Scanner, error) {
	fresh := !exists(filepath.Join(dir, "library.json"))
	if fresh {
		if err := importBigTop(dir); err != nil {
			log.Printf("library: Big Top's library not imported: %v", err)
		}
	}
	store, err := library.OpenStore(dir)
	if err != nil {
		return nil, nil, nil, err
	}
	posters, err := poster.Open(dir)
	if err != nil {
		return nil, nil, nil, err
	}
	c := cfg.Snapshot()
	if len(store.DB.Libraries) == 0 && len(c.Folders) > 0 {
		store.Lock()
		for i, f := range c.Folders {
			if st, err := os.Stat(f); err != nil || !st.IsDir() {
				continue
			}
			base := filepath.Base(f)
			t := library.TypeMovies
			if reTV.MatchString(base) {
				t = library.TypeTV
			}
			store.DB.Libraries = append(store.DB.Libraries, &library.Library{
				ID: library.ShowID("lib", f)[:8], Name: titleCase(base), Folders: []string{f}, Type: t})
			_ = i
		}
		store.Unlock()
		store.Save()
	}
	sc := &scan.Scanner{Store: store, Posters: posters, Media: mt, DataDir: dir}
	sc.SetTMDB(!c.TMDBOff, c.TMDBKey)
	for _, l := range store.DB.Libraries {
		for _, f := range l.Folders {
			if _, err := os.Stat(f); err != nil {
				log.Printf("library %q: can't open %s (%v)", l.Name, f, err)
			}
		}
	}
	return store, posters, sc, nil
}

var reTV = regexp.MustCompile(`(?i)(^|[^a-z])(tv|series|shows?)([^a-z]|$)`)

func titleCase(s string) string {
	if strings.ToUpper(s) == s && len(s) > 3 { // "FULL RIPS" -> "Full Rips"
		w := strings.Fields(strings.ToLower(s))
		for i, x := range w {
			w[i] = strings.ToUpper(x[:1]) + x[1:]
		}
		return strings.Join(w, " ")
	}
	return s
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// bigTopDir: Big Top's data folder on this computer.
func bigTopDir() string {
	base, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	if runtime.GOOS == "linux" {
		return filepath.Join(base, "clownsec-bigtop")
	}
	return filepath.Join(base, "Clownsec Big Top")
}

func importBigTop(dir string) error {
	bt := bigTopDir()
	b, err := os.ReadFile(filepath.Join(bt, "bigtop.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil // no Big Top here
		}
		return err
	}
	var db library.DB
	if err := json.Unmarshal(b, &db); err != nil {
		return err
	}
	// moflex files out, and libraries left with nothing
	n := 0
	keepLib := map[string]bool{}
	for id, it := range db.Items {
		if library.IsMoflex(it.Path) {
			delete(db.Items, id)
			continue
		}
		it.Super, it.Catalog = false, ""
		keepLib[it.Lib] = true
		n++
	}
	var libs []*library.Library
	for _, l := range db.Libraries {
		if keepLib[l.ID] {
			if l.Type == library.TypeMixed { // separate Movies and TV: by the library's name
				l.Type = library.TypeMovies
				if reTV.MatchString(l.Name) {
					l.Type = library.TypeTV
				}
			}
			libs = append(libs, l)
		}
	}
	db.Libraries = libs
	if len(libs) == 0 {
		return nil // only moflex files: nothing to bring over
	}
	for id, sh := range db.Shows {
		if !keepLib[sh.Lib] {
			delete(db.Shows, id)
		}
	}
	// the posters they use
	os.MkdirAll(filepath.Join(dir, "posters"), 0o755)
	copied := 0
	cp := func(fn string) {
		if fn == "" {
			return
		}
		if copyFile(filepath.Join(bt, "posters", filepath.Base(fn)), filepath.Join(dir, "posters", filepath.Base(fn))) == nil {
			copied++
		}
	}
	for _, it := range db.Items {
		cp(it.Poster)
	}
	for _, sh := range db.Shows {
		cp(sh.Poster)
	}
	out, err := json.MarshalIndent(&db, "", " ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "library.json"), out, 0o644); err != nil {
		return err
	}
	log.Printf("library: imported Big Top's library (%d libraries, %d videos, %d shows, %d posters) from %s",
		len(db.Libraries), n, len(db.Shows), copied, bt)
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if st, err := in.Stat(); err == nil {
		os.Chtimes(dst, time.Now(), st.ModTime())
	}
	return out.Close()
}
