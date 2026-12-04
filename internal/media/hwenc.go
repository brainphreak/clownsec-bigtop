package media

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// The browser's 2D-to-3D stream decodes and encodes on the graphics chip where it can, so the
// processor is left for drawing the eyes (a 3840x1080 x264 encode and an HEVC decode each take
// much of it).

// HWEncoder: the H.264 encoder for the browser's big 3D pictures -- the graphics chip's when one
// works here (tried once with a tiny encode), else x264.
type HWEncoder struct {
	Name string // ffmpeg encoder
	HW   bool
}

var (
	hwOnce sync.Once
	hwBest HWEncoder
)

func hwCandidates() []string {
	switch runtime.GOOS {
	case "darwin":
		return []string{"h264_videotoolbox"}
	case "windows":
		return []string{"h264_nvenc", "h264_amf", "h264_qsv"}
	default:
		return []string{"h264_nvenc", "h264_qsv"}
	}
}

// BrowserEncoder: the best working H.264 encoder (found once).
func (t *Tool) BrowserEncoder() HWEncoder {
	hwOnce.Do(func() {
		hwBest = HWEncoder{Name: "libx264"}
		ff, _ := t.Paths()
		if ff == "" {
			return
		}
		for _, c := range hwCandidates() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			cmd := exec.CommandContext(ctx, ff, "-hide_banner", "-v", "error", "-f", "lavfi", "-i",
				"color=c=gray:s=1280x720:r=30:d=0.5", "-c:v", c, "-pix_fmt", "yuv420p", "-f", "null", "-")
			hideWindow(cmd)
			out, err := cmd.CombinedOutput()
			cancel()
			if err == nil {
				hwBest = HWEncoder{Name: c, HW: true}
				break
			}
			log.Printf("encoder %s: not usable (%v %s)", c, err, strings.SplitN(string(out), "\n", 2)[0])
		}
		log.Printf("browser 3D encoder: %s", hwBest.Name)
	})
	return hwBest
}

// Args: the encoder's options at about kbps (keyframes are forced by the caller, for HLS).
func (e HWEncoder) Args(kbps int) []string {
	b, mx, buf := fmt.Sprintf("%dk", kbps), fmt.Sprintf("%dk", kbps*3/2), fmt.Sprintf("%dk", kbps*2)
	a := []string{"-c:v", e.Name}
	switch e.Name {
	case "h264_videotoolbox":
		a = append(a, "-b:v", b, "-maxrate", mx, "-bufsize", buf, "-profile:v", "high", "-allow_sw", "1")
	case "h264_nvenc":
		a = append(a, "-preset", "p4", "-rc", "vbr", "-b:v", b, "-maxrate", mx, "-bufsize", buf, "-profile:v", "high", "-forced-idr", "1")
	case "h264_amf":
		a = append(a, "-quality", "speed", "-rc", "vbr_peak", "-b:v", b, "-maxrate", mx, "-profile:v", "high")
	case "h264_qsv":
		a = append(a, "-preset", "faster", "-b:v", b, "-maxrate", mx, "-bufsize", buf, "-profile:v", "high")
	default:
		a = append(a, "-preset", "veryfast", "-crf", "21", "-maxrate", mx, "-bufsize", buf, "-profile:v", "high")
	}
	return append(a, "-pix_fmt", "yuv420p")
}

// hwDecode: FFmpeg's input options to decode on the graphics chip where it can (it falls back to
// the processor by itself)
var hwDecode = []string{"-hwaccel", "auto"}

// SpeedClipHEVC: the speed test's clip as 10-bit HEVC (the hardest common case for the browser's
// stream: many films are), made once from the H.264 clip with whichever HEVC encoder works here.
func (t *Tool) SpeedClipHEVC() (string, error) {
	p := filepath.Join(t.dataDir, "speedtest-hevc.mp4")
	if fi, err := os.Stat(p); err == nil && fi.Size() > 1<<20 {
		return p, nil
	}
	src, err := t.SpeedClip()
	if err != nil {
		return "", err
	}
	ff, _ := t.Paths()
	if ff == "" {
		return "", errors.New("ffmpeg not found")
	}
	tmp := p + ".tmp.mp4"
	var last error
	for _, enc := range [][]string{
		{"-c:v", "libx265", "-preset", "ultrafast", "-x265-params", "log-level=error", "-pix_fmt", "yuv420p10le", "-b:v", "6M"},
		{"-c:v", "hevc_videotoolbox", "-profile:v", "main10", "-pix_fmt", "p010le", "-b:v", "6M"},
		{"-c:v", "hevc_nvenc", "-profile:v", "main10", "-pix_fmt", "p010le", "-b:v", "6M"},
		{"-c:v", "hevc_videotoolbox", "-b:v", "6M"},
		{"-c:v", "hevc_nvenc", "-b:v", "6M"},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		a := append([]string{"-hide_banner", "-nostdin", "-v", "error", "-y", "-i", src, "-map", "0:v:0", "-map", "0:a:0?", "-c:a", "copy"}, enc...)
		cmd := exec.CommandContext(ctx, ff, append(a, "-tag:v", "hvc1", tmp)...)
		hideWindow(cmd)
		out, err := cmd.CombinedOutput()
		cancel()
		if err == nil {
			return p, os.Rename(tmp, p)
		}
		last = fmt.Errorf("%s: %v %s", enc[1], err, strings.SplitN(string(out), "\n", 2)[0])
	}
	os.Remove(tmp)
	return "", last
}
