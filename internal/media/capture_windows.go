//go:build windows

package media

import (
	"context"
	"fmt"
	"log"
	"os/exec"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var dda struct {
	once sync.Once
	ok   bool
}

// ddaWorks: whether Desktop Duplication captures here (it needs FFmpeg 6 or newer and the desktop
// Big Top runs on; not over Remote Desktop) -- tried once.
func (t *Tool) ddaWorks() bool {
	dda.once.Do(func() {
		ff, _ := t.Paths()
		if ff == "" {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		c := exec.CommandContext(ctx, ff, "-hide_banner", "-v", "error", "-f", "lavfi", "-i",
			"ddagrab=output_idx=0:framerate=10,hwdownload,format=bgra", "-frames:v", "1", "-f", "null", "-")
		hideWindow(c)
		dda.ok = c.Run() == nil
		log.Printf("mirroring: screen capture by %s", map[bool]string{true: "Desktop Duplication", false: "GDI"}[dda.ok])
	})
	return dda.ok
}

var (
	user32                        = syscall.NewLazyDLL("user32.dll")
	pEnumDisplayMonitors          = user32.NewProc("EnumDisplayMonitors")
	pGetMonitorInfoW              = user32.NewProc("GetMonitorInfoW")
	pSetThreadDpiAwarenessContext = user32.NewProc("SetThreadDpiAwarenessContext")
)

type monitorInfoEx struct {
	Size    uint32
	Monitor struct{ L, T, R, B int32 }
	Work    struct{ L, T, R, B int32 }
	Flags   uint32
	Device  [32]uint16
}

// screens: every monitor, in real pixels (per-monitor DPI aware, like FFmpeg's gdigrab), the main
// one first. Asked often (each mirroring mouse packet looks up its screen), so the list is kept
// for two seconds.
//
// ONE callback for the life of the process: syscall.NewCallback never frees one and Go allows
// about 2000, after which it ends the program. A new closure per call (each a new callback) ran
// out after a couple of minutes of mirroring at 20 lookups a second, and Big Top vanished.
var (
	monMu     sync.Mutex
	monFound  []Screen // filled by monitorCB during EnumDisplayMonitors (monMu held)
	monList   []Screen
	monAt     time.Time
	monitorCB = syscall.NewCallback(func(h, hdc, rc, lp uintptr) uintptr {
		var mi monitorInfoEx
		mi.Size = uint32(unsafe.Sizeof(mi))
		if r, _, _ := pGetMonitorInfoW.Call(h, uintptr(unsafe.Pointer(&mi))); r != 0 {
			monFound = append(monFound, Screen{X: int(mi.Monitor.L), Y: int(mi.Monitor.T),
				W: int(mi.Monitor.R - mi.Monitor.L), H: int(mi.Monitor.B - mi.Monitor.T), Primary: mi.Flags&1 != 0, Mon: h})
		}
		return 1
	})
)

func screens() []Screen {
	monMu.Lock()
	defer monMu.Unlock()
	if monList != nil && time.Since(monAt) < 2*time.Second {
		return append([]Screen(nil), monList...)
	}
	runtime.LockOSThread() // the awareness is the OS thread's: the goroutine must not move off it
	defer runtime.UnlockOSThread()
	if pSetThreadDpiAwarenessContext.Find() == nil {
		old, _, _ := pSetThreadDpiAwarenessContext.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
		defer pSetThreadDpiAwarenessContext.Call(old)
	}
	monFound = nil
	pEnumDisplayMonitors.Call(0, 0, monitorCB, 0)
	monList, monAt = ordered(monFound), time.Now()
	return append([]Screen(nil), monList...)
}

// screenInput: Desktop Duplication (ddagrab: the graphics card copies the screen -- 4K at 30 a
// second where GDI manages about 16) when it works here, for the chosen monitor's output; else GDI.
// Several monitors used to mean GDI with the screen's place as offsets, and with mixed display
// scaling (or the main screen not at the desktop's top left) GDI refused the area: the stream
// ended before any picture.
func (t *Tool) screenInput(s Screen, fps int, cursor string) []string {
	if t.ddaWorks() {
		idx := 0
		if len(Screens()) > 1 {
			idx = ddaOutput(s.Mon)
		}
		if idx >= 0 {
			return []string{"-thread_queue_size", "4", "-f", "lavfi", "-i",
				fmt.Sprintf("ddagrab=output_idx=%d:framerate=%d:draw_mouse=%s,hwdownload,format=bgra", idx, fps, cursor)}
		}
	}
	return []string{"-thread_queue_size", "4", "-f", "gdigrab", "-framerate", fmt.Sprint(fps), "-draw_mouse", cursor,
		"-offset_x", fmt.Sprint(s.X), "-offset_y", fmt.Sprint(s.Y), "-video_size", fmt.Sprintf("%dx%d", s.W, s.H), "-i", "desktop"}
}

var (
	dxgi                = syscall.NewLazyDLL("dxgi.dll")
	pCreateDXGIFactory1 = dxgi.NewProc("CreateDXGIFactory1")
	iidIDXGIFactory1    = syscall.GUID{Data1: 0x770aae78, Data2: 0xf26f, Data3: 0x4dba, Data4: [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}
)

// comCall: method n of a COM object's vtable
func comCall(obj uintptr, n int, args ...uintptr) uintptr {
	vt := *(*uintptr)(unsafe.Pointer(obj))
	fn := *(*uintptr)(unsafe.Pointer(vt + uintptr(n)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return r
}

// ddaOutput: the Desktop Duplication output number of monitor mon (-1: none -- it's on another
// graphics card than the first, which ddagrab doesn't reach). ddagrab enumerates the outputs of
// the first adapter; matched by monitor handle, nothing to do with coordinates or scaling.
func ddaOutput(mon uintptr) int {
	if mon == 0 || pCreateDXGIFactory1.Find() != nil {
		return -1
	}
	var f uintptr
	if r, _, _ := pCreateDXGIFactory1.Call(uintptr(unsafe.Pointer(&iidIDXGIFactory1)), uintptr(unsafe.Pointer(&f))); r != 0 || f == 0 {
		return -1
	}
	defer comCall(f, 2) // Release
	var ad uintptr
	if comCall(f, 12, 0, uintptr(unsafe.Pointer(&ad))) != 0 || ad == 0 { // IDXGIFactory1::EnumAdapters1(0)
		return -1
	}
	defer comCall(ad, 2)
	for i := 0; i < 16; i++ {
		var out uintptr
		if comCall(ad, 7, uintptr(i), uintptr(unsafe.Pointer(&out))) != 0 || out == 0 { // IDXGIAdapter::EnumOutputs
			return -1
		}
		var desc struct { // DXGI_OUTPUT_DESC
			Name     [32]uint16
			L, T     int32
			R, B     int32
			Attached int32
			Rotation int32
			Monitor  uintptr
		}
		ok := comCall(out, 7, uintptr(unsafe.Pointer(&desc))) == 0 // IDXGIOutput::GetDesc
		comCall(out, 2)
		if ok && desc.Monitor == mon {
			return i
		}
	}
	return -1
}

// soundInput: none -- FFmpeg can't record what Windows plays; Big Top serves it (loopback_windows.go).
func soundInput() []string { return nil }
