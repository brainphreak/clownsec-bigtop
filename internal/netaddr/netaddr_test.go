package netaddr

import "testing"

func TestVirtual(t *testing.T) {
	for name, want := range map[string]bool{
		"Ethernet": false, "Wi-Fi": false, "en0": false, "eth0": false, "wlan0": false, "Ethernet 2": false,
		"vEthernet (WSL)": true, "vEthernet (Default Switch)": true, "VirtualBox Host-Only Network": true,
		"VMware Network Adapter VMnet8": true, "Tailscale": true, "tailscale0": true, "docker0": true,
		"br-1a2b": true, "virbr0": true, "ZeroTier One [abc]": true, "utun3": true, "lo0": true,
	} {
		if virtual(name) != want {
			t.Errorf("virtual(%q) = %v", name, !want)
		}
	}
	if len(Home()) == 0 {
		t.Log("no home address on this machine (offline?)")
	}
}
