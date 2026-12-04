//go:build darwin

package media

import (
	"sync"

	"github.com/ebitengine/purego"
)

// The Mac's main display through CoreGraphics: its size in pixels (what the capture gets) and in
// points (what the pointer's place is measured in; a Retina screen has two pixels a point).

type CGPoint struct{ X, Y float64 }
type cgSize struct{ W, H float64 }
type cgRect struct {
	Origin CGPoint
	Size   cgSize
}

var (
	dispOnce        sync.Once
	cgMainDisplay   func() uint32
	cgDisplayBounds func(uint32) cgRect
	cgCopyMode      func(uint32) uintptr
	cgModePixelsW   func(uintptr) uintptr
	cgModePixelsH   func(uintptr) uintptr
	cfRelease       func(uintptr)
)

func dispLoad() bool {
	dispOnce.Do(func() {
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		purego.RegisterLibFunc(&cgDisplayBounds, cg, "CGDisplayBounds")
		purego.RegisterLibFunc(&cgCopyMode, cg, "CGDisplayCopyDisplayMode")
		purego.RegisterLibFunc(&cgModePixelsW, cg, "CGDisplayModeGetPixelWidth")
		purego.RegisterLibFunc(&cgModePixelsH, cg, "CGDisplayModeGetPixelHeight")
		purego.RegisterLibFunc(&cfRelease, cf, "CFRelease")
		purego.RegisterLibFunc(&cgMainDisplay, cg, "CGMainDisplayID")
	})
	return cgMainDisplay != nil
}

// MainDisplay: the main display's size in pixels and in points (ok false: CoreGraphics unavailable).
func MainDisplay() (pxW, pxH int, ptW, ptH float64, ok bool) {
	if !dispLoad() {
		return 0, 0, 0, 0, false
	}
	id := cgMainDisplay()
	b := cgDisplayBounds(id)
	ptW, ptH = b.Size.W, b.Size.H
	pxW, pxH = int(ptW), int(ptH)
	if m := cgCopyMode(id); m != 0 {
		pxW, pxH = int(cgModePixelsW(m)), int(cgModePixelsH(m))
		cfRelease(m)
	}
	return pxW, pxH, ptW, ptH, ptW > 0 && ptH > 0
}
