//go:build !windows

package server

const mouseSupported = false

func mouseSend(dx, dy, prev, now, wheel int) {}

func pointerAt() (int, int, bool) { return 0, 0, false }

func typeText(t string) {}

func typeKey(name string) {}
