package stream

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Direct live streams (Options.Direct): the least delay for a live screen -- the 3DS's game mode for
// the browser, VR and Android. Instead of HLS (1 s segments, and players that keep 1.5 s or more in
// hand: 2-3 s behind) FFmpeg writes fragmented MP4 to its output, a fragment every few pictures,
// and every player gets them over one connection as they come: the start (ftyp + moov) and then
// the fragments from the newest keyframe on. Browsers play it through Media Source Extensions,
// ExoPlayer as a progressive MP4.

// directArgs: FFmpeg's output for a direct stream (to its stdout)
func directArgs() []string {
	return []string{"-f", "mp4", "-movflags", "empty_moov+default_base_moof+frag_keyframe+omit_tfhd_offset",
		"-frag_duration", "34000", "-flush_packets", "1", "pipe:1"}
}

// outArgs: where the stream's encoder writes -- HLS in the stream's folder, or a direct stream
func (s *Session) outArgs() []string {
	if s.bc != nil {
		return directArgs()
	}
	return hlsArgs(s.Dir, s.Live)
}

// outTo: a direct stream's encoder writes to it
func (s *Session) outTo(cmd *exec.Cmd) {
	if s.bc != nil {
		cmd.Stdout = s.bc
	}
}

// ServeDirect: GET a direct stream (false: it isn't one)
func (s *Session) ServeDirect(w http.ResponseWriter, r *http.Request) bool {
	if s.bc == nil {
		return false
	}
	s.Touch()
	s.bc.serve(w, r, s.Touch)
	return true
}

// direct: the fragments of a direct stream, handed to every player watching.
type direct struct {
	mu      sync.Mutex
	buf     []byte   // part of a box still coming
	init    []byte   // ftyp + moov
	gop     [][]byte // the fragments since the newest keyframe (a new player starts there)
	subs    map[chan []byte]bool
	videoT  uint32 // the picture's track
	codecs  string // for MediaSource.isTypeSupported / addSourceBuffer
	gopMoof []byte // a moof waiting for its mdat
	ready   chan struct{}
	once    sync.Once
	ended   bool
}

func newDirect() *direct {
	return &direct{subs: map[chan []byte]bool{}, ready: make(chan struct{})}
}

// Write takes FFmpeg's output: whole top-level boxes are passed on, moof + mdat as one fragment.
func (d *direct) Write(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.buf = append(d.buf, p...)
	for {
		if len(d.buf) < 8 {
			break
		}
		n := int(binary.BigEndian.Uint32(d.buf))
		if n == 1 && len(d.buf) >= 16 {
			n = int(binary.BigEndian.Uint64(d.buf[8:]))
		}
		if n < 8 || len(d.buf) < n {
			break
		}
		box := append([]byte(nil), d.buf[:n]...)
		d.buf = d.buf[n:]
		d.box(box)
	}
	if len(d.buf) == 0 {
		d.buf = nil
	}
	return len(p), nil
}

// box: one top-level box (under mu)
func (d *direct) box(b []byte) {
	switch string(b[4:8]) {
	case "ftyp":
		d.init = b
	case "moov":
		d.init = append(d.init, b...)
		d.videoT, d.codecs = moovInfo(b)
	case "moof":
		d.gopMoof = b
	case "mdat":
		if d.gopMoof == nil {
			return
		}
		frag := append(d.gopMoof, b...)
		d.gopMoof = nil
		if moofKey(frag, d.videoT) {
			d.gop = d.gop[:0]
			d.once.Do(func() { close(d.ready) })
		} else if len(d.gop) == 0 {
			return // nothing to start from yet
		}
		d.gop = append(d.gop, frag)
		for c := range d.subs {
			select {
			case c <- frag:
			default: // that player can't keep up: let it go (it starts again, at the newest picture)
				delete(d.subs, c)
				close(c)
			}
		}
	}
}

func (d *direct) watchers() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.subs)
}

func (d *direct) end() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ended = true
	for c := range d.subs {
		close(c)
	}
	d.subs = map[chan []byte]bool{}
}

// serve sends the stream to one player until it goes away or the stream ends; touch on the way.
func (d *direct) serve(w http.ResponseWriter, r *http.Request, touch func()) {
	select {
	case <-d.ready:
	case <-r.Context().Done():
		return
	case <-time.After(30 * time.Second):
		http.Error(w, "the stream didn't start", http.StatusGatewayTimeout)
		return
	}
	c := make(chan []byte, 120)
	d.mu.Lock()
	if d.ended {
		d.mu.Unlock()
		http.Error(w, "the stream has ended", http.StatusGone)
		return
	}
	first := append([][]byte{d.init}, d.gop...)
	d.subs[c] = true
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		if d.subs[c] {
			delete(d.subs, c)
			close(c)
		}
		d.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("X-Codecs", d.codecs)
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	for _, b := range first {
		if _, err := w.Write(b); err != nil {
			return
		}
	}
	rc.Flush()
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
			touch()
		case b, ok := <-c:
			if !ok {
				return
			}
			rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if _, err := w.Write(b); err != nil {
				return
			}
			rc.Flush()
		}
	}
}

// ---------------------------------------------------------------- MP4 boxes

// child: the first box of type t directly inside the box body b (nil: none)
func child(b []byte, t string) []byte {
	for len(b) >= 8 {
		n := int(binary.BigEndian.Uint32(b))
		if n < 8 || n > len(b) {
			return nil
		}
		if string(b[4:8]) == t {
			return b[8:n]
		}
		b = b[n:]
	}
	return nil
}

func children(b []byte, t string) [][]byte {
	var out [][]byte
	for len(b) >= 8 {
		n := int(binary.BigEndian.Uint32(b))
		if n < 8 || n > len(b) {
			break
		}
		if string(b[4:8]) == t {
			out = append(out, b[8:n])
		}
		b = b[n:]
	}
	return out
}

// moovInfo: the picture's track number and the codecs string ("avc1.640028,mp4a.40.2")
func moovInfo(moov []byte) (uint32, string) {
	var vt uint32
	var cs []string
	for _, trak := range children(moov[8:], "trak") {
		tkhd := child(trak, "tkhd")
		var id uint32
		if len(tkhd) >= 24 {
			if tkhd[0] == 1 {
				id = binary.BigEndian.Uint32(tkhd[20:])
			} else {
				id = binary.BigEndian.Uint32(tkhd[12:])
			}
		}
		stsd := child(child(child(child(trak, "mdia"), "minf"), "stbl"), "stsd")
		if len(stsd) < 16 {
			continue
		}
		entry := stsd[8:]
		switch string(entry[4:8]) {
		case "avc1", "avc3":
			vt = id
			c := "avc1.640028"
			if i := bytes.Index(entry, []byte("avcC")); i > 0 && i+8 <= len(entry) {
				c = fmt.Sprintf("avc1.%02x%02x%02x", entry[i+5], entry[i+6], entry[i+7])
			}
			cs = append(cs, c)
		case "mp4a":
			cs = append(cs, "mp4a.40.2")
		}
	}
	return vt, strings.Join(cs, ",")
}

// moofKey: whether the fragment's picture track starts with a keyframe
func moofKey(frag []byte, vt uint32) bool {
	n := int(binary.BigEndian.Uint32(frag))
	if n > len(frag) {
		return false
	}
	for _, traf := range children(frag[8:n], "traf") {
		tfhd := child(traf, "tfhd")
		if len(tfhd) < 8 || (vt != 0 && binary.BigEndian.Uint32(tfhd[4:]) != vt) {
			continue
		}
		tf := binary.BigEndian.Uint32(tfhd) & 0xffffff
		o := 8
		var def uint32
		hasDef := false
		for _, f := range []struct {
			bit  uint32
			size int
		}{{0x1, 8}, {0x2, 4}, {0x8, 4}, {0x10, 4}, {0x20, 4}} {
			if tf&f.bit != 0 {
				if f.bit == 0x20 && o+4 <= len(tfhd) {
					def, hasDef = binary.BigEndian.Uint32(tfhd[o:]), true
				}
				o += f.size
			}
		}
		trun := child(traf, "trun")
		if len(trun) < 8 {
			return false
		}
		rf := binary.BigEndian.Uint32(trun) & 0xffffff
		o = 8
		if rf&0x1 != 0 {
			o += 4
		}
		flags, ok := def, hasDef
		if rf&0x4 != 0 && o+4 <= len(trun) {
			flags, ok = binary.BigEndian.Uint32(trun[o:]), true
			o += 4
		} else if rf&0x400 != 0 {
			p := o
			if rf&0x100 != 0 {
				p += 4
			}
			if rf&0x200 != 0 {
				p += 4
			}
			if p+4 <= len(trun) {
				flags, ok = binary.BigEndian.Uint32(trun[p:]), true
			}
		}
		if !ok {
			return true // no flags at all: every sample is a sync sample
		}
		return flags&0x10000 == 0
	}
	return false
}
