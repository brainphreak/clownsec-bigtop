package media

import "os/exec"

// Hide starts a process with no window of its own (on Windows; elsewhere it does nothing): for the
// other packages that run FFmpeg, since Big Top has no console of its own and Windows would give
// each one an empty console window.
func Hide(c *exec.Cmd) { hideWindow(c) }

// Watched is Hide plus the above-normal priority a picture someone is watching runs at.
func Watched(c *exec.Cmd) {
	hideWindow(c)
	playbackPriority(c)
}
