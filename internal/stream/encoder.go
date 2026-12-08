package stream

import (
	"context"
	"fmt"
	"log"
	"os/exec"
	"runtime"
	"sync"
	"time"

	"github.com/brainphreak/clownsec-bigtop/internal/media"
)

// Encoder: the H.264 encoder the streams use -- the graphics chip's when this computer has one that
// works (tried once with a tiny encode), else x264.
type Encoder struct {
	Name string // ffmpeg encoder name
	HW   bool
}

var (
	encOnce sync.Once
	encBest Encoder
)

func candidates() []string {
	switch runtime.GOOS {
	case "darwin":
		return []string{"h264_videotoolbox"}
	case "windows":
		return []string{"h264_nvenc", "h264_amf", "h264_qsv"}
	default:
		return []string{"h264_nvenc", "h264_qsv"}
	}
}

// PickEncoder: the best working encoder (found once).
func PickEncoder(ffmpeg string) Encoder {
	encOnce.Do(func() {
		encBest = Encoder{Name: "libx264"}
		for _, c := range candidates() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			cmd := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-v", "error", "-f", "lavfi", "-i",
				"color=c=gray:s=1280x720:r=30:d=0.5", "-c:v", c, "-pix_fmt", "yuv420p", "-f", "null", "-")
			media.Hide(cmd)
			out, err := cmd.CombinedOutput()
			cancel()
			if err == nil {
				encBest = Encoder{Name: c, HW: true}
				break
			}
			log.Printf("encoder %s: not usable (%v %s)", c, err, firstLine(out))
		}
		log.Printf("encoder: %s", encBest.Name)
	})
	return encBest
}

func firstLine(b []byte) string {
	for i, c := range b {
		if c == '\n' {
			return string(b[:i])
		}
	}
	return string(b)
}

// Args: the encoder's ffmpeg options for a stream of kbps kilobits a second, a keyframe every gop.
func (e Encoder) Args(kbps, gop int, live bool) []string {
	b := fmt.Sprintf("%dk", kbps)
	mx := fmt.Sprintf("%dk", kbps*3/2)
	buf := fmt.Sprintf("%dk", kbps*2)
	a := []string{"-c:v", e.Name}
	switch e.Name {
	case "h264_videotoolbox":
		a = append(a, "-b:v", b, "-maxrate", mx, "-bufsize", buf, "-profile:v", "high", "-allow_sw", "1")
		if live {
			a = append(a, "-realtime", "1")
		}
	case "h264_nvenc":
		a = append(a, "-preset", "p4", "-rc", "vbr", "-b:v", b, "-maxrate", mx, "-bufsize", buf, "-profile:v", "high")
		if live {
			a = append(a, "-tune", "ll")
		}
	case "h264_amf":
		a = append(a, "-quality", "speed", "-rc", "vbr_peak", "-b:v", b, "-maxrate", mx, "-profile:v", "high")
	case "h264_qsv":
		a = append(a, "-preset", "faster", "-b:v", b, "-maxrate", mx, "-bufsize", buf, "-profile:v", "high")
	default:
		a = append(a, "-preset", "veryfast", "-b:v", b, "-maxrate", mx, "-bufsize", buf, "-profile:v", "high")
		if live {
			a = append(a, "-tune", "zerolatency")
		}
	}
	return append(a, "-pix_fmt", "yuv420p", "-g", fmt.Sprint(gop), "-bf", "0")
}
