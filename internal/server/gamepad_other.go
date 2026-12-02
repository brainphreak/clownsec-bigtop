//go:build !windows

package server

import "errors"

const padSupported = false

func padPlug() (uint32, error)         { return 0, errors.New("the controller needs Big Top on Windows") }
func padUnplug(uint32)                 {}
func padReport(uint32, PadState) error { return nil }
