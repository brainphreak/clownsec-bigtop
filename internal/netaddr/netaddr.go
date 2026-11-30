// Package netaddr picks the addresses a 3DS can be given: this computer's home-network addresses,
// the one that leads to the internet first, without the virtual adapters that VPNs and virtual
// machines add (Hyper-V, WSL, Docker, VirtualBox, VMware, Tailscale, ...).
package netaddr

import (
	"net"
	"sort"
	"strings"
)

// virtual: an adapter a 3DS can't reach this computer through.
func virtual(name string) bool {
	n := strings.ToLower(name)
	for _, s := range []string{"vethernet", "hyper-v", "virtualbox", "vmware", "wsl", "docker", "tailscale",
		"zerotier", "hamachi", "loopback", "npcap", "vpn", "wireguard", "openvpn", "tap-windows", "radmin"} {
		if strings.Contains(n, s) {
			return true
		}
	}
	for _, p := range []string{"docker", "br-", "veth", "virbr", "vmnet", "vboxnet", "tailscale", "zt", "wg", "tun", "tap", "utun", "lo"} {
		if strings.HasPrefix(n, p) {
			return true
		}
	}
	return false
}

var cgnat = func() *net.IPNet { _, n, _ := net.ParseCIDR("100.64.0.0/10"); return n }() // Tailscale and the like

// outward: the address this computer uses to reach the internet (no packet is sent: a UDP
// "connection" only picks the route).
func outward() net.IP {
	c, err := net.Dial("udp4", "1.1.1.1:53")
	if err != nil {
		return nil
	}
	defer c.Close()
	if a, ok := c.LocalAddr().(*net.UDPAddr); ok {
		return a.IP
	}
	return nil
}

// Home lists this computer's home-network IPv4 addresses, the internet-facing one first. When
// nothing is left after the virtual adapters are set aside, they are listed after all.
func Home() []string {
	out := outward()
	type cand struct {
		ip   string
		rank int
	}
	var keep, rest []cand
	ifs, _ := net.Interfaces()
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.To4() == nil || n.IP.IsLoopback() || n.IP.IsLinkLocalUnicast() {
				continue
			}
			c := cand{ip: n.IP.String(), rank: 1}
			if out != nil && n.IP.Equal(out) {
				c.rank = 0
			}
			if virtual(ifc.Name) || cgnat.Contains(n.IP) {
				if c.rank == 0 { // the route out goes through it (a full-tunnel VPN): still list it
					keep = append(keep, c)
				} else {
					rest = append(rest, c)
				}
				continue
			}
			keep = append(keep, c)
		}
	}
	if len(keep) == 0 {
		keep = rest
	}
	sort.SliceStable(keep, func(i, j int) bool { return keep[i].rank < keep[j].rank })
	var ips []string
	for _, c := range keep {
		ips = append(ips, c.ip)
	}
	return ips
}
