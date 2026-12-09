package media

import (
	"fmt"

	"github.com/brainphreak/clownsec-bigtop/internal/library"
)

// Mirroring: instead of a file, a job can read a live source -- this computer's screen (and its
// sound) -- through FFmpeg's screen grabbers. The rest of the stream (H.264 for a New 3DS, moflex
// for an Old 3DS, 2D to 3D) is the same as for a video file.

// Screen is one display that can be mirrored.
type Screen struct {
	N       int     `json:"n"`
	Name    string  `json:"name"`
	X, Y    int     `json:"-"`
	W       int     `json:"w"`
	H       int     `json:"h"`
	Primary bool    `json:"primary,omitempty"`
	Mon     uintptr `json:"-"` // Windows: the monitor's handle (picks its Desktop Duplication output)
}

// Capture is a live input: FFmpeg input arguments for the picture and, optionally, the sound.
type Capture struct {
	Video []string // ... "-i", source
	Audio []string // nil: no sound (unless Muxed)
	Muxed bool     // the sound is in the Video input (a capture piped from another FFmpeg)
	Fps   int
}

// Screens lists the displays this computer has (the first is the main one); nil when it can't tell.
func Screens() []Screen { return screens() }

// ScreenCapture: the capture of one screen at fps. sound, when not nil, is the FFmpeg input for
// the computer's sound (on Windows Big Top records it itself); nil = FFmpeg's own, where it has one.
// cursor: the computer's pointer drawn into the picture (the 3DS turns it off unless its mouse is on).
func (t *Tool) ScreenCapture(s Screen, fps int, sound []string, cursor bool) *Capture {
	if fps <= 0 {
		fps = 30
	}
	c := &Capture{Fps: fps, Video: t.screenInput(s, fps, b01(cursor)), Audio: sound}
	if c.Audio == nil {
		c.Audio = soundInput()
	}
	return c
}

// LiveMedia: what a capture looks like to the stream code (one picture, maybe one sound).
func LiveMedia(s Screen, c *Capture) *library.Media {
	m := &library.Media{Video: 0, W: s.W, H: s.H, FpsNum: c.Fps, FpsDen: 1, Ver: library.ProbeVer}
	if c.Audio != nil || c.Muxed {
		m.Audio = []library.Track{{Index: 0, Codec: "pcm", Channels: 2, Default: true}}
	}
	return m
}

// srcIn: the input arguments for a job's picture and/or sound, the inputs numbered from base, and
// the selectors -map and filters use for them ("0:3"); a == "" when there's no sound.
func srcIn(j Job, base int, video, sound bool, audio int) (args []string, v, a string) {
	if c := j.Live; c != nil {
		n := base
		if video {
			args = append(args, LiveIn...)
			if j.clocked() {
				args = append(args, wallClock...)
			}
			args = append(args, c.Video...)
			v = fmt.Sprintf("%d:v:0", n)
			if c.Muxed && sound && audio >= 0 {
				a = fmt.Sprintf("%d:a:0", n)
			}
			n++
		}
		if sound && !c.Muxed && c.Audio != nil && audio >= 0 {
			args = append(args, LiveIn...)
			if j.Game {
				// the computer's sound reaches FFmpeg ~0.16 s after the moment it belongs to, and
				// FFmpeg holds each picture until it has the sound for that moment: measured, the
				// picture took 0.30 s through Big Top with sound and 0.14 s without. Stamped a
				// little later, the sound never looks behind and no picture waits for it (the Game
				// mode player plays the sound as it comes, not timed to the picture).
				args = append(args, "-itsoffset", "0.2")
			}
			args = append(args, c.Audio...)
			a = fmt.Sprintf("%d:a:0", n)
		}
		return
	}
	if !video && library.IsRemote(j.Path) && Remote != nil { // only its sound: a remote video sends that alone
		if sound && audio >= 0 {
			args, a = Remote.SoundInput(j.Path, j.StartMs), fmt.Sprintf("%d:a:0", base)
		}
		return
	}
	args = append(args, InputArgs(j.Path, j.StartMs)...)
	v = fmt.Sprintf("%d:%d", base, j.Media.Video)
	if sound && audio >= 0 {
		a = fmt.Sprintf("%d:%d", base, audio)
	}
	return
}

// LiveIn: before each live input -- start at once. FFmpeg otherwise studies an input for up to
// 5 s before it begins (the formats here are all given), and the screen grabber's pictures queue
// up meanwhile and are sent afterwards: 2D to 3D mirroring ran ~9 s behind the computer.
var LiveIn = []string{"-probesize", "32", "-analyzeduration", "0", "-fflags", "nobuffer"}

// (No -thread_queue_size on live inputs: newer FFmpeg takes it only as an output option and
// refused to open the screen at all -- "cannot be applied to input url ddagrab=..." -- so mirroring
// never started there. FFmpeg's own queue is short enough for these.)

// Game mode's clock: the picture and the computer's sound each stamped with the time they arrive
// (wallClock on the picture; the sound always has it), kept as they are (-copyts) from the earlier
// of the two (-start_at_zero). Counted each from its own first piece instead, the sound -- which
// starts later, Big Top opening Windows' sound first -- sat behind the picture by that start-up
// gap, and FFmpeg holds a picture until the sound of the same moment is in: every picture waited
// ~0.7-1 s. Lined up by the clock, a picture waits only for the sound's few ms on the way.
var (
	wallClock = []string{"-use_wallclock_as_timestamps", "1"}
	gameClock = []string{"-copyts"}
)

// gameOut: Game mode's timestamps count from j.T0Ms (a Unix time the 3DS is told), so the 3DS can
// tell how old each picture is when it shows it -- the clock-stamped times less T0.
func gameOut(j Job) []string {
	if !j.clocked() || j.T0Ms <= 0 {
		return nil
	}
	// each picture's length in its PES header: the 3DS can use a picture the moment it is in,
	// instead of waiting for the next one to start (a whole picture's time)
	return []string{"-output_ts_offset", fmt.Sprintf("-%.3f", float64(j.T0Ms)/1000), "-omit_video_pes_length", "0"}
}

// liveOut: output options for a live job -- no waiting to fill buffers.
func liveOut(j Job) []string {
	if j.Live == nil {
		return nil
	}
	if j.Game {
		// FFmpeg's muxer otherwise holds each picture until it has the sound for the same moment
		// (up to 10 s): the computer's sound comes by another path, so pictures waited for it
		return []string{"-flush_packets", "1", "-max_interleave_delta", "0"}
	}
	return []string{"-flush_packets", "1"}
}

// ordered: the main screen first, then left to right; numbered from 0.
func ordered(in []Screen) []Screen {
	out := make([]Screen, 0, len(in))
	for _, s := range in {
		if s.Primary {
			out = append(out, s)
		}
	}
	for _, s := range in {
		if !s.Primary {
			out = append(out, s)
		}
	}
	for i := 1; i < len(out); i++ { // left to right after the main one
		for k := i; k > 1 && out[k].X < out[k-1].X; k-- {
			out[k], out[k-1] = out[k-1], out[k]
		}
	}
	for i := range out {
		out[i].N = i
	}
	return out
}

// plainClock drops wall-clock timestamps from inputs: needed beside a screen grabber (whose
// pictures carry the wall clock), wrong beside pictures timed from 0 (the 2D-to-3D pipe).
func plainClock(args []string) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] == "-use_wallclock_as_timestamps" && i+1 < len(args) {
			i++
			continue
		}
		out = append(out, args[i])
	}
	return out
}

// b01: FFmpeg's 0 / 1 for a capture option.
func b01(v bool) string {
	if v {
		return "1"
	}
	return "0"
}
