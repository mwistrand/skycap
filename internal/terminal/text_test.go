package terminal

import "testing"

func TestTextPreservesWindowsLines(t *testing.T) {
	if got := Text("one\r\ntwo\rthree\x1b\n"); got != "one\ntwo�three�\n" {
		t.Fatalf("sanitized text = %q", got)
	}
}
