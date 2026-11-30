package server

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Mirroring input: the 3DS steers this computer's mouse -- circle pad to move, A / B for the left
// and right buttons, the D-pad to scroll. Packets come over UDP (discovery port, 60 a second at
// most) with a token the 3DS got with the mirror item; only from devices at home, only while
// mirroring is on.

type tokenInfo struct {
	made   time.Time
	screen int // the screen it mirrors (the pointer's place is told relative to it)
}

var inputTokens = struct {
	sync.Mutex
	m map[string]tokenInfo
}{m: map[string]tokenInfo{}}

const tokenLife = 12 * time.Hour

func newInputToken(screen int) string {
	b := make([]byte, 12)
	rand.Read(b)
	t := hex.EncodeToString(b)
	inputTokens.Lock()
	now := time.Now()
	for k, ti := range inputTokens.m {
		if now.Sub(ti.made) > tokenLife {
			delete(inputTokens.m, k)
		}
	}
	inputTokens.m[t] = tokenInfo{now, screen}
	inputTokens.Unlock()
	return t
}

func tokenScreen(t string) (int, bool) {
	inputTokens.Lock()
	defer inputTokens.Unlock()
	ti, ok := inputTokens.m[t]
	return ti.screen, ok && time.Since(ti.made) < tokenLife
}

var inputState struct {
	sync.Mutex
	buttons int
}

// MirrorInput handles one "BTIN <token> <dx> <dy> <buttons> <wheel>" packet and answers with the
// pointer's place on the mirrored screen, "BTPOS <x> <y>" in 1/10000ths (-1 -1: off that screen) --
// the 3DS draws the pointer itself: Windows hides its own when no mouse is plugged in, and a 4K
// screen's pointer is three pixels wide on a 3DS anyway. The 3DS sends an empty packet every
// tenth of a second, so its pointer follows the computer's even when it isn't steering.
func (s *Server) MirrorInput(msg string, from *net.UDPAddr) string {
	if !mouseSupported || !s.Cfg.Snapshot().MirrorOn || from == nil {
		return ""
	}
	ip := from.IP
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	home := ip.IsLoopback()
	for _, n := range privateNets {
		if n.Contains(ip) {
			home = true
		}
	}
	if !home {
		return ""
	}
	f := strings.Fields(strings.TrimPrefix(msg, "BTIN "))
	if len(f) < 5 {
		return ""
	}
	screen, ok := tokenScreen(f[0])
	if !ok {
		return ""
	}
	dx, _ := strconv.Atoi(f[1])
	dy, _ := strconv.Atoi(f[2])
	btn, _ := strconv.Atoi(f[3])
	wheel, _ := strconv.Atoi(f[4])
	clamp := func(v, lim int) int { return max(-lim, min(lim, v)) }
	dx, dy, wheel = clamp(dx, 400), clamp(dy, 400), clamp(wheel, 10)
	inputState.Lock()
	prev := inputState.buttons
	inputState.buttons = btn & 3
	inputState.Unlock()
	if dx != 0 || dy != 0 || prev != btn&3 || wheel != 0 {
		mouseSend(dx, dy, prev, btn&3, wheel)
	}
	x, y := -1, -1
	if sc, found := screenOf(screen); found && sc.W > 0 && sc.H > 0 {
		if px, py, ok := pointerAt(); ok && px >= sc.X && py >= sc.Y && px < sc.X+sc.W && py < sc.Y+sc.H {
			x, y = (px-sc.X)*10000/sc.W, (py-sc.Y)*10000/sc.H
		}
	}
	w, h := 0, 0
	if sc, found := screenOf(screen); found {
		w, h = sc.W, sc.H
	}
	return fmt.Sprintf("BTPOS %d %d %d %d", x, y, w, h)
}
