//go:build linux

package media

import (
	"fmt"
	"os"
)

// screens: Linux on X11 -- the whole display (Wayland needs PipeWire's screen sharing, not here).
func screens() []Screen {
	if os.Getenv("DISPLAY") == "" {
		return nil
	}
	return []Screen{{N: 0, Primary: true}}
}

func (t *Tool) screenInput(s Screen, fps int, cursor string) []string {
	d := os.Getenv("DISPLAY")
	a := []string{"-thread_queue_size", "4", "-f", "x11grab", "-framerate", fmt.Sprint(fps), "-draw_mouse", cursor}
	if s.W > 0 && s.H > 0 {
		a = append(a, "-video_size", fmt.Sprintf("%dx%d", s.W, s.H))
	}
	return append(a, "-i", fmt.Sprintf("%s+%d,%d", d, s.X, s.Y))
}

// soundInput: what the computer plays, from PulseAudio / PipeWire's monitor of the default output.
func soundInput() []string {
	return []string{"-thread_queue_size", "1024", "-f", "pulse", "-i", "@DEFAULT_MONITOR@"}
}
