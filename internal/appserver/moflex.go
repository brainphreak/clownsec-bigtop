package appserver

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/brainphreak/clownsec-bigtop/internal/library"
	"github.com/brainphreak/clownsec-bigtop/internal/moflex"
	"github.com/brainphreak/clownsec-bigtop/internal/stream"
)

// Moflex files in the apps, the browser and VR. FFmpeg can't seek in one, so it reads the file
// from a local address that serves it from a keyframe start (as Big Top's own browser player
// does); a 3D moflex interleaves the eyes frame by frame and comes out full side by side.

// app3D: how a video's frame holds its 3D for the apps -- a 3D moflex is sent full side by side
func app3D(path, is3d string) string {
	if library.IsMoflex(path) && is3d == "3d" {
		return "fsbs"
	}
	return is3d
}

type mfxPart struct {
	path     string
	off, end int64
	made     time.Time
}

var mfx struct {
	once  sync.Once
	addr  string
	mu    sync.Mutex
	parts map[string]mfxPart
}

// mfxServe: the local address (started once); "" if it couldn't start
func mfxServe() string {
	mfx.once.Do(func() {
		mfx.parts = map[string]mfxPart{}
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			log.Printf("moflex: %v", err)
			return
		}
		mfx.addr = ln.Addr().String()
		go http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mfx.mu.Lock()
			p, ok := mfx.parts[strings.TrimPrefix(r.URL.Path, "/")]
			mfx.mu.Unlock()
			if !ok {
				http.NotFound(w, r)
				return
			}
			f, err := os.Open(p.path)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			defer f.Close()
			w.Header().Set("Content-Type", "application/octet-stream")
			http.ServeContent(w, r, "", time.Time{}, io.NewSectionReader(f, p.off, p.end-p.off))
		}))
	})
	return mfx.addr
}

// moflexSource: a moflex as a stream's source from about startMs (the keyframe start at or before
// it: the returned time), and the media the stream plans with.
func moflexSource(path string, m *library.Media, startMs int64) (*stream.Moflex, *library.Media, int64, error) {
	addr := mfxServe()
	if addr == "" {
		return nil, nil, 0, fmt.Errorf("can't serve the moflex to FFmpeg")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, 0, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, nil, 0, err
	}
	end := moflex.BlocksEnd(f, st.Size()) // not into a super moflex's trailer
	sec := io.NewSectionReader(f, 0, end)
	info := moflex.Probe(sec, end)
	start, err := moflex.KeyStart(sec, end, startMs*1000)
	if err != nil {
		start = moflex.Start{}
	}
	num, den := info.TbDen, info.TbNum
	if num <= 0 || den <= 0 {
		num, den = 24000, 1001
	}
	if info.TbEye { // Nintendo's 3D files declare the eye rate: a pair lasts two periods
		den *= 2
	}
	b := make([]byte, 8)
	rand.Read(b)
	tok := hex.EncodeToString(b)
	mfx.mu.Lock()
	for k, p := range mfx.parts {
		if time.Since(p.made) > 24*time.Hour {
			delete(mfx.parts, k)
		}
	}
	mfx.parts[tok] = mfxPart{path, start.Off, end, time.Now()}
	mfx.mu.Unlock()

	mm := *m
	if info.Stereo {
		mm.W = m.W * 2
	}
	mm.FpsNum, mm.FpsDen, mm.Interl = num, den, false
	if info.DurUs > 0 {
		mm.DurMs = info.DurUs / 1000
	}
	return &stream.Moflex{In: "http://" + addr + "/" + tok, Rate: fmt.Sprintf("%d/%d", num, den), Stereo: info.Stereo},
		&mm, start.Us / 1000, nil
}
