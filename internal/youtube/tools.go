// Package youtube: YouTube videos in Big Top's library, played like any file -- on the 3DS, in the
// phone apps, the browser and VR, in 2D, in their own 3D or made 3D live.
//
// yt-dlp finds a video's streams (Big Top downloads it, and keeps it up to date: YouTube changes
// often); a local feed (feed.go) hands FFmpeg the picture and sound as one seekable stream. A
// YouTube video is an item whose path is "yt:" + its id (library.IsRemote).
package youtube

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Tools: yt-dlp, and deno (the JavaScript runtime yt-dlp uses to read YouTube's player; without it
// YouTube gives fewer formats, and yt-dlp says that way is going away).
type Tools struct {
	Dir    string        // where Big Top keeps them (the data folder's "youtube")
	FFmpeg func() string // for the feed

	feedOnce sync.Once
	feedAddr string

	mu      sync.Mutex
	state   string // "", "downloading", "ready", "error"
	err     string
	ytdlp   string
	deno    string
	updated time.Time
	ready   chan struct{}
}

// Status: for the pages
type Status struct {
	State string `json:"state"` // "" (not set up yet), "downloading", "ready", "error"
	Error string `json:"error,omitempty"`
}

func (t *Tools) Status() Status {
	t.mu.Lock()
	defer t.mu.Unlock()
	return Status{t.state, t.err}
}

func exe(n string) string {
	if runtime.GOOS == "windows" {
		return n + ".exe"
	}
	return n
}

// ytdlpAsset: yt-dlp's single-file build for this computer
func ytdlpAsset() string {
	switch runtime.GOOS {
	case "darwin":
		return "yt-dlp_macos"
	case "windows":
		if runtime.GOARCH == "arm64" {
			return "yt-dlp_arm64.exe"
		}
		return "yt-dlp.exe"
	}
	if runtime.GOARCH == "arm64" {
		return "yt-dlp_linux_aarch64"
	}
	return "yt-dlp_linux"
}

// denoAsset: deno's zip for this computer ("" = none)
func denoAsset() string {
	arch := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH]
	os := map[string]string{"darwin": "apple-darwin", "windows": "pc-windows-msvc", "linux": "unknown-linux-gnu"}[runtime.GOOS]
	if arch == "" || os == "" {
		return ""
	}
	return "deno-" + arch + "-" + os + ".zip"
}

// Ensure: yt-dlp ready to use (downloaded the first time; up to date once a day). Waits for a
// download already going.
func (t *Tools) Ensure(ctx context.Context) (ytdlp, deno string, err error) {
	t.mu.Lock()
	if t.state == "ready" {
		y, d := t.ytdlp, t.deno
		if time.Since(t.updated) > 24*time.Hour {
			t.updated = time.Now()
			go t.update(y)
		}
		t.mu.Unlock()
		return y, d, nil
	}
	if t.ready == nil || t.state == "error" {
		t.ready, t.state, t.err = make(chan struct{}), "downloading", ""
		go t.setup(t.ready)
	}
	ch := t.ready
	t.mu.Unlock()
	select {
	case <-ch:
	case <-ctx.Done():
		return "", "", errors.New("YouTube is still being set up (Big Top is downloading yt-dlp); try again in a minute")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.state != "ready" {
		return "", "", errors.New(t.err)
	}
	return t.ytdlp, t.deno, nil
}

func (t *Tools) setup(done chan struct{}) {
	defer close(done)
	os.MkdirAll(t.Dir, 0o755)
	y := filepath.Join(t.Dir, exe("yt-dlp"))
	var err error
	if !isFile(y) {
		err = fetch("https://github.com/yt-dlp/yt-dlp/releases/latest/download/"+ytdlpAsset(), y, false)
		if err != nil {
			if p, e := exec.LookPath("yt-dlp"); e == nil { // one installed on this computer will do
				y, err = p, nil
			}
		}
	} else {
		go t.update(y)
	}
	d := filepath.Join(t.Dir, exe("deno"))
	if err == nil && !isFile(d) {
		if p, e := exec.LookPath("deno"); e == nil {
			d = p
		} else if a := denoAsset(); a == "" {
			d = ""
		} else if e := fetch("https://github.com/denoland/deno/releases/latest/download/"+a, d, true); e != nil {
			log.Printf("youtube: deno: %v (yt-dlp without it)", e)
			d = ""
		}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if err != nil {
		t.state, t.err = "error", "couldn't download yt-dlp: "+err.Error()
		log.Printf("youtube: %s", t.err)
		return
	}
	t.state, t.ytdlp, t.deno, t.updated = "ready", y, d, time.Now()
	log.Printf("youtube: ready (yt-dlp %s, deno %q)", y, d)
}

// update: yt-dlp brings itself up to date (only Big Top's own copy)
func (t *Tools) update(y string) {
	if filepath.Dir(y) != t.Dir {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, y, "-U")
	hide(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		log.Printf("youtube: yt-dlp update: %v %s", err, bytes.TrimSpace(out))
	}
}

func isFile(p string) bool { st, err := os.Stat(p); return err == nil && !st.IsDir() }

// fetch downloads u to dst (from a zip: the one program in it), executable.
func fetch(u, dst string, unzip bool) error {
	cl := &http.Client{Timeout: 15 * time.Minute}
	r, err := cl.Get(u)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return fmt.Errorf("%s: HTTP %d", u, r.StatusCode)
	}
	tmp := dst + ".part"
	defer os.Remove(tmp)
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r.Body)
	f.Close()
	if err != nil {
		return err
	}
	if unzip {
		zr, err := zip.OpenReader(tmp)
		if err != nil {
			return err
		}
		defer zr.Close()
		for _, zf := range zr.File {
			if strings.EqualFold(filepath.Base(zf.Name), filepath.Base(dst)) {
				rc, err := zf.Open()
				if err != nil {
					return err
				}
				out, err := os.OpenFile(dst+".x", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
				if err == nil {
					_, err = io.Copy(out, rc)
					out.Close()
				}
				rc.Close()
				if err != nil {
					os.Remove(dst + ".x")
					return err
				}
				return os.Rename(dst+".x", dst)
			}
		}
		return errors.New("not in the download")
	}
	return os.Rename(tmp, dst)
}
