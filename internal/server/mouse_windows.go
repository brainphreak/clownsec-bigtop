//go:build windows

package server

import (
	"runtime"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

const mouseSupported = true

var (
	pSendInput            = syscall.NewLazyDLL("user32.dll").NewProc("SendInput")
	pGetPhysicalCursorPos = syscall.NewLazyDLL("user32.dll").NewProc("GetPhysicalCursorPos")
	pSetThreadDpiAware    = syscall.NewLazyDLL("user32.dll").NewProc("SetThreadDpiAwarenessContext")
)

// pointerAt: the pointer in real pixels (the screens are listed in real pixels too). Since
// Windows 8.1 even GetPhysicalCursorPos answers in the calling thread's DPI terms: Big Top isn't
// DPI aware, so at 150% scaling a 4K screen's pointer came back in 2560x1440 units and the 3DS
// drew it stopping two thirds of the way across. Per-monitor aware for the call, on one OS thread.
func pointerAt() (int, int, bool) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if pSetThreadDpiAware.Find() == nil {
		old, _, _ := pSetThreadDpiAware.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
		defer pSetThreadDpiAware.Call(old)
	}
	var pt struct{ X, Y int32 }
	if r, _, _ := pGetPhysicalCursorPos.Call(uintptr(unsafe.Pointer(&pt))); r == 0 {
		return 0, 0, false
	}
	return int(pt.X), int(pt.Y), true
}

// INPUT with a MOUSEINPUT, as Windows lays it out on 64-bit
type mouseInput struct {
	Type      uint32
	_         uint32
	Dx, Dy    int32
	MouseData uint32
	Flags     uint32
	Time      uint32
	_         uint32
	Extra     uintptr
}

const (
	mMove      = 0x0001
	mLeftDown  = 0x0002
	mLeftUp    = 0x0004
	mRightDown = 0x0008
	mRightUp   = 0x0010
	mWheel     = 0x0800
)

// mouseSend moves the pointer by dx, dy, presses or lets go of the buttons that changed (bit 0
// left, bit 1 right) and turns the wheel (notches, up positive). Windows won't let it click on a
// program running as administrator unless Big Top does too.
func mouseSend(dx, dy, prev, now, wheel int) {
	var in []mouseInput
	if dx != 0 || dy != 0 {
		in = append(in, mouseInput{Dx: int32(dx), Dy: int32(dy), Flags: mMove})
	}
	edge := func(bit int, down, up uint32) {
		if (prev^now)&bit != 0 {
			f := up
			if now&bit != 0 {
				f = down
			}
			in = append(in, mouseInput{Flags: f})
		}
	}
	edge(1, mLeftDown, mLeftUp)
	edge(2, mRightDown, mRightUp)
	if wheel != 0 {
		in = append(in, mouseInput{Flags: mWheel, MouseData: uint32(int32(wheel * 120))})
	}
	if len(in) > 0 {
		pSendInput.Call(uintptr(len(in)), uintptr(unsafe.Pointer(&in[0])), unsafe.Sizeof(in[0]))
	}
}

// INPUT with a KEYBDINPUT, the same 40 bytes as the mouse one on 64-bit
type keyInput struct {
	Type     uint32
	_        uint32
	Vk, Scan uint16
	Flags    uint32
	Time     uint32
	_        uint32
	Extra    uintptr
	_        [8]byte
}

const (
	kKeyUp   = 0x0002
	kUnicode = 0x0004
)

// typeText types t into whatever has the keyboard focus, as characters rather than keys, so any
// language and symbol comes out as it is, whatever the keyboard layout. Line breaks become Enter.
func typeText(t string) {
	var in []keyInput
	for _, r := range t {
		if r == '\n' || r == '\r' {
			in = append(in, keyInput{Type: 1, Vk: 0x0D}, keyInput{Type: 1, Vk: 0x0D, Flags: kKeyUp})
			continue
		}
		if r < 0x20 {
			continue
		}
		for _, u := range utf16.Encode([]rune{r}) {
			in = append(in, keyInput{Type: 1, Scan: u, Flags: kUnicode}, keyInput{Type: 1, Scan: u, Flags: kUnicode | kKeyUp})
		}
	}
	for len(in) > 0 { // in pieces: a long burst can outrun some programs
		n := min(len(in), 64)
		pSendInput.Call(uintptr(n), uintptr(unsafe.Pointer(&in[0])), unsafe.Sizeof(in[0]))
		in = in[n:]
	}
}

// typeKey presses and lets go of one named key.
func typeKey(name string) {
	vk := map[string]uint16{"enter": 0x0D, "backspace": 0x08, "tab": 0x09, "esc": 0x1B}[name]
	if vk == 0 {
		return
	}
	in := []keyInput{{Type: 1, Vk: vk}, {Type: 1, Vk: vk, Flags: kKeyUp}}
	pSendInput.Call(2, uintptr(unsafe.Pointer(&in[0])), unsafe.Sizeof(in[0]))
}

// Windows reads both INPUT shapes as 40 bytes (64-bit): don't build if they aren't
var _ = [1]struct{}{}[unsafe.Sizeof(keyInput{})-40]
var _ = [1]struct{}{}[unsafe.Sizeof(mouseInput{})-40]

// controlOK: nothing to allow on Windows.
func controlOK() bool { return true }
