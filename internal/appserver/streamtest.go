package appserver

import (
	"errors"
	"time"

	"github.com/brainphreak/clownsec-bigtop/internal/library"
	"github.com/brainphreak/clownsec-bigtop/internal/stream"
)

// ErrStreamBusy: someone is watching 2D made 3D -- a test now would slow their film and time wrong.
var ErrStreamBusy = errors.New("a 2D to 3D stream is playing")

// StreamSpeed: how many times faster than it plays the apps' own stream -- 2D made 3D here, the eyes
// drawn side by side at eyeH each -- is made from clip with the given depth size. One clearly too
// slow is stopped early (its speed so far).
func (s *Server) StreamSpeed(clip string, m *library.Media, tier, eyeH int, need float64) (float64, error) {
	if s.Streams.DepthBusy() {
		return 0, ErrStreamBusy
	}
	sess, err := s.Streams.Start(stream.Source{Path: clip, Media: m, Name: "speed test"},
		stream.Options{Depth: true, Tier: tier, Height: eyeH, Audio: -1, Bake: "fsbs"})
	if err != nil {
		return 0, err
	}
	defer s.Streams.Stop(sess.ID)
	t0 := time.Now()
	for time.Since(t0) < 60*time.Second {
		time.Sleep(500 * time.Millisecond)
		sess.Touch()
		if err := sess.Err(); err != nil {
			return 0, err
		}
		st := sess.StatsNow()
		if st.Finished || (time.Since(t0) > 10*time.Second && st.Frames >= 60 && st.Speed < need*0.7) {
			return st.Speed, nil
		}
	}
	return sess.StatsNow().Speed, nil
}
