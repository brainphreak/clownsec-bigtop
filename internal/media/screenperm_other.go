//go:build !darwin

package media

// ScreenAllowed: other systems need no permission to record the screen.
func ScreenAllowed() bool { return true }

// AskScreen: nothing to ask outside macOS.
func AskScreen() bool { return true }

// ScreenPermHelp: not used outside macOS.
const ScreenPermHelp = ""
