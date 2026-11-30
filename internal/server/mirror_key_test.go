package server

import "testing"

func TestMirrorKey(t *testing.T) {
	tok := newInputToken(0)
	if got := mirrorKey(tok + " 1 T hello world"); got != "BTKEYOK 1" {
		t.Fatalf("text: %q", got)
	}
	if got := mirrorKey(tok + " 1 T hello world"); got != "BTKEYOK 1" { // a repeat: answered, not typed
		t.Fatalf("repeat: %q", got)
	}
	if got := mirrorKey(tok + " 2 K enter"); got != "BTKEYOK 2" {
		t.Fatalf("key: %q", got)
	}
	if got := mirrorKey(tok + " 3 K f13"); got != "" {
		t.Fatalf("unknown key answered: %q", got)
	}
	if got := mirrorKey("nottoken 4 K enter"); got != "" {
		t.Fatalf("bad token answered: %q", got)
	}
}
