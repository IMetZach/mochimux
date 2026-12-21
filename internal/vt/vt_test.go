package vt

import (
	"testing"

	"github.com/IMetZach/daifuku"
)

func TestHelloCRLF(t *testing.T) {
	t.Parallel()
	term := New(20, 4)
	term.Feed([]byte("hello\r\n"))
	row0 := term.TextRow(0)
	if row0[:5] != "hello" {
		t.Fatalf("row0 = %q", row0)
	}
	_, y, _ := term.Cursor()
	if y != 1 {
		t.Fatalf("cursor y = %d, want 1", y)
	}
}

func TestSGRRed(t *testing.T) {
	t.Parallel()
	term := New(10, 2)
	term.Feed([]byte("\x1b[31mR\x1b[0m"))
	c := term.Cell(0, 0)
	if c.Rune != 'R' {
		t.Fatalf("rune %q", c.Rune)
	}
	if c.Style.FG != daifuku.Indexed(daifuku.Red) {
		t.Fatalf("fg = %+v", c.Style.FG)
	}
	term.Feed([]byte("N"))
	n := term.Cell(1, 0)
	if n.Style.FG.Kind != daifuku.ColorDefault {
		t.Fatalf("reset fg = %+v", n.Style.FG)
	}
}

func TestCursorHome(t *testing.T) {
	t.Parallel()
	term := New(10, 4)
	term.Feed([]byte("abcd\x1b[H"))
	x, y, vis := term.Cursor()
	if x != 0 || y != 0 || !vis {
		t.Fatalf("cursor %d,%d vis=%v", x, y, vis)
	}
	term.Feed([]byte("Z"))
	if term.Cell(0, 0).Rune != 'Z' {
		t.Fatalf("home write %q", term.Cell(0, 0).Rune)
	}
}

func TestAlternateScreenEnterLeave(t *testing.T) {
	t.Parallel()
	term := New(10, 3)
	term.Feed([]byte("primary"))
	term.Feed([]byte("\x1b[?1049h"))
	if term.TextRow(0)[:7] == "primary" {
		t.Fatal("alt screen still shows primary")
	}
	term.Feed([]byte("ALT"))
	if term.TextRow(0)[:3] != "ALT" {
		t.Fatalf("alt = %q", term.TextRow(0))
	}
	term.Feed([]byte("\x1b[?1049l"))
	if term.TextRow(0)[:7] != "primary" {
		t.Fatalf("primary restored = %q", term.TextRow(0))
	}
}

func TestWideCJKTwoColumns(t *testing.T) {
	t.Parallel()
	term := New(10, 2)
	term.Feed([]byte("あ"))
	c0 := term.Cell(0, 0)
	c1 := term.Cell(1, 0)
	if c0.Rune != 'あ' || c0.Width != 2 {
		t.Fatalf("primary %+v", c0)
	}
	if c1.Width != 0 {
		t.Fatalf("continuation %+v", c1)
	}
	x, _, _ := term.Cursor()
	if x != 2 {
		t.Fatalf("cursor x = %d, want 2", x)
	}
}

func TestOSCTitle(t *testing.T) {
	t.Parallel()
	term := New(8, 2)
	term.Feed([]byte("\x1b]0;hello\x07"))
	if term.Title() != "hello" {
		t.Fatalf("title %q", term.Title())
	}
	term.Feed([]byte("\x1b]2;vim\x1b\\"))
	if term.Title() != "vim" {
		t.Fatalf("st title %q", term.Title())
	}
}

func TestGraphicsStripped(t *testing.T) {
	t.Parallel()
	term := New(10, 2)
	term.Feed([]byte("A\x1bPq#0;2;0;0;0\x1b\\B"))
	if term.Cell(0, 0).Rune != 'A' || term.Cell(1, 0).Rune != 'B' {
		t.Fatalf("sixel leaked: %q %q", term.Cell(0, 0).Rune, term.Cell(1, 0).Rune)
	}
	term.Feed([]byte("\x1b_Gf=100;AAAA\x1b\\C"))
	if term.Cell(2, 0).Rune != 'C' {
		t.Fatalf("kitty leaked, cell2=%q", term.Cell(2, 0).Rune)
	}
}

func TestSplitUTF8(t *testing.T) {
	t.Parallel()
	term := New(8, 2)
	raw := []byte("あ")
	term.Feed(raw[:1])
	term.Feed(raw[1:])
	if term.Cell(0, 0).Rune != 'あ' {
		t.Fatalf("split utf8 %+v", term.Cell(0, 0))
	}
}
