//go:build darwin

package server

import (
	"log"
	"sync"
	"unicode/utf16"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/brainphreak/clownsec-bigtop/internal/media"
)

// The 3DS's mouse and keyboard on a Mac, through CoreGraphics events. macOS only lets a program
// post them once the user allows it (System Settings > Privacy & Security > Accessibility) -- for
// the app that started Big Top (Terminal, when it's opened from its .command file); until then
// they're dropped without a word, so Big Top asks once and logs why.

const mouseSupported = true

const (
	evLeftDown     = 1
	evLeftUp       = 2
	evRightDown    = 3
	evRightUp      = 4
	evMoved        = 5
	evLeftDragged  = 6
	evRightDragged = 7
	evKeyDown      = 10
	evKeyUp        = 11
	hidTap         = 0 // kCGHIDEventTap
	scrollLines    = 1 // kCGScrollEventUnitLine
)

var (
	macOnce       sync.Once
	cgEventCreate func(uintptr) uintptr
	cgGetLocation func(uintptr) media.CGPoint
	cgMouseEvent  func(src uintptr, typ uint32, at media.CGPoint, button uint32) uintptr
	cgScrollEvent func(src uintptr, units uint32, count uint32, w1, w2, w3 int32) uintptr
	cgKeyEvent    func(src uintptr, key uint16, down bool) uintptr
	cgSetUnicode  func(ev uintptr, n uintptr, s *uint16)
	cgPost        func(tap uint32, ev uintptr)
	cfRel         func(uintptr)
	axTrusted     func() bool
	axTrustedOpts func(uintptr) bool
	cfDictCreate  func(alloc uintptr, keys, vals *uintptr, n int, kcb, vcb uintptr) uintptr
	axPromptKey   uintptr // kAXTrustedCheckOptionPrompt
	cfTrue        uintptr // kCFBooleanTrue
	cfKeyCB       uintptr // &kCFTypeDictionaryKeyCallBacks
	cfValCB       uintptr // &kCFTypeDictionaryValueCallBacks
	askedAX       bool
)

func macLoad() bool {
	macOnce.Do(func() {
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		cf, _ := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		as, _ := purego.Dlopen("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		purego.RegisterLibFunc(&cgEventCreate, cg, "CGEventCreate")
		purego.RegisterLibFunc(&cgGetLocation, cg, "CGEventGetLocation")
		purego.RegisterLibFunc(&cgMouseEvent, cg, "CGEventCreateMouseEvent")
		purego.RegisterLibFunc(&cgScrollEvent, cg, "CGEventCreateScrollWheelEvent2")
		purego.RegisterLibFunc(&cgKeyEvent, cg, "CGEventCreateKeyboardEvent")
		purego.RegisterLibFunc(&cgSetUnicode, cg, "CGEventKeyboardSetUnicodeString")
		purego.RegisterLibFunc(&cgPost, cg, "CGEventPost")
		if cf != 0 {
			purego.RegisterLibFunc(&cfRel, cf, "CFRelease")
			purego.RegisterLibFunc(&cfDictCreate, cf, "CFDictionaryCreate")
			if p, err := purego.Dlsym(cf, "kCFBooleanTrue"); err == nil {
				cfTrue = deref(p)
			}
			cfKeyCB, _ = purego.Dlsym(cf, "kCFTypeDictionaryKeyCallBacks")
			cfValCB, _ = purego.Dlsym(cf, "kCFTypeDictionaryValueCallBacks")
		}
		if as != 0 {
			purego.RegisterLibFunc(&axTrusted, as, "AXIsProcessTrusted")
			purego.RegisterLibFunc(&axTrustedOpts, as, "AXIsProcessTrustedWithOptions")
			if p, err := purego.Dlsym(as, "kAXTrustedCheckOptionPrompt"); err == nil {
				axPromptKey = deref(p)
			}
		}
	})
	return cgPost != nil && cfRel != nil
}

// controlAllowed: whether macOS lets Big Top move the pointer and type; the first time it doesn't,
// macOS is asked to show its own message (and list the app in Accessibility to switch on).
func controlAllowed() bool {
	if axTrusted == nil || axTrusted() {
		return true
	}
	if !askedAX {
		askedAX = true
		log.Printf("mirroring: macOS hasn't allowed Big Top to move the pointer: System Settings > Privacy & Security > Accessibility, switch on Terminal (or the app Big Top runs in)")
		if axTrustedOpts != nil && cfDictCreate != nil && axPromptKey != 0 && cfTrue != 0 {
			k, v := axPromptKey, cfTrue
			if d := cfDictCreate(0, &k, &v, 1, cfKeyCB, cfValCB); d != 0 {
				axTrustedOpts(d)
				cfRel(d)
			}
		}
	}
	return false
}

// controlOK: for Settings (true where nothing needs allowing).
func controlOK() bool { return !macLoad() || axTrusted == nil || axTrusted() }

// where: the pointer now, in points (the display's own units)
func where() media.CGPoint {
	ev := cgEventCreate(0)
	if ev == 0 {
		return media.CGPoint{}
	}
	p := cgGetLocation(ev)
	cfRel(ev)
	return p
}

// scale: pixels a point on the main display (2 on Retina)
func scale() (float64, float64, float64) {
	pw, _, ptW, ptH, ok := media.MainDisplay()
	if !ok || ptW <= 0 {
		return 1, 0, 0
	}
	return float64(pw) / ptW, ptW, ptH
}

// pointerAt: the pointer in the main display's pixels (as the screen is listed).
func pointerAt() (int, int, bool) {
	if !macLoad() {
		return 0, 0, false
	}
	k, _, _ := scale()
	p := where()
	return int(p.X * k), int(p.Y * k), true
}

var frac struct{ x, y float64 } // sub-point movement carried over (the 3DS moves in pixels)

// mouseSend moves the pointer by dx, dy pixels, presses or lets go of the buttons that changed
// (bit 0 left, bit 1 right) and turns the wheel (notches, up positive).
func mouseSend(dx, dy, prev, now, wheel int) {
	if !macLoad() || !controlAllowed() {
		return
	}
	k, w, h := scale()
	p := where()
	post := func(typ uint32, btn uint32) {
		if ev := cgMouseEvent(0, typ, p, btn); ev != 0 {
			cgPost(hidTap, ev)
			cfRel(ev)
		}
	}
	if dx != 0 || dy != 0 {
		frac.x += float64(dx) / k
		frac.y += float64(dy) / k
		mx, my := float64(int(frac.x)), float64(int(frac.y))
		frac.x -= mx
		frac.y -= my
		p.X, p.Y = p.X+mx, p.Y+my
		if w > 0 {
			p.X = max(0, min(w-1, p.X))
			p.Y = max(0, min(h-1, p.Y))
		}
		typ, btn := uint32(evMoved), uint32(0)
		if prev&1 != 0 {
			typ = evLeftDragged
		} else if prev&2 != 0 {
			typ, btn = evRightDragged, 1
		}
		post(typ, btn)
	}
	if (prev^now)&1 != 0 {
		if now&1 != 0 {
			post(evLeftDown, 0)
		} else {
			post(evLeftUp, 0)
		}
	}
	if (prev^now)&2 != 0 {
		if now&2 != 0 {
			post(evRightDown, 1)
		} else {
			post(evRightUp, 1)
		}
	}
	if wheel != 0 && cgScrollEvent != nil {
		if ev := cgScrollEvent(0, scrollLines, 1, int32(wheel*3), 0, 0); ev != 0 {
			cgPost(hidTap, ev)
			cfRel(ev)
		}
	}
}

// key presses and lets go of one key, with the given characters (nil: the key's own)
func key(code uint16, chars []uint16) {
	for _, down := range []bool{true, false} {
		ev := cgKeyEvent(0, code, down)
		if ev == 0 {
			continue
		}
		if len(chars) > 0 {
			cgSetUnicode(ev, uintptr(len(chars)), &chars[0])
		}
		cgPost(hidTap, ev)
		cfRel(ev)
	}
}

// typeText types t into whatever has the keyboard focus, as characters (any language or symbol,
// whatever the keyboard layout). Line breaks become Return.
func typeText(t string) {
	if !macLoad() || !controlAllowed() {
		return
	}
	for _, r := range t {
		if r == '\n' || r == '\r' {
			key(36, nil)
			continue
		}
		if r < 0x20 {
			continue
		}
		key(0, utf16.Encode([]rune{r}))
	}
}

// typeKey presses and lets go of one named key.
func typeKey(name string) {
	code, ok := map[string]uint16{"enter": 36, "backspace": 51, "tab": 48, "esc": 53}[name]
	if !ok || !macLoad() || !controlAllowed() {
		return
	}
	key(code, nil)
}

// deref: the value of a C global variable at address p (a CFStringRef, a CFBooleanRef)
func deref(p uintptr) uintptr { return **(**uintptr)(unsafe.Pointer(&p)) }
