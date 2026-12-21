package status

import (
	"strings"
	"testing"

	"github.com/IMetZach/daifuku"
)

func TestFormatWindowFlags(t *testing.T) {
	t.Parallel()
	ctx := Context{}
	if got := FormatWindow(Window{Index: 0, Name: "sh", Active: true}, ctx, "", ""); got != "0:sh*" {
		t.Fatalf("active = %q", got)
	}
	if got := FormatWindow(Window{Index: 1, Name: "vim", Last: true}, ctx, "", ""); got != "1:vim-" {
		t.Fatalf("last = %q", got)
	}
	if got := FormatWindow(Window{Index: 2, Name: "top"}, ctx, "", ""); got != "2:top" {
		t.Fatalf("idle = %q", got)
	}
}

func TestComposeSingleWindow(t *testing.T) {
	t.Parallel()
	row := Compose(ComposeOpts{
		Width:       40,
		Text:        "15:04  [0]",
		Align:       "right",
		ShowWindows: true,
		Windows:     []Window{{Index: 0, Name: "sh", Active: true}},
	})
	text := cellsText(row)
	if !strings.HasPrefix(strings.TrimRight(text, " "), "0:sh*") && !strings.Contains(text, "0:sh*") {
		t.Fatalf("row = %q", text)
	}
	if !strings.Contains(text, "15:04") || !strings.Contains(text, "[0]") {
		t.Fatalf("status missing: %q", text)
	}
	if !activeMarked(row, "0:sh*") {
		t.Fatalf("active window not highlighted: %q", text)
	}
	if cellsWidth(row) != 40 {
		t.Fatalf("width %d", cellsWidth(row))
	}
}

func TestComposeMultipleWindows(t *testing.T) {
	t.Parallel()
	row := Compose(ComposeOpts{
		Width:       60,
		Text:        "15:04  [0]",
		Align:       "right",
		ShowWindows: true,
		Windows: []Window{
			{Index: 0, Name: "sh", Last: true},
			{Index: 1, Name: "vim", Active: true},
			{Index: 2, Name: "top"},
		},
	})
	text := cellsText(row)
	for _, want := range []string{"0:sh-", "1:vim*", "2:top", "[0]"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in %q", want, text)
		}
	}
	if !activeMarked(row, "1:vim*") {
		t.Fatal("current window not highlighted")
	}
	if activeMarked(row, "0:sh-") {
		t.Fatal("inactive window highlighted")
	}
}

func TestComposeNarrowWindowsAroundActive(t *testing.T) {
	t.Parallel()
	windows := make([]Window, 12)
	for i := range windows {
		windows[i] = Window{Index: i, Name: "win"}
	}
	windows[8].Active = true
	row := Compose(ComposeOpts{
		Width:       28,
		Text:        "15:04  [0]",
		Align:       "right",
		ShowWindows: true,
		Windows:     windows,
	})
	text := cellsText(row)
	if cellsWidth(row) != 28 {
		t.Fatalf("overflow width %d text %q", cellsWidth(row), text)
	}
	if !strings.Contains(text, "8:win*") {
		t.Fatalf("active window missing: %q", text)
	}
	if !strings.Contains(text, "<") && !strings.Contains(text, ">") {
		t.Fatalf("expected overflow markers: %q", text)
	}
	if strings.Contains(text, "0:win") && strings.Contains(text, "11:win") {
		t.Fatalf("narrow row showed every window: %q", text)
	}
	if !strings.Contains(text, "[0]") {
		t.Fatalf("clock clobbered: %q", text)
	}
}

func TestComposeNeverExceedsWidth(t *testing.T) {
	t.Parallel()
	windows := []Window{
		{Index: 0, Name: "alpha", Last: true},
		{Index: 1, Name: "窗口", Active: true},
		{Index: 2, Name: "bravo"},
	}
	for _, width := range []int{1, 2, 5, 8, 12, 20, 40} {
		row := Compose(ComposeOpts{
			Width:       width,
			Text:        "15:04  [0]",
			Align:       "right",
			ShowWindows: true,
			Windows:     windows,
		})
		if cellsWidth(row) != width {
			t.Fatalf("width %d produced %d", width, cellsWidth(row))
		}
		if daifuku.StringWidth(cellsText(row)) > width {
			t.Fatalf("text wider than %d: %q", width, cellsText(row))
		}
	}
}

func TestComposeLeavesNotificationInset(t *testing.T) {
	t.Parallel()
	row := Compose(ComposeOpts{
		Width:       50,
		Text:        "15:04  [1]",
		Align:       "right",
		LeftInset:   12,
		ShowWindows: true,
		Windows: []Window{
			{Index: 0, Name: "sh", Active: true},
			{Index: 1, Name: "vim"},
		},
	})
	text := cellsText(row)
	prefix := string([]rune(text)[:12])
	if strings.Contains(prefix, "0:sh") {
		t.Fatalf("window list invaded notify inset: %q", text)
	}
	if !strings.Contains(text, "0:sh*") {
		t.Fatalf("window list missing: %q", text)
	}
	if !strings.Contains(text, "[1]") {
		t.Fatalf("count missing: %q", text)
	}
}

func TestComposeHiddenWhenDisabled(t *testing.T) {
	t.Parallel()
	row := Compose(ComposeOpts{
		Width:       40,
		Text:        "15:04  [0]",
		Align:       "right",
		ShowWindows: false,
		Windows:     []Window{{Index: 0, Name: "sh", Active: true}},
	})
	if strings.Contains(cellsText(row), "0:sh") {
		t.Fatalf("list drawn while disabled: %q", cellsText(row))
	}
}

func cellsText(row []Cell) string {
	var b strings.Builder
	for _, c := range row {
		if c.Rune == 0 {
			continue
		}
		b.WriteRune(c.Rune)
	}
	return b.String()
}

func cellsWidth(row []Cell) int {
	return len(row)
}

func activeMarked(row []Cell, label string) bool {
	text := cellsText(row)
	idx := strings.Index(text, label)
	if idx < 0 {
		return false
	}
	col := 0
	seen := 0
	for col < len(row) && seen < idx {
		if row[col].Rune != 0 {
			seen += len(string(row[col].Rune))
		}
		col++
	}
	if col >= len(row) {
		return false
	}
	return row[col].Active
}
