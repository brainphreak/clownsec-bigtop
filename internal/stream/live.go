package stream

// Live 3D settings: the strength, screen depth, edge fix and eye swap of a stream whose eyes are
// drawn here (baked: VLC, an iPhone) -- or the edge fix of an RGBD stream's depth -- changed while it
// plays, from the page (a phone's browser beside VLC on the glasses). And pacing: a baked stream is
// made only a little ahead of what its player has fetched, so a change shows within seconds rather
// than after everything made ahead of it.

import (
	"context"
	"regexp"
	"strconv"
	"time"

	"github.com/brainphreak/clownsec-bigtop/internal/depth3d"
)

// Look: the 3D settings a viewer can change while watching.
type Look struct {
	Strength float32 `json:"strength"` // % of the width between the eyes at the nearest point
	Conv     float32 `json:"conv"`     // the depth (0 far .. 1 near) on the screen
	Edge     int     `json:"edge"`     // edge fix (0 = off)
	Swap     bool    `json:"swap"`
}

// DefaultLook: the converter's defaults.
func DefaultLook() Look {
	d := depth3d.Defaults
	return Look{Strength: d.Strength, Conv: d.Conv, Edge: d.Edge}
}

// SetLook changes the stream's 3D settings (from its next frame).
func (s *Session) SetLook(l Look) {
	s.mu.Lock()
	s.look, s.lookVer = l, s.lookVer+1
	s.mu.Unlock()
}

// Look: the stream's 3D settings now.
func (s *Session) Look() Look {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.look
}

// applyLook puts a changed look into a converter's settings; ver is the caller's last seen version.
func (s *Session) applyLook(set *depth3d.Settings, ver *int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lookVer == *ver {
		return
	}
	*ver = s.lookVer
	set.Strength, set.Conv, set.Edge = s.look.Strength, s.look.Conv, max(0, s.look.Edge)
	if s.look.Swap {
		set.Strength = -set.Strength // the eyes' shifts the other way round: swapped
	}
}

var reSeg = regexp.MustCompile(`^s(\d+)\.ts$`)

// Fetched notes a segment a player asked for.
func (s *Session) Fetched(name string) {
	if m := reSeg.FindStringSubmatch(name); m != nil {
		n, _ := strconv.ParseInt(m[1], 10, 64)
		for {
			old := s.fetched.Load()
			if n <= old || s.fetched.CompareAndSwap(old, n) {
				break
			}
		}
	}
}

// segSecs: an HLS segment of a film (live streams: 1 s).
const segSecs = 2

// leadSecs: how far ahead of its player a baked stream is made.
const leadSecs = 12

// startLeadSecs: the lead before the player has fetched anything.
const startLeadSecs = 24

// pace waits until frame n (at fps) is within the lead of what the player has fetched.
func (s *Session) pace(ctx context.Context, n int64, fps float64) {
	for ctx.Err() == nil {
		f := s.fetched.Load()
		ahead := float64(n)/fps - float64(f+1)*segSecs
		lead := float64(leadSecs)
		if f < 0 {
			// nothing fetched yet: enough listed for a player that starts behind the newest part (as
			// it does with a playlist still growing: ExoPlayer) -- the encoder holds a few seconds back
			lead = startLeadSecs
		}
		if ahead < lead {
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// IdleSecs: seconds since its player last asked for anything.
func (s *Session) IdleSecs() int64 { return (time.Now().UnixMilli() - s.last.Load()) / 1000 }
