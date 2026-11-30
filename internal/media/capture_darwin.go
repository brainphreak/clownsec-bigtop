//go:build darwin

package media

import "fmt"

// screens: macOS -- FFmpeg's avfoundation names them "Capture screen 0", 1, ...; their sizes come
// from the capture itself, so one entry per screen FFmpeg lists isn't needed: the main one.
func screens() []Screen { return []Screen{{N: 0, Primary: true}} }

func (t *Tool) screenInput(s Screen, fps int) []string {
	return []string{"-thread_queue_size", "64", "-f", "avfoundation", "-framerate", fmt.Sprint(fps),
		"-capture_cursor", "1", "-pixel_format", "uyvy422", "-i", fmt.Sprintf("Capture screen %d:none", s.N)}
}

// soundInput: macOS can't record what it plays without an extra driver (BlackHole): no sound.
func soundInput() []string { return nil }
