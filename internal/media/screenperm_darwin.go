//go:build darwin

package media

import (
	"sync"

	"github.com/ebitengine/purego"
)

// macOS lets a program record the screen only once the user allows it (System Settings > Privacy &
// Security > Screen & System Audio Recording) -- for the app that started it: Terminal, when Big Top
// is opened from its .command file. Without it FFmpeg's capture never sends a picture.

var (
	cgOnce             sync.Once
	cgPreflight, cgAsk func() bool
)

func cg() {
	cgOnce.Do(func() {
		lib, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		purego.RegisterLibFunc(&cgPreflight, lib, "CGPreflightScreenCaptureAccess")
		purego.RegisterLibFunc(&cgAsk, lib, "CGRequestScreenCaptureAccess")
	})
}

// ScreenAllowed: whether this computer lets Big Top record its screen.
func ScreenAllowed() bool {
	cg()
	return cgPreflight == nil || cgPreflight()
}

// AskScreen: asks macOS for screen recording (the first time it shows its own message, and puts
// the app in System Settings' list to switch on); reports whether it is allowed now.
func AskScreen() bool {
	cg()
	if cgAsk == nil {
		return true
	}
	return cgAsk()
}

// ScreenPermHelp: what to do when ScreenAllowed is false.
const ScreenPermHelp = "macOS hasn't allowed Big Top to record the screen. Open System Settings > Privacy & Security > " +
	"Screen & System Audio Recording, switch on the app Big Top runs in (Terminal, if you opened its .command file), " +
	"then quit and start Big Top again."
