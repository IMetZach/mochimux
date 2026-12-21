package vt

import (
	"fmt"
	"strings"
	"testing"
)

func TestHistoryLimitDropsOldest(t *testing.T) {
	t.Parallel()
	// A one-row screen scrolls every newline-terminated line into history.
	term := New(16, 1)
	term.SetHistoryLimit(1000)
	for i := 1; i <= 1200; i++ {
		term.Feed([]byte(fmt.Sprintf("L%04d\r\n", i)))
	}
	if term.HistoryLen() != 1000 {
		t.Fatalf("history = %d, want 1000", term.HistoryLen())
	}
	first, ok := term.HistoryLineAt(0)
	if !ok {
		t.Fatal("missing first history line")
	}
	if strings.Contains(first.Text(), "L0001") || first.Text() != "L0201" {
		t.Fatalf("oldest kept = %q, want L0201 (oldest 200 gone)", first.Text())
	}
	last, ok := term.HistoryLineAt(999)
	if !ok || last.Text() != "L1200" {
		t.Fatalf("newest = %q", last.Text())
	}
}

func TestHistoryLimitTrimsImmediately(t *testing.T) {
	t.Parallel()
	term := New(8, 1)
	for i := 1; i <= 20; i++ {
		term.Feed([]byte(fmt.Sprintf("N%02d\r\n", i)))
	}
	if term.HistoryLen() != 20 {
		t.Fatalf("history = %d", term.HistoryLen())
	}
	term.SetHistoryLimit(10)
	if term.HistoryLen() != 10 {
		t.Fatalf("trimmed = %d", term.HistoryLen())
	}
	first, _ := term.HistoryLineAt(0)
	if first.Text() != "N11" {
		t.Fatalf("oldest after trim = %q", first.Text())
	}
}

func TestAlternateScreenDoesNotGrowHistory(t *testing.T) {
	t.Parallel()
	term := New(8, 3)
	for i := 0; i < 8; i++ {
		term.Feed([]byte(fmt.Sprintf("P%d\r\n", i)))
	}
	n := term.HistoryLen()
	if n == 0 {
		t.Fatal("expected primary history")
	}
	term.Feed([]byte("\x1b[?1049h"))
	for i := 0; i < 30; i++ {
		term.Feed([]byte(fmt.Sprintf("A%d\r\n", i)))
	}
	if term.HistoryLen() != n {
		t.Fatalf("alt screen grew history %d -> %d", n, term.HistoryLen())
	}
	term.Feed([]byte("\x1b[?1049l"))
	if term.HistoryLen() != n {
		t.Fatalf("history changed after leaving alt: %d", term.HistoryLen())
	}
}

func TestSoftWrapRecorded(t *testing.T) {
	t.Parallel()
	term := New(4, 2)
	term.Feed([]byte("abcdefgh\r\n"))
	if term.HistoryLen() < 1 {
		t.Fatal("expected a wrapped line in history")
	}
	ln, ok := term.HistoryLineAt(0)
	if !ok {
		t.Fatal("missing line")
	}
	if !ln.Wrapped {
		t.Fatal("soft-wrapped line was stored as a hard break")
	}
	if ln.Text() != "abcd" {
		t.Fatalf("wrapped text = %q", ln.Text())
	}
}

func TestHistoryDoesNotReflowOnResize(t *testing.T) {
	t.Parallel()
	term := New(8, 1)
	term.Feed([]byte("ABCDEFGH\r\n"))
	term.Resize(4, 1)
	ln, ok := term.HistoryLineAt(0)
	if !ok {
		t.Fatal("missing history")
	}
	if len(ln.Cells) != 8 {
		t.Fatalf("history width = %d, want captured width 8", len(ln.Cells))
	}
}

func TestOSC52FromPane(t *testing.T) {
	t.Parallel()
	term := New(8, 2)
	term.Feed([]byte("\x1b]52;c;aGk=\x07"))
	got := term.TakeClipboard()
	if len(got) != 1 || got[0] != "hi" {
		t.Fatalf("clipboard = %#v", got)
	}
	term.Feed([]byte("\x1b]52;c;aGk=\x1b\\"))
	got = term.TakeClipboard()
	if len(got) != 1 || got[0] != "hi" {
		t.Fatalf("ST clipboard = %#v", got)
	}
	if term.TextRow(0) != "        " && strings.TrimSpace(term.TextRow(0)) != "" {
		t.Fatalf("OSC 52 leaked onto the screen: %q", term.TextRow(0))
	}
}

func TestBracketedPasteMode(t *testing.T) {
	t.Parallel()
	term := New(8, 2)
	if term.BracketedPaste() {
		t.Fatal("bracketed paste should start off")
	}
	term.Feed([]byte("\x1b[?2004h"))
	if !term.BracketedPaste() {
		t.Fatal("mode 2004 should enable bracketed paste")
	}
	term.Feed([]byte("\x1b[?2004l"))
	if term.BracketedPaste() {
		t.Fatal("mode 2004 reset should disable bracketed paste")
	}
}
