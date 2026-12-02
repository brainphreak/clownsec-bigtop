package server

import (
	"log"
	"strconv"
	"strings"
	"sync"
	"time"
)

// PadState is one Xbox 360 controller report (XUSB): button bits, triggers 0-255, sticks.
type PadState struct {
	Buttons        uint16
	LT, RT         uint8
	LX, LY, RX, RY int16
}

// a 3DS's virtual pad: plugged in on its first BTPAD packet, let go of (neutral) when packets stop
// for half a second (Wi-Fi dropped: no key stuck down in a game), unplugged after a minute
// without any or on "BTPAD <token> off"
type vpad struct {
	serial uint32
	last   time.Time
	idle   bool
}

var pads = struct {
	sync.Mutex
	m       map[string]*vpad
	watched bool
}{m: map[string]*vpad{}}

// padPacket handles "<token> off" or "<token> <buttons> <lt> <rt> <lx> <ly> <rx> <ry>"; the answer
// is "BTPADOK" or "BTPADERR <why>" (the 3DS shows why).
func padPacket(rest string) string {
	f := strings.Fields(rest)
	if len(f) < 2 {
		return ""
	}
	if _, ok := tokenScreen(f[0]); !ok {
		return ""
	}
	tok := f[0]
	pads.Lock()
	defer pads.Unlock()
	p := pads.m[tok]
	if f[1] == "off" {
		if p != nil {
			padUnplug(p.serial)
			delete(pads.m, tok)
			log.Printf("controller: unplugged (the 3DS turned it off)")
		}
		return "BTPADOK"
	}
	if len(f) < 8 { // the token and 7 numbers
		return ""
	}
	n := make([]int, 7)
	for i := range n {
		n[i], _ = strconv.Atoi(f[1+i])
	}
	clamp := func(v, lo, hi int) int { return max(lo, min(hi, v)) }
	st := PadState{Buttons: uint16(clamp(n[0], 0, 0xFFFF)), LT: uint8(clamp(n[1], 0, 255)), RT: uint8(clamp(n[2], 0, 255)),
		LX: int16(clamp(n[3], -32768, 32767)), LY: int16(clamp(n[4], -32768, 32767)),
		RX: int16(clamp(n[5], -32768, 32767)), RY: int16(clamp(n[6], -32768, 32767))}
	if p == nil {
		s, err := padPlug()
		if err != nil {
			return "BTPADERR " + err.Error()
		}
		p = &vpad{serial: s}
		pads.m[tok] = p
		log.Printf("controller: a virtual Xbox 360 controller plugged in for the 3DS")
		if !pads.watched {
			pads.watched = true
			go padWatch()
		}
	}
	p.last, p.idle = time.Now(), false
	if err := padReport(p.serial, st); err != nil {
		return "BTPADERR " + err.Error()
	}
	return "BTPADOK"
}

func padWatch() {
	for range time.Tick(250 * time.Millisecond) {
		pads.Lock()
		for tok, p := range pads.m {
			gone := time.Since(p.last)
			if gone > time.Minute {
				padUnplug(p.serial)
				delete(pads.m, tok)
				log.Printf("controller: unplugged (no word from the 3DS for a minute)")
			} else if gone > 500*time.Millisecond && !p.idle {
				padReport(p.serial, PadState{})
				p.idle = true
			}
		}
		pads.Unlock()
	}
}
