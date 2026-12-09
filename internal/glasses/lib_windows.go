//go:build windows

package glasses

import (
	"path/filepath"
	"syscall"
	"unsafe"
)

// the library's own folder searched first for what it loads (its helper libraries sit beside it)
const loadWithAlteredSearchPath = 0x00000008

var procLoadLibraryExW = syscall.NewLazyDLL("kernel32.dll").NewProc("LoadLibraryExW")

func openLibrary(path string) (uintptr, error) {
	p, err := syscall.UTF16PtrFromString(filepath.Clean(path))
	if err != nil {
		return 0, err
	}
	r, _, e := procLoadLibraryExW.Call(uintptr(unsafe.Pointer(p)), 0, loadWithAlteredSearchPath)
	if r == 0 {
		return 0, e
	}
	return r, nil
}
