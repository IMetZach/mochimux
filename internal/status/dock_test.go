package status

import (
	"strings"
	"testing"
)

func TestSidebarWidthShrinkToFitAndCap(t *testing.T) {
	t.Parallel()
	short := []Window{{Index: 0, Name: "sh", Active: true}}
	got := SidebarWidth(short, Context{}, "", "", 24, 80)
	// "0:sh*" is 5 columns, plus two pads and a divider.
	if got != 8 {
		t.Fatalf("shrink-to-fit width = %d, want 8", got)
	}
	long := []Window{{Index: 0, Name: strings.Repeat("workspace", 6), Active: true}}
	capped := SidebarWidth(long, Context{}, "", "", 24, 80)
	if capped != 24 {
		t.Fatalf("capped width = %d, want 24", capped)
	}
	narrow := SidebarWidth(long, Context{}, "", "", 24, 10)
	if narrow >= 10 || narrow < 1 {
		t.Fatalf("narrow clamp = %d", narrow)
	}
}

func TestComposeWindowBarListsWindows(t *testing.T) {
	t.Parallel()
	row := ComposeWindowBar(40, []Window{
		{Index: 0, Name: "sh", Active: true},
		{Index: 1, Name: "vim"},
	}, Context{}, "", "")
	text := cellsText(row)
	if cellsWidth(row) != 40 {
		t.Fatalf("width %d", cellsWidth(row))
	}
	if !strings.Contains(text, "0:sh*") || !strings.Contains(text, "1:vim") {
		t.Fatalf("bar = %q", text)
	}
	if !activeMarked(row, "0:sh*") {
		t.Fatal("active window not marked")
	}
}

func TestComposeSidebarScrollAndHighlight(t *testing.T) {
	t.Parallel()
	windows := make([]Window, 8)
	for i := range windows {
		windows[i] = Window{Index: i, Name: "win"}
	}
	windows[6].Active = true
	side := ComposeSidebar(SidebarOpts{
		Width:   12,
		Height:  4,
		Side:    "left",
		Windows: windows,
	})
	if side.Width != 12 || side.Height != 4 {
		t.Fatalf("size %dx%d", side.Width, side.Height)
	}
	var seenActive bool
	var rows []string
	for y := 0; y < side.Height; y++ {
		var b strings.Builder
		for x := 0; x < side.Width; x++ {
			c := side.At(x, y)
			if c.Rune == 0 {
				continue
			}
			b.WriteRune(c.Rune)
			if c.Active {
				seenActive = true
			}
		}
		rows = append(rows, b.String())
	}
	joined := strings.Join(rows, "\n")
	if !strings.Contains(joined, "6:win*") {
		t.Fatalf("active window scrolled out of view:\n%s", joined)
	}
	if strings.Contains(joined, "0:win") {
		t.Fatalf("expected scroll past the first window:\n%s", joined)
	}
	if !seenActive {
		t.Fatal("active window not highlighted")
	}
	if side.At(side.Divider, 0).Rune != '│' {
		t.Fatalf("missing divider: %q", side.At(side.Divider, 0).Rune)
	}
}

func TestComposeSidebarTruncatesLongNames(t *testing.T) {
	t.Parallel()
	side := ComposeSidebar(SidebarOpts{
		Width:  10,
		Height: 2,
		Side:   "right",
		Windows: []Window{
			{Index: 0, Name: "very-long-window-name", Active: true},
		},
	})
	var b strings.Builder
	for x := 0; x < side.Width; x++ {
		c := side.At(x, 0)
		if c.Rune != 0 {
			b.WriteRune(c.Rune)
		}
	}
	text := b.String()
	if strings.Contains(text, "very-long-window-name") {
		t.Fatalf("long name was not truncated: %q", text)
	}
	if side.At(0, 0).Rune != '│' {
		t.Fatalf("right sidebar divider = %q", side.At(0, 0).Rune)
	}
}

func TestWindowsOnStatusAndChromeFlag(t *testing.T) {
	t.Parallel()
	if !WindowsOnStatus("bottom", "") || !WindowsOnStatus("top", "top") {
		t.Fatal("default dock should follow the status bar")
	}
	if WindowsOnStatus("bottom", "top") || WindowsOnStatus("bottom", "left") {
		t.Fatal("docked-away list should leave the status bar")
	}
	if ShowWindowChrome(false, "") {
		t.Fatal("disabled list should hide chrome")
	}
	if ShowWindowChrome(true, "x #{window_list}") {
		t.Fatal("#{window_list} should omit the separate list")
	}
}
