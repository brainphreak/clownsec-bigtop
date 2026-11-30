//go:build windows

package server

import (
	"syscall"
	"unsafe"
)

const mouseSupported = true

var (
	pSendInput            = syscall.NewLazyDLL("user32.dll").NewProc("SendInput")
	pGetPhysicalCursorPos = syscall.NewLazyDLL("user32.dll").NewProc("GetPhysicalCursorPos")
)

// pointerAt: the pointer in real pixels (the screens are listed in real pixels too).
func pointerAt() (int, int, bool) {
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
