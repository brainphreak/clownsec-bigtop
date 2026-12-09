package glasses

import (
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// VITURE's library (libglasses), its C functions as Go ones.

const (
	deviceCarina = 2 // xr_device_provider_get_device_type: the Luma Ultra
	imuModePose  = 1 // VITURE_IMU_MODE_POSE
	imuFreqLow   = 0 // 60 Hz
	imuFreqHigh  = 4 // 500 Hz
)

// the Luma Ultra (VITURE's SDK page: 3/6DoF)
var carinaPIDs = map[int]bool{0x1101: true, 0x1104: true}
var knownNames = map[int]string{0x1101: "Luma Ultra", 0x1104: "Luma Ultra"}

// the 3D (side-by-side, 3840 wide) display modes
func is3DMode(m int) bool { return m == 0x32 || m == 0x35 || m == 0x42 || m == 0x45 }

type sdk struct {
	fCreate        func(pid int32) uintptr
	fInitialize    func(h uintptr, cfg, cache uintptr) int32
	fStart         func(h uintptr) int32
	fStop          func(h uintptr) int32
	fShutdown      func(h uintptr) int32
	fDestroy       func(h uintptr)
	fDeviceType    func(h uintptr) int32
	fValidPID      func(pid int32) int32
	fNativeDoF     func(pid int32) int32
	fSupportsFreq  func(pid int32, mode, freq int32) int32
	fMarketName    func(pid int32, buf *byte, n *int32) int32
	fSetLogLevel   func(level int32)
	fSetDoF        func(h uintptr, six int32) int32
	fCarinaPose    func(h uintptr, pose *float32, predict float64, status *int32) int32
	fResetOrigin   func(h uintptr, pose *float32) int32
	fRegisterPose  func(h uintptr, cb uintptr) int32
	fOpenIMU       func(h uintptr, mode, freq uint8) int32
	fCloseIMU      func(h uintptr, mode uint8) int32
	fDisplayMode   func(h uintptr) int32
	fSwitch3D      func(h uintptr, is3d int32) int32
	fNativeSetMode func(h uintptr, mode int32) int32
}

func loadSDK(path string) (s *sdk, err error) {
	lib, err := openLibrary(path)
	if err != nil {
		return nil, fmt.Errorf("VITURE's library: %w", err)
	}
	defer func() { // (RegisterLibFunc panics on a missing function: an older or newer library)
		if r := recover(); r != nil {
			s, err = nil, fmt.Errorf("VITURE's library: %v", r)
		}
	}()
	s = &sdk{}
	reg := func(fp any, name string) { purego.RegisterLibFunc(fp, lib, name) }
	reg(&s.fCreate, "xr_device_provider_create")
	reg(&s.fInitialize, "xr_device_provider_initialize")
	reg(&s.fStart, "xr_device_provider_start")
	reg(&s.fStop, "xr_device_provider_stop")
	reg(&s.fShutdown, "xr_device_provider_shutdown")
	reg(&s.fDestroy, "xr_device_provider_destroy")
	reg(&s.fDeviceType, "xr_device_provider_get_device_type")
	reg(&s.fValidPID, "xr_device_provider_is_product_id_valid")
	reg(&s.fNativeDoF, "xr_device_provider_is_product_support_native_dof")
	reg(&s.fSupportsFreq, "xr_device_provider_is_product_support_imu_frequency")
	reg(&s.fMarketName, "xr_device_provider_get_market_name")
	reg(&s.fSetLogLevel, "xr_device_provider_set_log_level")
	reg(&s.fSetDoF, "xr_device_provider_set_dof_type_carina")
	reg(&s.fCarinaPose, "xr_device_provider_get_gl_pose_carina")
	reg(&s.fResetOrigin, "xr_device_provider_reset_origin_carina")
	reg(&s.fRegisterPose, "xr_device_provider_register_imu_pose_callback")
	reg(&s.fOpenIMU, "xr_device_provider_open_imu")
	reg(&s.fCloseIMU, "xr_device_provider_close_imu")
	reg(&s.fDisplayMode, "xr_device_provider_get_display_mode")
	reg(&s.fSwitch3D, "xr_device_provider_switch_dimension")
	reg(&s.fNativeSetMode, "xr_device_provider_native_set_mode")
	s.fSetLogLevel(1) // errors only (its own log is very chatty)
	return s, nil
}

func (s *sdk) create(pid int) uintptr    { return s.fCreate(int32(pid)) }
func (s *sdk) initialize(h uintptr) int  { return int(s.fInitialize(h, 0, 0)) }
func (s *sdk) start(h uintptr) int       { return int(s.fStart(h)) }
func (s *sdk) stop(h uintptr) int        { return int(s.fStop(h)) }
func (s *sdk) shutdown(h uintptr) int    { return int(s.fShutdown(h)) }
func (s *sdk) destroy(h uintptr)         { s.fDestroy(h) }
func (s *sdk) deviceType(h uintptr) int  { return int(s.fDeviceType(h)) }
func (s *sdk) validPID(pid int) bool     { return s.fValidPID(int32(pid)) != 0 }
func (s *sdk) nativeDoF(pid int) bool    { return s.fNativeDoF(int32(pid)) != 0 }
func (s *sdk) displayMode(h uintptr) int { return int(s.fDisplayMode(h)) }
func (s *sdk) nativeSetMode(h uintptr, m int) int {
	return int(s.fNativeSetMode(h, int32(m)))
}
func (s *sdk) supportsFreq(pid, mode, freq int) bool {
	return s.fSupportsFreq(int32(pid), int32(mode), int32(freq)) != 0
}
func (s *sdk) setDoF(h uintptr, six bool) int {
	v := int32(0)
	if six {
		v = 1
	}
	return int(s.fSetDoF(h, v))
}
func (s *sdk) switch3D(h uintptr, on bool) int {
	v := int32(0)
	if on {
		v = 1
	}
	return int(s.fSwitch3D(h, v))
}
func (s *sdk) openIMU(h uintptr, mode, freq int) int {
	return int(s.fOpenIMU(h, uint8(mode), uint8(freq)))
}
func (s *sdk) closeIMU(h uintptr, mode int) int { return int(s.fCloseIMU(h, uint8(mode))) }

func (s *sdk) carinaPose(h uintptr, pose *[7]float32, status *int) int {
	var st int32 = 1
	rc := s.fCarinaPose(h, &pose[0], 0, &st)
	*status = int(st)
	return int(rc)
}
func (s *sdk) carinaResetOrigin(h uintptr, pose *[7]float32) int {
	return int(s.fResetOrigin(h, &pose[0]))
}

func (s *sdk) marketName(pid int) string {
	buf := make([]byte, 128)
	n := int32(len(buf))
	if s.fMarketName(int32(pid), &buf[0], &n) != 0 || n <= 0 || int(n) > len(buf) {
		return ""
	}
	for i := 0; i < int(n); i++ { // (it may count a closing zero)
		if buf[i] == 0 {
			n = int32(i)
			break
		}
	}
	return string(buf[:n])
}

// the older models' pose arrives through a C callback; there is one at a time (one pair of glasses)
var (
	poseCBOnce sync.Once
	poseCB     uintptr
	poseMu     sync.Mutex
	poseTo     func([]float32)
)

func (s *sdk) registerPose(h uintptr, to func([]float32)) int {
	poseMu.Lock()
	poseTo = to
	poseMu.Unlock()
	poseCBOnce.Do(func() {
		poseCB = purego.NewCallback(func(data unsafe.Pointer, ts uint64) uintptr {
			if data == nil {
				return 0
			}
			d := unsafe.Slice((*float32)(data), 7) // (C memory, valid during the call)
			poseMu.Lock()
			f := poseTo
			poseMu.Unlock()
			if f != nil {
				f(append([]float32(nil), d...))
			}
			return 0
		})
	})
	return int(s.fRegisterPose(h, poseCB))
}
