package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/brainphreak/clownsec-bigtop/internal/library"
)

// Job is one stream for the 3DS.
type Job struct {
	Path    string
	Media   *library.Media
	StartMs int64
	Stereo  bool     // the player wants a 3D-sized frame (side-by-side source): up to 800x480, not 400x240
	OU      string   // an over/under source ("hou", "fou"): rearranged first (OUFilter); Media is its size after
	Audio   int      // ffmpeg stream index of the audio track (-1 = the file's default)
	Burn    int      // ffmpeg stream index of a subtitle to burn into the picture (-1 = none)
	Kbps    int      // video bitrate (0 = the default for the size)
	DurMs   int64    // stop after this much video (0 = to the end); the speed test
	Live    *Capture // mirroring: read this live source instead of Path (Media describes it)
	Game    bool     // mirroring in Game mode: the least delay (see liveEnc)
	// Clock: mirroring whose sound is its own input (Windows' sound via Big Top, Linux's PulseAudio):
	// the picture and the sound both stamped with the time they arrive and counted from T0Ms, as in
	// Game mode. The sound always carries the clock's time; the picture counted from 0 beside it, and
	// newer FFmpeg (8+) no longer brings the sound back to 0 -- it sat decades "ahead" and none of it
	// was ever sent: mirroring on Windows had no sound.
	Clock bool
	T0Ms  int64 // Game mode / Clock: the stream's time 0 as a Unix time in ms (its timestamps count from it)
}

// clocked: a live job timed by the clock (Game mode, or Clock) -- see Job.Clock
func (j Job) clocked() bool { return j.Live != nil && (j.Game || j.Clock) }

// Size is the frame the 3DS gets: the source's shape (its pixel aspect applied), shrunk to fit
// 400x240 (2D) or 800x480 (side by side, like the Plex path), never enlarged, even numbers.
// The player splits and fits a side-by-side frame itself, so its layout is kept as it is.
func Size(m *library.Media, stereo bool) (int, int) {
	bw, bh := 400.0, 240.0
	if stereo {
		bw, bh = 800, 480
	}
	sar := m.SAR
	if sar <= 0 {
		sar = 1
	}
	dw, dh := float64(m.W)*sar, float64(m.H)
	if dw <= 0 || dh <= 0 {
		return int(bw), int(bh)
	}
	f := bw / dw
	if bh/dh < f {
		f = bh / dh
	}
	if f > 1 {
		f = 1
	}
	even := func(v float64) int {
		n := int(v+0.5) &^ 1
		if n < 2 {
			n = 2
		}
		return n
	}
	return even(dw * f), even(dh * f)
}

// Args is the ffmpeg command line for a job: one MPEG-TS of H.264 (8-bit 4:2:0 High, which the
// New 3DS decoder takes) + stereo AAC on stdout.
func Args(j Job) []string {
	m := j.Media
	w, h := Size(m, j.Stereo)
	kbps := j.Kbps
	if kbps <= 0 {
		kbps = 900
		if j.Stereo {
			kbps = 2000
		}
	}
	audio := j.Audio
	if audio < 0 && len(m.Audio) > 0 {
		audio = m.Audio[0].Index
		for _, t := range m.Audio {
			if t.Default {
				audio = t.Index
				break
			}
		}
	}
	a := []string{"-hide_banner", "-nostdin", "-v", "error"}
	if j.clocked() {
		a = append(a, gameClock...)
	}
	in, vsel, asel := srcIn(j, 0, true, true, audio)
	a = append(a, in...)

	var chain []string
	if m.Interl {
		chain = append(chain, "yadif")
	}
	if f := OUFilter(j.OU, j.Stereo); f != "" {
		chain = append(chain, f)
	}
	chain = append(chain, fmt.Sprintf("scale=%d:%d", w, h), "setsar=1", "format=yuv420p")
	if j.Burn >= 0 { // the picture subtitle goes on at full size, before the shrink
		a = append(a, "-filter_complex", fmt.Sprintf("[0:%d][0:%d]overlay=(W-w)/2:H-h,%s[v]",
			m.Video, j.Burn, strings.Join(chain, ",")), "-map", "[v]")
	} else {
		a = append(a, "-map", vsel, "-vf", strings.Join(chain, ","))
	}
	if asel != "" {
		a = append(a, "-map", asel)
	}
	a = append(a, "-sn", "-dn",
		"-c:v", "libx264", "-preset", "veryfast", "-profile:v", "high", "-level", "4.0",
		"-b:v", fmt.Sprintf("%dk", kbps), "-maxrate", fmt.Sprintf("%dk", kbps*3/2),
		"-bufsize", fmt.Sprintf("%dk", kbps*2), "-g", "48")
	a = append(a, liveEnc(j, kbps)...)
	a = append(a, liveOut(j)...)
	a = append(a, gameOut(j)...)
	if asel != "" {
		// stereo: a 5.1 track otherwise comes out as 6-channel AAC, which the 3DS plays as silence
		a = append(a, "-c:a", "aac", "-ac", "2", "-ar", "48000", "-b:a", "128k")
		a = append(a, soundFromStart(j)...)
	}
	return append(a, "-f", "mpegts", "-muxdelay", "0", "-muxpreload", "0", "pipe:1")
}

// Transcode runs a job, writing the stream to w until it ends or ctx is cancelled (the 3DS
// went away, or asked for another place in the video).
func (t *Tool) Transcode(ctx context.Context, j Job, w io.Writer) error {
	ff, _ := t.Paths()
	if ff == "" {
		return errors.New("ffmpeg not found")
	}
	cmd := exec.CommandContext(ctx, ff, Args(j)...)
	hideWindow(cmd)
	playbackPriority(cmd)
	cmd.Stdout = w
	var stderr bytes.Buffer
	cmd.Stderr = &limited{&stderr, 4096}
	cmd.WaitDelay = 3 * time.Second
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil // stopped on purpose
	}
	if err != nil && stderr.Len() > 0 {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return err
}

type limited struct {
	b *bytes.Buffer
	n int
}

func (l *limited) Write(p []byte) (int, error) {
	if room := l.n - l.b.Len(); room > 0 {
		if len(p) > room {
			l.b.Write(p[:room])
		} else {
			l.b.Write(p)
		}
	}
	return len(p), nil
}

// SubExt is the file a text subtitle track becomes: ASS stays ASS (its styling), the rest SRT.
func SubExt(codec string) string {
	if codec == "ass" || codec == "ssa" {
		return "ass"
	}
	return "srt"
}

// SubOut is one text track to write: the stream index, its codec and the file.
type SubOut struct {
	Index int
	Codec string
	Out   string
}

// ExtractSubs writes several text tracks of one video in ONE pass: ffmpeg reads the whole file to
// collect a track (its packets are spread through it), so one pass for all of them, not one each --
// for a 4K film on a network share that's minutes per pass.
func (t *Tool) ExtractSubs(path string, subs []SubOut) error {
	ff, _ := t.Paths()
	if ff == "" {
		return errors.New("ffmpeg not found")
	}
	if len(subs) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Minute)
	defer cancel()
	args := []string{"-hide_banner", "-nostdin", "-v", "error", "-y", "-i", path}
	for _, s := range subs {
		ext := SubExt(s.Codec)
		c := "srt"
		if ext == "ass" {
			c = "copy"
		}
		args = append(args, "-map", fmt.Sprintf("0:%d", s.Index), "-c:s", c, "-f", ext, s.Out+".part")
	}
	cmd := exec.CommandContext(ctx, ff, args...)
	hideWindow(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &limited{&stderr, 2048}
	err := cmd.Run()
	for _, s := range subs {
		if err != nil {
			os.Remove(s.Out + ".part")
		} else if e := os.Rename(s.Out+".part", s.Out); e != nil && err == nil {
			err = e
		}
	}
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// ExtractSub writes one text subtitle track to out. ffmpeg reads the whole file for it, so on a
// big file over a network this takes a while -- callers cache the result.
func (t *Tool) ExtractSub(path string, index int, codec, out string) error {
	ff, _ := t.Paths()
	if ff == "" {
		return errors.New("ffmpeg not found")
	}
	ext := SubExt(codec)
	tmp := out + ".part"
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	c := "srt"
	if ext == "ass" {
		c = "copy"
	}
	cmd := exec.CommandContext(ctx, ff, "-hide_banner", "-nostdin", "-v", "error", "-y", "-i", path,
		"-map", fmt.Sprintf("0:%d", index), "-c:s", c, "-f", ext, tmp)
	hideWindow(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &limited{&stderr, 2048}
	if err := cmd.Run(); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return os.Rename(tmp, out)
}

// liveX264: mirroring -- no B-frames or look-ahead holding pictures back (zerolatency), but ONE
// slice per picture: zerolatency's sliced threads cut each picture into several slices, and the
// New 3DS's hardware decoder managed only ~12.7 such pictures a second (2D or 3D alike) where it
// does 25+ of a movie's single-slice ones -- mirroring fell behind and restarted every ~10 s.
// Two frame threads instead: plenty for 3DS sizes, two pictures of delay at most.
var liveX264 = []string{"-tune", "zerolatency", "-x264-params", "sliced-threads=0:threads=2"}

// liveEnc: the encoder settings a live job adds (after the usual ones, which they override).
// Game mode trades a little picture quality for delay: one encoder thread (each frame thread
// holds a picture back), a rate buffer of about a tenth of a second so a busy scene doesn't
// arrive as a burst the 3DS waits through, and a keyframe every two seconds (the player jumps
// to the newest one when it falls behind).
func liveEnc(j Job, kbps int) []string {
	if j.Live == nil {
		return nil
	}
	if !j.Game {
		return liveX264
	}
	return []string{"-tune", "zerolatency", "-x264-params", "sliced-threads=0:threads=1",
		"-maxrate", fmt.Sprintf("%dk", kbps), "-bufsize", fmt.Sprintf("%dk", max(kbps/8, 100)), "-g", "120"}
}

// Over/under sources (OU "hou" / "fou"): the 3DS (and Big Top's own players) take side by side or
// 2D, so the frame is rearranged first -- both eyes side by side (full: each eye whole), or the
// left (top) eye alone. A half OU eye is half height: stretched back.

// OUFilter: the filter that rearranges an OU frame ("" for anything else).
func OUFilter(layout string, stereo bool) string {
	if layout != "hou" && layout != "fou" {
		return ""
	}
	f := "stereo3d=abl:ml" // the top eye alone
	if stereo {
		f = "stereo3d=abl:sbsl"
	}
	if layout == "hou" {
		f += ",scale=w=iw:h=ih*2:flags=lanczos"
	}
	return f
}

// OUMedia: what an OU source looks like after OUFilter (its size; the rest the same).
func OUMedia(m *library.Media, layout string, stereo bool) *library.Media {
	if m == nil || (layout != "hou" && layout != "fou") {
		return m
	}
	c := *m
	if stereo {
		c.W *= 2
	}
	if layout == "fou" {
		c.H /= 2
	}
	return &c
}

// soundFromStart: silence from the stream's first picture until the sound begins. Starting part
// way in, the picture starts at the keyframe before (a copied YouTube feed, a file's -ss) and the
// sound where asked: seconds of picture with no sound first -- and a 3DS that sees ~2 s of picture
// without sound decides there is none, and plays the whole stream silent (so: now and then, after
// a switch or a seek). Not for live sources (mirroring), which start together.
func soundFromStart(j Job) []string {
	if j.Live != nil {
		return nil
	}
	return []string{"-af", "aresample=async=1:first_pts=0"}
}
