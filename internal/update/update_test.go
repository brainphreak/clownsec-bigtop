package update

import (
	"strings"
	"testing"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"261115.0900", "261114.0306", true},
		{"v261114.0400", "261114.0306", true},
		{"261114.0306", "261114.0306", false},
		{"261114.0305", "261114.0306", false},
		{"270101.0000", "261231.2359", true},
		{"261115.0900", "dev", false}, // a dev build never updates
		{"garbage", "261114.0306", false},
	}
	for _, c := range cases {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestPickAndOwnName(t *testing.T) {
	if !ownName.MatchString("ClownsecBigTop-261114.0306.exe") || !ownName.MatchString("clownsec-bigtop-261114.0306-macos-arm64") {
		t.Fatal("own names not recognised")
	}
	if ownName.MatchString("notes.txt") || ownName.MatchString("ClownsecBigTop.exe") {
		t.Fatal("a foreign file matched")
	}
	assets := []asset{{Name: "SHA256SUMS.txt"}, {Name: "ClownsecBigTop-261115.0900-windows.zip"},
		{Name: "ClownsecBigTop-261115.0900.exe"}, {Name: "clownsec-bigtop-261115.0900-macos-arm64"},
		{Name: "clownsec-bigtop-261115.0900-macos-intel"}, {Name: "clownsec-bigtop-261115.0900-linux-amd64"},
		{Name: "clownsec-bigtop-261115.0900-macos-arm64.command"}, {Name: "clownsec-bigtop-261115.0900-macos-intel.command"},
		{Name: "clownsec-bigtop-261115.0900-x86_64.AppImage"}}
	if a := pick(assets); a == nil {
		t.Fatal("no asset picked for this system")
	} else {
		t.Logf("this system takes %s", a.Name)
	}
}

// The release also carries the downloads under fixed names (build.sh). Neither this pick() nor
// any earlier one (they all required ownName, the version after the name) may take those.
func TestPickIgnoresFixedNames(t *testing.T) {
	fixed := []string{"ClownsecBigTop-windows.zip", "clownsec-bigtop-macos-arm64.zip",
		"clownsec-bigtop-macos-intel.zip", "clownsec-bigtop-x86_64.AppImage"}
	for _, n := range fixed {
		if ownName.MatchString(n) {
			t.Errorf("fixed name %s taken for a versioned build", n)
		}
		if !fixedName.MatchString(n) {
			t.Errorf("fixed name %s not recognised", n)
		}
	}
	// the fixed names first, so a pick that looked at them at all would take one
	var assets []asset
	for _, n := range fixed {
		assets = append(assets, asset{Name: n})
	}
	v := "261214.1200"
	for _, n := range []string{"SHA256SUMS.txt", "ClownsecBigTop-" + v + "-windows.zip", "ClownsecBigTop-" + v + ".exe",
		"clownsec-bigtop-" + v + "-macos-arm64", "clownsec-bigtop-" + v + "-macos-arm64.command", "clownsec-bigtop-" + v + "-macos-arm64.zip",
		"clownsec-bigtop-" + v + "-macos-intel", "clownsec-bigtop-" + v + "-macos-intel.command", "clownsec-bigtop-" + v + "-macos-intel.zip",
		"clownsec-bigtop-" + v + "-linux-amd64", "clownsec-bigtop-" + v + "-x86_64.AppImage"} {
		assets = append(assets, asset{Name: n})
	}
	a := pick(assets)
	if a == nil {
		t.Fatal("no asset picked for this system")
	}
	if !ownName.MatchString(a.Name) || !strings.Contains(a.Name, v) {
		t.Fatalf("picked %s, not a versioned build", a.Name)
	}
	// every system's suffixes, as pick() has them (and the first updater's single suffix per system)
	for _, suffixes := range [][]string{{".exe"}, {"-macos-arm64.command", "-macos-arm64"},
		{"-macos-intel.command", "-macos-intel"}, {"-x86_64.AppImage"}, {"-linux-amd64"}} {
		got := ""
		for _, suffix := range suffixes {
			for _, x := range assets {
				if strings.HasSuffix(strings.ToLower(x.Name), strings.ToLower(suffix)) && ownName.MatchString(x.Name) {
					got = x.Name
					break
				}
			}
			if got != "" {
				break
			}
		}
		if got == "" || !strings.Contains(got, v) || fixedName.MatchString(got) {
			t.Errorf("suffixes %v pick %q", suffixes, got)
		}
		if strings.HasSuffix(got, ".zip") {
			t.Errorf("suffixes %v pick a zip: %s", suffixes, got)
		}
	}
}
