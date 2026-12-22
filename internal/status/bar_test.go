package status

import (
	"strings"
	"testing"
	"time"
)

func TestComposeBarLayout(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 21, 9, 8, 0, 0, time.Local)
	row := ComposeBar(BarOpts{
		Width:             80,
		SessionID:         "alpha",
		ShowWindows:       true,
		Windows:           []Window{{Index: 0, Name: "sh", Active: true}, {Index: 1, Name: "vim"}},
		Time:              now,
		Hostname:          "testhost",
		NotifyText:        "Build: ok",
		NotificationCount: 2,
	})
	text := cellsText(row)
	if cellsWidth(row) != 80 {
		t.Fatalf("width %d", cellsWidth(row))
	}
	for _, want := range []string{"alpha", "0:sh*", "1:vim", "2026-12-21", "09:08", "testhost", "Build: ok", "[2]"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in %q", want, text)
		}
	}
	if !strings.HasPrefix(text, "alpha") {
		t.Fatalf("session ID not at left: %q", text)
	}
	if strings.Index(text, "Build: ok") < strings.Index(text, "testhost") {
		t.Fatalf("notify not on the right: %q", text)
	}
	if !activeMarked(row, "0:sh*") {
		t.Fatal("active window not marked")
	}
	if strings.Contains(text, "tokyo-night") {
		t.Fatalf("theme name displayed: %q", text)
	}
}

func TestComposeBarHidesWindowsWhenDisabled(t *testing.T) {
	t.Parallel()
	row := ComposeBar(BarOpts{
		Width:       60,
		SessionID:   "0",
		ShowWindows: false,
		Windows:     []Window{{Index: 0, Name: "sh", Active: true}},
		Time:        time.Date(2026, 12, 21, 9, 8, 0, 0, time.Local),
		Hostname:    "testhost",
	})
	if strings.Contains(cellsText(row), "0:sh") {
		t.Fatalf("window list drawn while disabled: %q", cellsText(row))
	}
}

func TestLookupPaletteDoesNotUseThemeNameAsLabel(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"tokyo-night", "tokyo-night-storm", "tokyo-night-light"} {
		p := LookupPalette(name)
		if p.Name != name {
			t.Fatalf("palette %q = %q", name, p.Name)
		}
		if p.BarBG == p.ActiveBG {
			t.Fatalf("%s active background matches bar", name)
		}
	}
}
