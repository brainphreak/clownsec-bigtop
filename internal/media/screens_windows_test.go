//go:build windows

package media

import (
	"testing"
	"time"
)

// screens() is asked for many times a second while mirroring: it must not use up Go's ~2000
// Windows callbacks (the program ends when they run out).
func TestScreensManyTimes(t *testing.T) {
	for i := 0; i < 5000; i++ {
		monMu.Lock()
		monAt = time.Time{} // past the cache: enumerate every time
		monMu.Unlock()
		screens()
	}
}
