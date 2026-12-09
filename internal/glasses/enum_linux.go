package glasses

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// findDevices: the product IDs of VITURE devices on USB (vendor 0x35CA)
func findDevices() []int {
	var pids []int
	ds, _ := filepath.Glob("/sys/bus/usb/devices/*/idVendor")
	for _, vf := range ds {
		v, _ := os.ReadFile(vf)
		if strings.TrimSpace(string(v)) != "35ca" {
			continue
		}
		p, _ := os.ReadFile(filepath.Join(filepath.Dir(vf), "idProduct"))
		if n, err := strconv.ParseInt(strings.TrimSpace(string(p)), 16, 32); err == nil {
			pids = append(pids, int(n))
		}
	}
	return pids
}
