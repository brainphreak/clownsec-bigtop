//go:build !windows

package youtube

import "os/exec"

func hide(*exec.Cmd) {}
