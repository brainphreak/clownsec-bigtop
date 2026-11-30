package server

import (
	"crypto/rand"
	"encoding/hex"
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

var inputTokens = struct {
	sync.Mutex
	m map[string]time.Time // token -> made
}{m: map[string]time.Time{}}

const tokenLife = 12 * time.Hour

func newInputToken() string {
	b := make([]byte, 12)
	rand.Read(b)
	t := hex.EncodeToString(b)
	inputTokens.Lock()
	now := time.Now()
	for k, at := range inputTokens.m {
		if now.Sub(at) > tokenLife {
			delete(inputTokens.m, k)
		}
	}
	inputTokens.m[t] = now
	inputTokens.Unlock()
	return t
}

func tokenOK(t string) bool {
	inputTokens.Lock()
	defer inputTokens.Unlock()
	at, ok := inputTokens.m[t]
	return ok && time.Since(at) < tokenLife
}

var inputState struct {
	sync.Mutex
	buttons int
}

// MirrorInput handles one "BTIN <token> <dx> <dy> <buttons> <wheel>" packet.
func (s *Server) MirrorInput(msg string, from *net.UDPAddr) {
	if !mouseSupported || !s.Cfg.Snapshot().MirrorOn || from == nil {
		return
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
		return
	}
	f := strings.Fields(strings.TrimPrefix(msg, "BTIN "))
	if len(f) < 5 || !tokenOK(f[0]) {
		return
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
	mouseSend(dx, dy, prev, btn&3, wheel)
}
