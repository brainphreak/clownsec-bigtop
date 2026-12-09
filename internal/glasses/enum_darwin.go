package glasses

import (
	"os/exec"
	"regexp"
	"strconv"
)

// findDevices: the product IDs of VITURE devices on USB (vendor 0x35CA), from the I/O registry
func findDevices() []int {
	out, err := exec.Command("/usr/sbin/ioreg", "-r", "-c", "IOUSBHostDevice", "-l", "-w0").Output()
	if err != nil {
		return nil
	}
	return parseIoreg(out)
}

var ioregDev = regexp.MustCompile(`(?s)"idProduct" = (\d+).*?"idVendor" = (\d+)|"idVendor" = (\d+).*?"idProduct" = (\d+)`)

// each device's properties are one block ("+-o Name@..."); a block's own idVendor and idProduct
func parseIoreg(out []byte) []int {
	var pids []int
	for _, blk := range regexp.MustCompile(`\+-o `).Split(string(out), -1) {
		m := ioregDev.FindStringSubmatch(blk)
		if m == nil {
			continue
		}
		pid, vid := m[1], m[2]
		if m[3] != "" {
			vid, pid = m[3], m[4]
		}
		v, _ := strconv.Atoi(vid)
		p, _ := strconv.Atoi(pid)
		if v == 0x35CA && !contains(pids, p) {
			pids = append(pids, p)
		}
	}
	return pids
}

func contains(a []int, v int) bool {
	for _, x := range a {
		if x == v {
			return true
		}
	}
	return false
}
