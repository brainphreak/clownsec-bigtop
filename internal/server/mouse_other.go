//go:build !windows

package server

const mouseSupported = false

func mouseSend(dx, dy, prev, now, wheel int) {}
