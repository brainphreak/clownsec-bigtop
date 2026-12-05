package youtube

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/brainphreak/clownsec-bigtop/internal/library"
	"github.com/brainphreak/clownsec-bigtop/internal/poster"
)

// Lib: the YouTube library -- videos added from a search or a link.
type Lib struct {
	Tools   *Tools
	Store   *library.Store
	Posters *poster.Store
}

// ItemID: a video's item id (like a file's: 12 hex digits)
func ItemID(vid string) string {
	h := sha1.Sum([]byte(Prefix + vid))
	return hex.EncodeToString(h[:])[:12]
}

// layout: a 3D video's frame, when its title says how (YouTube's 3D uploads are side by side; a
// bare "3D" says nothing -- "3D printing" -- so it stays 2D, and can be set by hand)
var (
	reHSBS = regexp.MustCompile(`(?i)\b(h-?sbs|half[ -]?sbs|half[ -]side[ -]by[ -]side)\b`)
	reFSBS = regexp.MustCompile(`(?i)\b(f-?sbs|full[ -]?sbs|full[ -]side[ -]by[ -]side)\b`)
	reSBS  = regexp.MustCompile(`(?i)\b(sbs|side[ -]by[ -]side|3d[ -]?vr180)\b`)
	reHOU  = regexp.MustCompile(`(?i)\b(h-?ou|half[ -]?ou|over[ -]?under|top[ -]?(and[ -])?bottom|h-?tab)\b`)
	reFOU  = regexp.MustCompile(`(?i)\b(f-?ou|full[ -]?ou|f-?tab)\b`)
	re3D   = regexp.MustCompile(`(?i)\b3-?d\b`)
)

// Layout: a video's 3D frame from its title ("" = 2D)
func Layout(title string) string {
	switch {
	case reFSBS.MatchString(title):
		return "fsbs"
	case reHSBS.MatchString(title):
		return "hsbs"
	case reFOU.MatchString(title):
		return "fou"
	case reHOU.MatchString(title) && re3D.MatchString(title):
		return "hou"
	case reSBS.MatchString(title):
		return "hsbs"
	}
	return ""
}

// ensureLib (Store locked): the YouTube library, made the first time
func (l *Lib) ensureLib() {
	for _, x := range l.Store.DB.Libraries {
		if x.ID == library.YouTubeLib {
			return
		}
	}
	l.Store.DB.Libraries = append(l.Store.DB.Libraries,
		&library.Library{ID: library.YouTubeLib, Name: "YouTube", Folders: []string{}, Type: library.TypeMovies})
}

// Mark: which videos are in the library already
func (l *Lib) Mark(vs []Video) {
	l.Store.RLock()
	defer l.Store.RUnlock()
	for i := range vs {
		id := ItemID(vs[i].ID)
		if it := l.Store.DB.Items[id]; it != nil {
			vs[i].Item = id
		}
	}
}

// Add puts videos in the library (those there already stay as they are): their item ids.
func (l *Lib) Add(vs []Video) []string {
	ids := []string{}
	var posters []Video
	l.Store.Lock()
	l.ensureLib()
	now := time.Now().Unix()
	for i, v := range vs {
		id := ItemID(v.ID)
		ids = append(ids, id)
		if l.Store.DB.Items[id] != nil {
			continue
		}
		det := library.Info{Title: v.Title, Year: v.Year, Runtime: (v.DurSec + 59) / 60, Is3D: Layout(v.Title)}
		sum := v.Desc
		if v.Channel != "" {
			sum = strings.TrimSpace(v.Channel + "\n\n" + sum)
		}
		if len(sum) > 1500 {
			sum = sum[:1500] + "…"
		}
		det.Summary = sum
		it := &library.Item{ID: id, Lib: library.YouTubeLib, Path: Prefix + v.ID,
			Added: now + int64(len(vs)-i), Detected: det, Source: "youtube", TmdbVer: 1 << 20, Rules3D: library.Rules3DVer}
		if fn := "yt-" + v.ID + ".jpg"; isFile(l.Posters.Path(fn)) { // made already (a search showed it)
			it.Poster, it.PosterBy = fn, "youtube"
		} else {
			posters = append(posters, v)
		}
		l.Store.DB.Items[id] = it
	}
	l.Store.Unlock()
	l.Store.Dirty()
	if len(posters) > 0 {
		go l.posters(posters)
	}
	return ids
}

// Remove takes a YouTube video out of the library.
func (l *Lib) Remove(id string) bool {
	l.Store.Lock()
	it := l.Store.DB.Items[id]
	ok := it != nil && library.IsRemote(it.Path)
	if ok {
		delete(l.Store.DB.Items, id)
	}
	l.Store.Unlock()
	if ok {
		l.Store.Dirty()
	}
	return ok
}

// posters: each video's poster, saved for its item
func (l *Lib) posters(vs []Video) {
	for _, v := range vs {
		fn, err := l.Poster(v.ID)
		if err != nil {
			log.Printf("youtube %s: picture: %v", v.ID, err)
			continue
		}
		l.Store.Lock()
		if it := l.Store.DB.Items[ItemID(v.ID)]; it != nil {
			it.Poster, it.PosterBy = fn, "youtube"
		}
		l.Store.Unlock()
		l.Store.Dirty()
	}
}

// Poster: a video's picture in a poster's shape (2:3, the picture across the middle), saved in the
// posters folder (made once): its file name there.
func (l *Lib) Poster(vid string) (string, error) {
	if !reID.MatchString(vid) {
		return "", fmt.Errorf("not a video id")
	}
	name := "yt-" + vid
	if _, err := os.Stat(l.Posters.Path(name + ".jpg")); err == nil {
		return name + ".jpg", nil
	}
	img, err := getImage("https://i.ytimg.com/vi/" + vid + "/maxresdefault.jpg") // not every video has it
	if err != nil {
		img, err = getImage(thumb(vid))
	}
	if err != nil {
		return "", err
	}
	b := img.Bounds()
	const W, H = 480, 720
	canvas := image.NewRGBA(image.Rect(0, 0, W, H))
	draw.Draw(canvas, canvas.Bounds(), &image.Uniform{color.RGBA{18, 18, 22, 255}}, image.Point{}, draw.Src)
	ph := W * b.Dy() / b.Dx()
	pic := poster.Scale(img, W, ph)
	draw.Draw(canvas, image.Rect(0, (H-ph)/2, W, (H-ph)/2+ph), pic, image.Point{}, draw.Src)
	return l.Posters.SaveImage(name, canvas)
}

func getImage(u string) (image.Image, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	img, _, err := image.Decode(io.LimitReader(resp.Body, 8<<20))
	return img, err
}
