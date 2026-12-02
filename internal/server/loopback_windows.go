//go:build windows

package server

// The computer's sound for mirroring, on Windows: FFmpeg can't record what Windows plays, so Big Top
// does, through WASAPI loopback (the default output device, as Windows mixes it), and serves it to
// its own FFmpeg as raw 16-bit stereo PCM. When nothing plays, Windows sends nothing at all; the
// gap is filled with silence, or the stream (which interleaves sound and picture) would stall.

import (
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const loopbackSupported = true

var (
	ole32              = syscall.NewLazyDLL("ole32.dll")
	pCoInitializeEx    = ole32.NewProc("CoInitializeEx")
	pCoUninitialize    = ole32.NewProc("CoUninitialize")
	pCoCreateInstance  = ole32.NewProc("CoCreateInstance")
	pCoTaskMemFree     = ole32.NewProc("CoTaskMemFree")
	clsidMMDeviceEnum  = guid{0xBCDE0395, 0xE52F, 0x467C, [8]byte{0x8E, 0x3D, 0xC4, 0x57, 0x92, 0x91, 0x69, 0x2E}}
	iidIMMDeviceEnum   = guid{0xA95664D2, 0x9614, 0x4F35, [8]byte{0xA7, 0x46, 0xDE, 0x8D, 0xB6, 0x36, 0x17, 0xE6}}
	iidIAudioClient    = guid{0x1CB9AD4C, 0xDBFA, 0x4C32, [8]byte{0xB1, 0x78, 0xC2, 0xF5, 0x68, 0xA7, 0x03, 0xB2}}
	iidIAudioCapture   = guid{0xC8ADBD64, 0xE71E, 0x48A0, [8]byte{0xA4, 0xDE, 0x18, 0x5C, 0x39, 0x5C, 0xD3, 0x17}}
	subtypeIEEEFloat   = guid{0x00000003, 0x0000, 0x0010, [8]byte{0x80, 0x00, 0x00, 0xAA, 0x00, 0x38, 0x9B, 0x71}}
	errLoopbackNoAudio = errors.New("no sound device")
)

type guid struct {
	D1 uint32
	D2 uint16
	D3 uint16
	D4 [8]byte
}

type waveFormatEx struct {
	Tag            uint16
	Channels       uint16
	SamplesPerSec  uint32
	AvgBytesPerSec uint32
	BlockAlign     uint16
	BitsPerSample  uint16
	CbSize         uint16
	// WAVE_FORMAT_EXTENSIBLE (Tag 0xFFFE) goes on
	ValidBits   uint16
	ChannelMask uint32
	SubFormat   guid
}

// com calls method n of a COM object's vtable.
func com(obj uintptr, n int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(unsafe.Pointer(obj))
	fn := *(*uintptr)(unsafe.Pointer(vtbl + uintptr(n)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return r
}

func release(obj uintptr) {
	if obj != 0 {
		com(obj, 2)
	}
}

func failed(hr uintptr) bool { return int32(hr) < 0 }

// loopback is one capture of the default output device.
type loopback struct {
	enum, dev, client, capt uintptr
	rate, ch, bits          int
	float                   bool
}

// openLoopback: call on a locked OS thread with COM initialised.
func openLoopback() (*loopback, error) {
	l := &loopback{}
	if hr, _, _ := pCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidMMDeviceEnum)), 0, 0x17, /* CLSCTX_ALL */
		uintptr(unsafe.Pointer(&iidIMMDeviceEnum)), uintptr(unsafe.Pointer(&l.enum))); failed(hr) {
		return nil, fmt.Errorf("MMDeviceEnumerator: 0x%x", uint32(hr))
	}
	if hr := com(l.enum, 4, 0 /* eRender */, 0 /* eConsole */, uintptr(unsafe.Pointer(&l.dev))); failed(hr) {
		l.close()
		return nil, errLoopbackNoAudio
	}
	if hr := com(l.dev, 3, uintptr(unsafe.Pointer(&iidIAudioClient)), 0x17, 0, uintptr(unsafe.Pointer(&l.client))); failed(hr) {
		l.close()
		return nil, fmt.Errorf("IAudioClient: 0x%x", uint32(hr))
	}
	var wf *waveFormatEx
	if hr := com(l.client, 8, uintptr(unsafe.Pointer(&wf))); failed(hr) || wf == nil {
		l.close()
		return nil, fmt.Errorf("GetMixFormat: 0x%x", uint32(hr))
	}
	l.rate, l.ch, l.bits = int(wf.SamplesPerSec), int(wf.Channels), int(wf.BitsPerSample)
	l.float = wf.Tag == 3 || (wf.Tag == 0xFFFE && wf.SubFormat == subtypeIEEEFloat)
	// shared, loopback, a 200 ms buffer
	hr := com(l.client, 3, 0, 0x00020000 /* AUDCLNT_STREAMFLAGS_LOOPBACK */, 2000000, 0, uintptr(unsafe.Pointer(wf)), 0)
	pCoTaskMemFree.Call(uintptr(unsafe.Pointer(wf)))
	if failed(hr) {
		l.close()
		return nil, fmt.Errorf("IAudioClient.Initialize: 0x%x", uint32(hr))
	}
	if hr := com(l.client, 14, uintptr(unsafe.Pointer(&iidIAudioCapture)), uintptr(unsafe.Pointer(&l.capt))); failed(hr) {
		l.close()
		return nil, fmt.Errorf("IAudioCaptureClient: 0x%x", uint32(hr))
	}
	if l.ch < 1 || (l.float && l.bits != 32) || (!l.float && l.bits != 16) {
		l.close()
		return nil, fmt.Errorf("unexpected mix format: %d ch, %d bits, float %v", l.ch, l.bits, l.float)
	}
	return l, nil
}

func (l *loopback) close() {
	if l.client != 0 {
		com(l.client, 11) // Stop
	}
	release(l.capt)
	release(l.client)
	release(l.dev)
	release(l.enum)
	*l = loopback{}
}

// loopbackRate: the rate Windows mixes at (what the PCM is served at), 48000 if it can't tell.
// Kept once read (it was asked for on every stream start, which could take up to 3 s).
var lbRate struct {
	sync.Mutex
	rate int
}

func loopbackRate() int {
	lbRate.Lock()
	defer lbRate.Unlock()
	if lbRate.rate > 0 {
		return lbRate.rate
	}
	rate, ok := 48000, false
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		pCoInitializeEx.Call(0, 0 /* COINIT_MULTITHREADED */)
		defer pCoUninitialize.Call()
		if l, err := openLoopback(); err == nil {
			rate, ok = l.rate, true
			l.close()
		}
	}()
	select {
	case <-done:
		if ok {
			lbRate.rate = rate
		}
		return rate
	case <-time.After(3 * time.Second):
		return 48000 // (the reader may still be running: don't touch its result)
	}
}

// GET /api/mirror/sound.pcm: the computer's sound as s16le stereo at loopbackRate(), until the
// FFmpeg reading it goes away. This computer only.
func (s *Server) apiMirrorSound(w http.ResponseWriter, r *http.Request) {
	if !isLocal(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pCoInitializeEx.Call(0, 0)
	defer pCoUninitialize.Call()
	l, err := openLoopback()
	if err != nil {
		log.Printf("mirroring sound: %v (silence instead)", err)
		l = nil
	}
	if l != nil {
		defer l.close()
		if hr := com(l.client, 10); failed(hr) { // Start
			log.Printf("mirroring sound: Start 0x%x (silence instead)", uint32(hr))
			l.close()
			l = nil
		}
	}
	rate := 48000
	if l != nil {
		rate = l.rate
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)

	start := time.Now()
	var sent int64 // frames written so far
	out := make([]byte, 0, 64*1024)
	silence := func(frames int64) {
		for ; frames > 0; frames-- {
			out = append(out, 0, 0, 0, 0)
		}
	}
	for {
		select {
		case <-r.Context().Done():
			return
		default:
		}
		time.Sleep(10 * time.Millisecond)
		out = out[:0]
		if l != nil {
			for {
				var n uint32
				if hr := com(l.capt, 5, uintptr(unsafe.Pointer(&n))); failed(hr) || n == 0 { // GetNextPacketSize
					break
				}
				var data uintptr
				var frames, flags uint32
				if hr := com(l.capt, 3, uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&frames)),
					uintptr(unsafe.Pointer(&flags)), 0, 0); failed(hr) { // GetBuffer
					break
				}
				if flags&2 != 0 || data == 0 { // AUDCLNT_BUFFERFLAGS_SILENT
					silence(int64(frames))
				} else {
					l.convert(data, int(frames), &out)
				}
				sent += int64(frames)
				com(l.capt, 4, uintptr(frames)) // ReleaseBuffer
			}
		}
		// nothing playing: Windows sends nothing, so keep up with the clock in silence (50 ms of slack)
		due := int64(time.Since(start).Seconds()*float64(rate)) - int64(rate/20)
		if due > sent {
			silence(due - sent)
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

// convert appends frames of the mix format as s16le stereo (the first two channels; mono doubled).
func (l *loopback) convert(data uintptr, frames int, out *[]byte) {
	put := func(v int16) { *out = append(*out, byte(v), byte(uint16(v)>>8)) }
	if l.float {
		smp := unsafe.Slice((*float32)(unsafe.Pointer(data)), frames*l.ch)
		f2i := func(f float32) int16 {
			v := math.Round(float64(f) * 32767)
			return int16(max(-32768, min(32767, v)))
		}
		for i := 0; i < frames; i++ {
			a := smp[i*l.ch]
			b := a
			if l.ch > 1 {
				b = smp[i*l.ch+1]
			}
			put(f2i(a))
			put(f2i(b))
		}
		return
	}
	smp := unsafe.Slice((*int16)(unsafe.Pointer(data)), frames*l.ch)
	for i := 0; i < frames; i++ {
		a := smp[i*l.ch]
		b := a
		if l.ch > 1 {
			b = smp[i*l.ch+1]
		}
		put(a)
		put(b)
	}
}
