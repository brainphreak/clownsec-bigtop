//go:build windows

package youtube

import (
	"os/exec"
	"syscall"
)

// hide: no console window flashing up for yt-dlp and FFmpeg (Big Top is a tray app)
func hide(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
