package media

import (
	"os/exec"
	"strings"
	"sync"
)

// Shortest: FFmpeg's -shortest (end with the shorter of picture and sound), and where this FFmpeg
// has it (6.1 and later), its buffer cut from 10 seconds to half of one. A live picture coming
// through a pipe otherwise leaves its encoder in bursts several seconds apart -- longer than a
// player waits for its playlist to grow (Android's gives up after 7 s: "source error").
func Shortest(ff string) []string {
	shortMu.Lock()
	defer shortMu.Unlock()
	has, ok := shortHas[ff]
	if !ok {
		cmd := exec.Command(ff, "-hide_banner", "-h", "full")
		hideWindow(cmd)
		out, _ := cmd.Output()
		has = strings.Contains(string(out), "shortest_buf_duration")
		shortHas[ff] = has
	}
	if has {
		return []string{"-shortest", "-shortest_buf_duration", "0.5"}
	}
	return []string{"-shortest"}
}

var (
	shortMu  sync.Mutex
	shortHas = map[string]bool{}
)
