package youtube

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Video: a YouTube video as a search or a link lists it.
type Video struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Channel string `json:"channel,omitempty"`
	DurSec  int    `json:"dur,omitempty"`
	Views   int64  `json:"views,omitempty"`
	Live    bool   `json:"live,omitempty"`
	Desc    string `json:"desc,omitempty"`
	Year    int    `json:"year,omitempty"`
	Thumb   string `json:"thumb"`
	Item    string `json:"item,omitempty"` // its library item, once added
}

// The formats: H.264 + AAC up to 1080p where there is (every device decodes it, and FFmpeg turns
// it into the 3DS's stream fastest); else the best up to 1080p.
const formats = "bv*[vcodec^=avc1][height<=1080]+ba[acodec^=mp4a]/bv*[height<=1080]+ba/b[height<=1080]/b"

var reID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

func thumb(id string) string { return "https://i.ytimg.com/vi/" + id + "/mqdefault.jpg" } // 16:9, no bars

// run: yt-dlp's JSON for args
func (t *Tools) run(ctx context.Context, args ...string) ([]byte, error) {
	y, d, err := t.Ensure(ctx)
	if err != nil {
		return nil, err
	}
	a := []string{"-J", "--no-warnings", "--no-update"}
	if d != "" {
		a = append(a, "--js-runtimes", "deno:"+d)
	}
	cmd := exec.CommandContext(ctx, y, append(a, args...)...)
	hide(cmd)
	var eb bytes.Buffer
	cmd.Stderr = &eb
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(eb.String())
		if i := strings.LastIndex(msg, "ERROR: "); i >= 0 {
			msg = msg[i+7:]
		}
		if msg == "" {
			msg = err.Error()
		}
		return nil, errors.New(msg)
	}
	return out, nil
}

type entry struct {
	Type       string  `json:"_type"`
	ID         string  `json:"id"`
	Title      string  `json:"title"`
	Channel    string  `json:"channel"`
	Uploader   string  `json:"uploader"`
	Duration   float64 `json:"duration"`
	Views      int64   `json:"view_count"`
	LiveStatus string  `json:"live_status"`
	IsLive     bool    `json:"is_live"`
	Desc       string  `json:"description"`
	UploadDate string  `json:"upload_date"`
	IEKey      string  `json:"ie_key"`
	Extractor  string  `json:"extractor_key"`
	Entries    []entry `json:"entries"`
}

func (e entry) video() Video {
	v := Video{ID: e.ID, Title: e.Title, Channel: e.Channel, DurSec: int(e.Duration), Views: e.Views,
		Live: e.IsLive || e.LiveStatus == "is_live", Desc: e.Desc, Thumb: thumb(e.ID)}
	if v.Channel == "" {
		v.Channel = e.Uploader
	}
	if len(e.UploadDate) >= 4 {
		fmt.Sscanf(e.UploadDate[:4], "%d", &v.Year)
	}
	return v
}

func videos(es []entry) []Video {
	out := []Video{}
	for _, e := range es {
		if len(e.Entries) > 0 { // a channel's tabs: their videos
			out = append(out, videos(e.Entries)...)
			continue
		}
		if !reID.MatchString(e.ID) || (e.IEKey != "" && e.IEKey != "Youtube") {
			continue // a channel or playlist link among the results
		}
		out = append(out, e.video())
	}
	return out
}

// Search: YouTube's results for q (n of them).
func (t *Tools) Search(ctx context.Context, q string, n int) ([]Video, error) {
	out, err := t.run(ctx, "--flat-playlist", fmt.Sprintf("ytsearch%d:%s", n, q))
	if err != nil {
		return nil, err
	}
	var e entry
	if err := json.Unmarshal(out, &e); err != nil {
		return nil, err
	}
	return videos(e.Entries), nil
}

// Link: the videos a link names -- one video, or a playlist's or channel's (up to max).
func (t *Tools) Link(ctx context.Context, link string, max int) ([]Video, error) {
	link = strings.TrimSpace(link)
	if reID.MatchString(link) {
		link = "https://www.youtube.com/watch?v=" + link
	}
	if !strings.Contains(link, "youtube.com") && !strings.Contains(link, "youtu.be") {
		return nil, errors.New("that isn't a YouTube link")
	}
	out, err := t.run(ctx, "--flat-playlist", "--playlist-items", fmt.Sprintf("1:%d", max), link)
	if err != nil {
		return nil, err
	}
	var e entry
	if err := json.Unmarshal(out, &e); err != nil {
		return nil, err
	}
	if len(e.Entries) == 0 && reID.MatchString(e.ID) {
		return []Video{e.video()}, nil
	}
	return videos(e.Entries), nil
}

// ---------------------------------------------------------------- a video's streams

type format struct {
	URL      string            `json:"url"`
	Protocol string            `json:"protocol"`
	VCodec   string            `json:"vcodec"`
	ACodec   string            `json:"acodec"`
	W        int               `json:"width"`
	H        int               `json:"height"`
	FPS      float64           `json:"fps"`
	Size     int64             `json:"filesize"`
	Headers  map[string]string `json:"http_headers"`
}

// streams: where a video's picture and sound are, found a little while ago
type streams struct {
	Info  entry
	Video format
	Audio *format // nil: the sound is in Video
	got   time.Time
}

func (s *streams) live() bool { return strings.HasPrefix(s.Video.Protocol, "m3u8") }

var cache = struct {
	sync.Mutex
	m map[string]*streams
}{m: map[string]*streams{}}

// resolve: a video's streams (the addresses last about six hours: found again after three, or
// sooner when YouTube says no -- fresh)
func (t *Tools) resolve(ctx context.Context, id string, fresh bool) (*streams, error) {
	cache.Lock()
	s := cache.m[id]
	cache.Unlock()
	if s != nil && !fresh && time.Since(s.got) < 3*time.Hour {
		return s, nil
	}
	out, err := t.run(ctx, "-f", formats, "https://www.youtube.com/watch?v="+id)
	if err != nil {
		return nil, err
	}
	var r struct {
		entry
		format
		Requested []format `json:"requested_formats"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return nil, err
	}
	s = &streams{Info: r.entry, got: time.Now()}
	switch {
	case len(r.Requested) >= 2:
		s.Video = r.Requested[0]
		a := r.Requested[1]
		if s.Video.VCodec == "none" {
			s.Video, a = a, s.Video
		}
		s.Audio = &a
	case len(r.Requested) == 1:
		s.Video = r.Requested[0]
	default:
		s.Video = r.format
	}
	if s.Video.URL == "" {
		return nil, errors.New("YouTube gave no stream for this video")
	}
	cache.Lock()
	cache.m[id] = s
	cache.Unlock()
	return s, nil
}

// Info: one video's details (for adding it to the library)
func (t *Tools) Info(ctx context.Context, id string) (Video, error) {
	s, err := t.resolve(ctx, id, false)
	if err != nil {
		return Video{}, err
	}
	return s.Info.video(), nil
}
