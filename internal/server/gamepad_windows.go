//go:build windows

package server

import (
	"errors"
	"sync"
	"syscall"
	"unsafe"
)

// The 3DS as an Xbox 360 controller: a virtual pad on the ViGEmBus driver (github.com/nefarius/
// ViGEmBus, MIT), driven with its IOCTLs directly -- the same calls its client library makes, so
// no DLL ships with Big Top. Games and Steam see a wired Xbox 360 controller.

var (
	setupapi                      = syscall.NewLazyDLL("setupapi.dll")
	pSetupDiGetClassDevsW         = setupapi.NewProc("SetupDiGetClassDevsW")
	pSetupDiEnumDeviceInterfaces  = setupapi.NewProc("SetupDiEnumDeviceInterfaces")
	pSetupDiGetDeviceInterfaceDtl = setupapi.NewProc("SetupDiGetDeviceInterfaceDetailW")
	pSetupDiDestroyDeviceInfoList = setupapi.NewProc("SetupDiDestroyDeviceInfoList")
	pDeviceIoControl              = syscall.NewLazyDLL("kernel32.dll").NewProc("DeviceIoControl")
)

// GUID_DEVINTERFACE_BUSENUM_VIGEM {96E42B22-F5E9-42F8-B043-ED0F932F014F}
var vigemGUID = struct {
	D1     uint32
	D2, D3 uint16
	D4     [8]byte
}{0x96E42B22, 0xF5E9, 0x42F8, [8]byte{0xB0, 0x43, 0xED, 0x0F, 0x93, 0x2F, 0x01, 0x4F}}

// CTL_CODE(FILE_DEVICE_BUS_EXTENDER 0x2A, 0x801+n, METHOD_BUFFERED, FILE_WRITE_DATA)
func vigemIoctl(n uint32) uint32 { return 0x2A<<16 | 2<<14 | (0x801+n)<<2 }

var (
	ioctlPlugin    = vigemIoctl(0x000)
	ioctlUnplug    = vigemIoctl(0x001)
	ioctlCheckVer  = vigemIoctl(0x002)
	ioctlWaitReady = vigemIoctl(0x003)
	ioctlXusbSub   = vigemIoctl(0x201)
)

var errNoDriver = errors.New("the ViGEmBus driver isn't installed")

var vigem struct {
	sync.Mutex
	h syscall.Handle // the bus, opened once (0 = not yet)
}

func vigemIo(code uint32, in unsafe.Pointer, n uintptr) error {
	var got uint32
	r, _, err := pDeviceIoControl.Call(uintptr(vigem.h), uintptr(code), uintptr(in), n, 0, 0,
		uintptr(unsafe.Pointer(&got)), 0)
	if r == 0 {
		return err
	}
	return nil
}

// vigemOpen: the bus device (vigem held)
func vigemOpen() error {
	if vigem.h != 0 {
		return nil
	}
	set, _, _ := pSetupDiGetClassDevsW.Call(uintptr(unsafe.Pointer(&vigemGUID)), 0, 0, 0x12) // PRESENT|DEVICEINTERFACE
	if set == 0 || set == ^uintptr(0) {
		return errNoDriver
	}
	defer pSetupDiDestroyDeviceInfoList.Call(set)
	var did struct {
		Size  uint32
		Class [16]byte
		Flags uint32
		_     uintptr
	}
	did.Size = uint32(unsafe.Sizeof(did))
	for i := uintptr(0); ; i++ {
		if r, _, _ := pSetupDiEnumDeviceInterfaces.Call(set, 0, uintptr(unsafe.Pointer(&vigemGUID)), i, uintptr(unsafe.Pointer(&did))); r == 0 {
			return errNoDriver
		}
		var need uint32
		pSetupDiGetDeviceInterfaceDtl.Call(set, uintptr(unsafe.Pointer(&did)), 0, 0, uintptr(unsafe.Pointer(&need)), 0)
		if need < 8 {
			continue
		}
		buf := make([]byte, need)
		*(*uint32)(unsafe.Pointer(&buf[0])) = 8 // sizeof(SP_DEVICE_INTERFACE_DETAIL_DATA_W) on 64-bit
		if r, _, _ := pSetupDiGetDeviceInterfaceDtl.Call(set, uintptr(unsafe.Pointer(&did)), uintptr(unsafe.Pointer(&buf[0])),
			uintptr(need), 0, 0); r == 0 {
			continue
		}
		path := (*uint16)(unsafe.Pointer(&buf[4]))
		h, err := syscall.CreateFile(path, syscall.GENERIC_READ|syscall.GENERIC_WRITE,
			syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, 0, 0)
		if err != nil {
			continue
		}
		vigem.h = h
		ver := [2]uint32{8, 1} // VIGEM_CHECK_VERSION{Size, VIGEM_COMMON_VERSION}
		if err := vigemIo(ioctlCheckVer, unsafe.Pointer(&ver), 8); err != nil {
			syscall.CloseHandle(h)
			vigem.h = 0
			return errors.New("the ViGEmBus driver is a version Big Top can't use")
		}
		return nil
	}
}

// padPlug: a new virtual Xbox 360 pad, its serial number on the bus
func padPlug() (uint32, error) {
	vigem.Lock()
	defer vigem.Unlock()
	if err := vigemOpen(); err != nil {
		return 0, err
	}
	for serial := uint32(1); serial <= 16; serial++ {
		p := struct {
			Size, Serial uint32
			Type         int32
			Vid, Pid     uint16
		}{16, serial, 0 /* Xbox360Wired */, 0x045E, 0x028E}
		if vigemIo(ioctlPlugin, unsafe.Pointer(&p), 16) != nil {
			continue // that slot is taken
		}
		w := [2]uint32{8, serial}
		vigemIo(ioctlWaitReady, unsafe.Pointer(&w), 8) // (older drivers don't have it: fine)
		return serial, nil
	}
	return 0, errors.New("no free controller slot on the ViGEmBus driver")
}

func padUnplug(serial uint32) {
	vigem.Lock()
	defer vigem.Unlock()
	if vigem.h == 0 || serial == 0 {
		return
	}
	u := [2]uint32{8, serial}
	vigemIo(ioctlUnplug, unsafe.Pointer(&u), 8)
}

// padReport: XUSB_SUBMIT_REPORT -- buttons, triggers 0-255, sticks -32768..32767
func padReport(serial uint32, r PadState) error {
	vigem.Lock()
	defer vigem.Unlock()
	if vigem.h == 0 {
		return errNoDriver
	}
	x := struct {
		Size, Serial   uint32
		Buttons        uint16
		LT, RT         uint8
		LX, LY, RX, RY int16
	}{20, serial, r.Buttons, r.LT, r.RT, r.LX, r.LY, r.RX, r.RY}
	return vigemIo(ioctlXusbSub, unsafe.Pointer(&x), 20)
}

const padSupported = true
