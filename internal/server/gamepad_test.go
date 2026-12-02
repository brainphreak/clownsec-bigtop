package server

import "testing"

// a malformed or short packet is ignored; a bad token is ignored
func TestPadPacketFields(t *testing.T) {
	if r := padPacket("nosuchtoken 0 0 0 0 0 0 0"); r != "" {
		t.Fatalf("bad token answered %q", r)
	}
	if r := padPacket("x"); r != "" {
		t.Fatalf("short packet answered %q", r)
	}
}
