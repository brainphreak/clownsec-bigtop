//go:build darwin

package server

import (
	"bytes"
	_ "embed"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

// A Mac's own sound for mirroring: bigtop-sound (tools/macsound, built into Big Top) records it with
// ScreenCaptureKit -- the same Screen & System Audio Recording permission as the picture, no extra
// driver -- as s16le stereo at 48 kHz.

const loopbackSupported = true

//go:embed macsound/bigtop-sound
var macSound []byte

func loopbackRate() int { return 48000 }

var sndOnce sync.Once

// soundHelper: bigtop-sound written to the data folder (once, or when Big Top's copy changed).
func (s *Server) soundHelper() string {
	p := filepath.Join(s.DataDir, "bigtop-sound")
	sndOnce.Do(func() {
		if b, err := os.ReadFile(p); err == nil && bytes.Equal(b, macSound) {
			return
		}
		tmp := p + ".tmp"
		if err := os.WriteFile(tmp, macSound, 0o755); err == nil {
			os.Rename(tmp, p)
		}
	})
	return p
}

// GET /api/mirror/sound.pcm: the computer's sound as s16le stereo at loopbackRate(), until the
// FFmpeg reading it goes away; silence where macOS gives none (nothing playing, or not allowed).
// This computer only.
func (s *Server) apiMirrorSound(w http.ResponseWriter, r *http.Request) {
	if !isLocal(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	const rate = 48000
	data := make(chan []byte, 64)
	cmd := exec.CommandContext(r.Context(), s.soundHelper())
	cmd.WaitDelay = 2 * time.Second
	var errb bytes.Buffer
	cmd.Stderr = &errb
	if out, err := cmd.StdoutPipe(); err == nil && cmd.Start() == nil {
		go func() {
			defer close(data)
			buf := make([]byte, 16*1024)
			for {
				n, err := out.Read(buf)
				if n > 0 {
					data <- append([]byte(nil), buf[:n]...)
				}
				if err != nil {
					if err != io.EOF || errb.Len() > 0 {
						log.Printf("mirroring sound: %s (silence instead)", bytes.TrimSpace(errb.Bytes()))
					}
					return
				}
			}
		}()
		defer cmd.Wait()
	} else {
		log.Printf("mirroring sound: can't start bigtop-sound (silence instead)")
		close(data)
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)

	start := time.Now()
	var sent int64 // frames written so far
	var odd []byte // a part frame left over
	out := make([]byte, 0, 64*1024)
	for {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(10 * time.Millisecond):
		}
		out = out[:0]
	drain:
		for {
			select {
			case b, ok := <-data:
				if !ok {
					data = nil
					break drain
				}
				b = append(odd, b...)
				n := len(b) / 4 * 4
				out = append(out, b[:n]...)
				odd = append([]byte(nil), b[n:]...)
				sent += int64(n / 4)
			default:
				break drain
			}
		}
		// nothing coming (nothing playing, or no helper): keep up with the clock in silence (50 ms slack)
		due := int64(time.Since(start).Seconds()*rate) - rate/20
		if due > sent {
			out = append(out, make([]byte, (due-sent)*4)...)
			sent = due
		}
		if len(out) > 0 {
			if _, err := w.Write(out); err != nil {
				return
			}
			rc.Flush()
		}
	}
}
