package session

import "testing"

func TestParseOSCTitle(t *testing.T) {
	t.Parallel()
	got, ok := ParseOSCTitle([]byte("\x1b]0;hello\x07more"))
	if !ok || got != "hello" {
		t.Fatalf("got %q ok=%v", got, ok)
	}
	got, ok = ParseOSCTitle([]byte("\x1b]2;vim\x1b\\"))
	if !ok || got != "vim" {
		t.Fatalf("st title %q ok=%v", got, ok)
	}
	if _, ok := ParseOSCTitle([]byte("plain")); ok {
		t.Fatal("plain text should not yield a title")
	}
}
