package youtube

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/brainphreak/clownsec-bigtop/internal/library"
)

// The feed: FFmpeg reads a YouTube video from Big Top, on this computer only.
//
//	/r/{id}/{v|a}  the picture's or the sound's file, any byte range -- fetched from YouTube 10 MB at
//	               a time: one long request is held to about playing speed, short ones come at full
//	               speed (yt-dlp does the same)
//	/v/{id}?t=s    picture and sound together from s seconds, as one stream (NUT): what every
//	               player's FFmpeg opens, like a file (&only=a: the sound alone)

const chunk = 10 << 20

// Prefix: an item's path for a YouTube video
const Prefix = "yt:"

func idOf(path string) string { return strings.TrimPrefix(path, Prefix) }

func (t *Tools) feed() (string, error) {
	t.feedOnce.Do(func() {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			log.Printf("youtube: %v", err)
			return
		}
		t.feedAddr = ln.Addr().String()
		mux := http.NewServeMux()
		mux.HandleFunc("/r/{id}/{part}", t.serveRange)
		mux.HandleFunc("/v/{id}", t.serveJoined)
		go http.Serve(ln, mux)
	})
	if t.feedAddr == "" {
		return "", errors.New("can't start the YouTube feed")
	}
	return t.feedAddr, nil
}

// SoundInput: the same, with only its sound (stream 0) -- for an encoder that takes its picture
// from elsewhere (2D to 3D): it doesn't fetch the picture a second time, and the picture's
// fetching can't hold up its sound.
func (t *Tools) SoundInput(path string, startMs int64) []string {
	addr, _ := t.feed()
	return []string{"-f", "nut", "-i", fmt.Sprintf("http://%s/v/%s?t=%.3f&only=a", addr, idOf(path), float64(startMs)/1000)}
}

// Input: FFmpeg's input options for a YouTube item from startMs.
func (t *Tools) Input(path string, startMs int64) []string {
	addr, _ := t.feed()
	return []string{"-f", "nut", "-i", fmt.Sprintf("http://%s/v/%s?t=%.3f", addr, idOf(path), float64(startMs)/1000)}
}

// Media: a YouTube item's streams as the feed gives them (picture 0, sound 1).
func (t *Tools) Media(path string) (*library.Media, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	s, err := t.resolve(ctx, idOf(path), false)
	if err != nil {
		return nil, err
	}
	m := &library.Media{Video: 0, W: s.Video.W, H: s.Video.H, SAR: 1, DurMs: int64(s.Info.Duration * 1000), Ver: library.ProbeVer}
	if m.W <= 0 || m.H <= 0 {
		m.W, m.H = 1280, 720
	}
	if s.Video.FPS > 0 {
		m.FpsNum, m.FpsDen = int(s.Video.FPS*1000+0.5), 1000
		if f := s.Video.FPS; f == float64(int(f)) {
			m.FpsNum, m.FpsDen = int(f), 1
		}
	}
	if s.Audio != nil || s.Video.ACodec != "none" {
		m.Audio = []library.Track{{Index: 1, Codec: "aac", Channels: 2, Default: true}}
	}
	return m, nil
}

func (t *Tools) serveRange(w http.ResponseWriter, r *http.Request) {
	id, part := r.PathValue("id"), r.PathValue("part")
	ctx := r.Context()
	s, err := t.resolve(ctx, id, false)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	pick := func(s *streams) format {
		if part == "a" && s.Audio != nil {
			return *s.Audio
		}
		return s.Video
	}
	f := pick(s)
	size := f.Size
	for size <= 0 {
		if size, err = upstreamSize(ctx, f); err == nil {
			break
		}
		if !errors.Is(err, errDenied) || !fresh(s) || !pause(ctx, time.Second) {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
	}
	start, end := int64(0), size-1
	status := http.StatusOK
	if rg := r.Header.Get("Range"); strings.HasPrefix(rg, "bytes=") {
		a, b, _ := strings.Cut(strings.TrimPrefix(rg, "bytes="), "-")
		if v, err := strconv.ParseInt(a, 10, 64); err == nil {
			start = v
		}
		if v, err := strconv.ParseInt(b, 10, 64); err == nil && v < end {
			end = v
		}
		if start > end || start >= size {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", size))
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		status = http.StatusPartialContent
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))
	}
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
	w.WriteHeader(status)
	if r.Method == http.MethodHead {
		return
	}
	// fetched ahead of the reader, in its own goroutine: the next 10 MB is asked for while the last
	// is still being read, so no gap opens where one request ends and the next begins (one at a
	// time, the reader waited out each request's start -- every ~55 s at YouTube's usual bitrate)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	ahead := make(chan []byte, aheadPieces)
	go func() {
		defer close(ahead)
		t.fetchAll(ctx, id, s, pick, start, end, func(b []byte) error {
			select {
			case ahead <- b:
				return nil
			case <-ctx.Done():
				return errClient
			}
		})
	}()
	for b := range ahead {
		if _, err := w.Write(b); err != nil {
			return
		}
	}
}

// aheadPieces: how far the fetch may run ahead of the reader, in 64 KB pieces (16 MB)
const aheadPieces = 256

// idle: a request that sends nothing for this long is given up and asked again from where it
// stopped (YouTube can leave a request open and send nothing: a stream sat for minutes)
const idle = 8 * time.Second

// fetchAll: bytes start..end of the stream pick chooses, 10 MB requests one after another, to emit
func (t *Tools) fetchAll(ctx context.Context, id string, s *streams, pick func(*streams) format,
	start, end int64, emit func([]byte) error) {
	f := pick(s)
	off, fails := start, 0
	for off <= end && ctx.Err() == nil {
		ce := min(off+chunk-1, end)
		n, err := fetchRange(ctx, f, off, ce, emit)
		off += n
		if n > 0 {
			fails = 0
		}
		if err == nil {
			continue
		}
		if ctx.Err() != nil || errors.Is(err, errClient) {
			return
		}
		// a new address: YouTube refuses it for its first few seconds (2-4 s) -- the same one again
		// shortly, not yet another new one (which would be refused just the same)
		if errors.Is(err, errDenied) && fresh(s) {
			if !pause(ctx, time.Second) {
				return
			}
			continue
		}
		fails++
		if fails > 4 {
			log.Printf("youtube %s: %v", id, err)
			return
		}
		if errors.Is(err, errDenied) { // the address ran out: a new one
			if s, err = t.resolve(ctx, id, true); err != nil {
				log.Printf("youtube %s: %v", id, err)
				return
			}
			f = pick(s)
		} else if !pause(ctx, time.Duration(fails)*500*time.Millisecond) {
			return
		}
	}
}

// fresh: the streams were found moments ago (YouTube may not take their addresses yet)
func fresh(s *streams) bool { return time.Since(s.got) < 20*time.Second }

// pause waits d (false: the reader went away)
func pause(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

var (
	errDenied  = errors.New("YouTube refused the stream")
	errClient  = errors.New("the reader went away")
	errStalled = errors.New("YouTube stopped sending")
)

func upstream(ctx context.Context, f format, a, b int64) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", f.URL, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range f.Headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", a, b))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	switch {
	case resp.StatusCode == 403 || resp.StatusCode == 410:
		resp.Body.Close()
		return nil, errDenied
	case resp.StatusCode != 206 && resp.StatusCode != 200:
		resp.Body.Close()
		return nil, fmt.Errorf("YouTube: HTTP %d", resp.StatusCode)
	}
	return resp, nil
}

func upstreamSize(ctx context.Context, f format) (int64, error) {
	resp, err := upstream(ctx, f, 0, 0)
	if err != nil {
		return 0, err
	}
	resp.Body.Close()
	if _, tot, ok := strings.Cut(resp.Header.Get("Content-Range"), "/"); ok {
		if n, err := strconv.ParseInt(tot, 10, 64); err == nil && n > 0 {
			return n, nil
		}
	}
	return 0, errors.New("YouTube didn't say the stream's size")
}

// fetchRange sends bytes a..b from YouTube to emit, 64 KB at a time: how many came (and why it
// stopped short). Nothing for idle: errStalled.
func fetchRange(ctx context.Context, f format, a, b int64, emit func([]byte) error) (int64, error) {
	rctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var stalled atomic.Bool
	timer := time.AfterFunc(idle, func() { stalled.Store(true); cancel() })
	defer timer.Stop()
	resp, err := upstream(rctx, f, a, b)
	if err != nil {
		if stalled.Load() {
			return 0, errStalled
		}
		return 0, err
	}
	defer resp.Body.Close()
	var n int64
	for {
		buf := make([]byte, 64<<10) // each its own: it waits in the queue for the reader
		k, rerr := io.ReadFull(resp.Body, buf)
		timer.Reset(idle)
		if k > 0 {
			if err := emit(buf[:k]); err != nil {
				return n, errClient
			}
			n += int64(k)
		}
		switch {
		case rerr == io.EOF || rerr == io.ErrUnexpectedEOF:
			if n < b-a+1 {
				if stalled.Load() {
					return n, errStalled
				}
				return n, io.ErrUnexpectedEOF
			}
			return n, nil
		case rerr != nil:
			if stalled.Load() {
				return n, errStalled
			}
			return n, rerr
		}
	}
}

// serveJoined: picture and sound from ?t= seconds as one NUT stream (FFmpeg copying, not encoding)
func (t *Tools) serveJoined(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ctx := r.Context()
	s, err := t.resolve(ctx, id, false)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	ff := ""
	if t.FFmpeg != nil {
		ff = t.FFmpeg()
	}
	if ff == "" {
		http.Error(w, "ffmpeg not found", http.StatusInternalServerError)
		return
	}
	sec, _ := strconv.ParseFloat(r.URL.Query().Get("t"), 64)
	only := r.URL.Query().Get("only") == "a" // the sound alone
	a := []string{"-hide_banner", "-nostdin", "-v", "error"}
	if s.live() { // a live broadcast: its own playlist (no seeking)
		if ua := s.Video.Headers["User-Agent"]; ua != "" {
			a = append(a, "-user_agent", ua)
		}
		a = append(a, "-i", s.Video.URL)
		if only {
			a = append(a, "-map", "0:a:0")
		} else {
			a = append(a, "-map", "0:v:0", "-map", "0:a:0?")
		}
	} else {
		ss := []string{}
		if sec > 0 {
			ss = []string{"-ss", fmt.Sprintf("%.3f", sec)}
		}
		if only && s.Audio != nil {
			a = append(append(a, ss...), "-i", fmt.Sprintf("http://%s/r/%s/a", t.feedAddr, id), "-map", "0:a:0")
		} else if only {
			a = append(append(a, ss...), "-i", fmt.Sprintf("http://%s/r/%s/v", t.feedAddr, id), "-map", "0:a:0")
		} else if a = append(append(a, ss...), "-i", fmt.Sprintf("http://%s/r/%s/v", t.feedAddr, id)); s.Audio != nil {
			a = append(append(a, ss...), "-i", fmt.Sprintf("http://%s/r/%s/a", t.feedAddr, id))
			a = append(a, "-map", "0:v:0", "-map", "1:a:0")
		} else {
			a = append(a, "-map", "0:v:0", "-map", "0:a:0?")
		}
	}
	a = append(a, "-c", "copy", "-f", "nut", "pipe:1")
	cmd := exec.CommandContext(ctx, ff, a...)
	hide(cmd)
	cmd.WaitDelay = 2 * time.Second
	var eb strings.Builder
	cmd.Stderr = &limited{&eb, 2048}
	w.Header().Set("Content-Type", "application/octet-stream")
	cmd.Stdout = flusher{w, http.NewResponseController(w)}
	if err := cmd.Run(); err != nil && ctx.Err() == nil {
		log.Printf("youtube %s: %v %s", id, err, strings.TrimSpace(eb.String()))
	}
}

type flusher struct {
	w  io.Writer
	rc *http.ResponseController
}

func (f flusher) Write(p []byte) (int, error) {
	n, err := f.w.Write(p)
	f.rc.Flush()
	return n, err
}

type limited struct {
	b *strings.Builder
	n int
}

func (l *limited) Write(p []byte) (int, error) {
	if l.b.Len() < l.n {
		l.b.Write(p[:min(len(p), l.n-l.b.Len())])
	}
	return len(p), nil
}
