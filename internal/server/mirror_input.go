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

// Mirroring input: the 3DS steers this computer's mouse -- circle pad to move, Y / X for the left
// and right buttons, L / R to scroll -- and types into it (its keyboard, and a few one-tap keys). Packets come over UDP (discovery port, 60 a second at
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
	if strings.HasPrefix(msg, "BTTIME ") { // the 3DS syncing its clock to this one: "BTTIME <seq> <unix ms>"
		return "BTTIME " + strings.TrimSpace(strings.TrimPrefix(msg, "BTTIME ")) + " " + strconv.FormatInt(time.Now().UnixMilli(), 10)
	}
	if strings.HasPrefix(msg, "BTKEY ") {
		return mirrorKey(strings.TrimPrefix(msg, "BTKEY "))
	}
	if strings.HasPrefix(msg, "BTPAD ") {
		return padPacket(strings.TrimPrefix(msg, "BTPAD "))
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

// last keyboard packet typed, per token: the 3DS sends again until it hears back, so a repeat
// (its answer got lost) is answered without typing twice
var keySeen = struct {
	sync.Mutex
	m map[string]int
}{m: map[string]int{}}

// keyNames: the one-tap keys on the 3DS's mirroring screen
var keyNames = map[string]bool{"enter": true, "backspace": true, "tab": true, "esc": true}

// mirrorKey handles "<token> <seq> T <text>" (type the text into whatever has focus) or
// "<token> <seq> K <key>", and answers "BTKEYOK <seq>".
func mirrorKey(rest string) string {
	p := strings.SplitN(rest, " ", 4)
	if len(p) < 3 {
		return ""
	}
	if _, ok := tokenScreen(p[0]); !ok {
		return ""
	}
	seq, err := strconv.Atoi(p[1])
	if err != nil {
		return ""
	}
	arg := ""
	if len(p) == 4 {
		arg = p[3]
	}
	keySeen.Lock()
	last, seen := keySeen.m[p[0]]
	if seen && last == seq {
		keySeen.Unlock()
		return fmt.Sprintf("BTKEYOK %d", seq)
	}
	if len(keySeen.m) > 256 {
		keySeen.m = map[string]int{}
	}
	keySeen.m[p[0]] = seq
	keySeen.Unlock()
	switch p[2] {
	case "T":
		if len(arg) > 1024 {
			arg = arg[:1024]
		}
		typeText(arg)
	case "K":
		if !keyNames[arg] {
			return ""
		}
		typeKey(arg)
	default:
		return ""
	}
	return fmt.Sprintf("BTKEYOK %d", seq)
}
