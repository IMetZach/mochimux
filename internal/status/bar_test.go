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
	if strings.Index(text, "0:sh*") < strings.Index(text, "alpha") {
		t.Fatalf("window list is not after the session ID: %q", text)
	}
	if strings.Index(text, "Build: ok") < strings.Index(text, "testhost") {
		t.Fatalf("notify not in the status section: %q", text)
	}
	if strings.Index(text, "2026-12-21") < strings.Index(text, "1:vim") {
		t.Fatalf("status section is not on the right: %q", text)
	}
	if !activeMarked(row, "0:sh*") {
		t.Fatal("active window not marked")
	}
	if activeMarked(row, "1:vim") {
		t.Fatal("inactive window marked")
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

func TestComposeBarNarrowKeepsActiveWindow(t *testing.T) {
	t.Parallel()
	windows := make([]Window, 12)
	for i := range windows {
		windows[i] = Window{Index: i, Name: "win"}
	}
	windows[8].Active = true
	row := ComposeBar(BarOpts{
		Width:             28,
		SessionID:         "0",
		ShowWindows:       true,
		Windows:           windows,
		Time:              time.Date(2026, 12, 21, 9, 8, 0, 0, time.Local),
		Hostname:          "testhost",
		NotificationCount: 0,
	})
	text := cellsText(row)
	if cellsWidth(row) != 28 {
		t.Fatalf("overflow width %d text %q", cellsWidth(row), text)
	}
	if !strings.Contains(text, "8:win*") {
		t.Fatalf("active window missing: %q", text)
	}
	if strings.Contains(text, "0:win") && strings.Contains(text, "11:win") {
		t.Fatalf("narrow row showed every window: %q", text)
	}
	if !strings.Contains(text, "[0]") {
		t.Fatalf("status count missing: %q", text)
	}
	if !activeMarked(row, "8:win*") {
		t.Fatal("active window not marked on narrow bar")
	}
}

func TestComposeBarTruncatesLongHostname(t *testing.T) {
	t.Parallel()
	host := "sjc20-bb710_726b6e3a-6405-4372-8f05-c88d6f9c9f49-CE73250A4CBD.local"
	row := ComposeBar(BarOpts{
		Width:             80,
		SessionID:         "0",
		ShowWindows:       true,
		Windows:           []Window{{Index: 0, Name: "sh", Active: true}},
		Time:              time.Date(2026, 12, 22, 7, 18, 0, 0, time.Local),
		Hostname:          host,
		NotificationCount: 0,
	})
	text := cellsText(row)
	if cellsWidth(row) != 80 {
		t.Fatalf("width %d", cellsWidth(row))
	}
	if strings.Contains(text, host) {
		t.Fatalf("full long hostname should not fit: %q", text)
	}
	if !strings.Contains(text, "sjc20-") {
		t.Fatalf("truncated hostname missing: %q", text)
	}
	if !strings.Contains(text, "[0]") || !strings.Contains(text, "0:sh*") {
		t.Fatalf("bar lost required pieces: %q", text)
	}
}

func TestComposeBarLongHostnameKeepsWindowList(t *testing.T) {
	t.Parallel()
	host := "sjc22-be106-1ae9105f-8bcc-4a6f-a6ab-74794a8747e9-6E"
	row := ComposeBar(BarOpts{
		Width:             80,
		ShowWindows:       true,
		Windows:           []Window{{Index: 0, Name: "sh", Active: true}, {Index: 1, Name: "vim"}},
		Time:              time.Date(2026, 12, 21, 9, 8, 0, 0, time.Local),
		Hostname:          host,
		NotifyText:        "Build: ok",
		NotifyWidth:       24,
		NotificationCount: 1,
	})
	text := cellsText(row)
	if cellsWidth(row) != 80 {
		t.Fatalf("width %d", cellsWidth(row))
	}
	if !strings.Contains(text, "0:sh*") || !strings.Contains(text, "1:vim") {
		t.Fatalf("window list lost beside long hostname: %q", text)
	}
	if !strings.Contains(text, "Build: ok") || !strings.Contains(text, "[1]") {
		t.Fatalf("status section missing: %q", text)
	}
	if !strings.Contains(text, "sjc22-") {
		t.Fatalf("clipped hostname missing: %q", text)
	}
	if strings.Contains(text, host) {
		t.Fatalf("full long hostname should not fit: %q", text)
	}
}

func TestComposeBarNotificationsStayInStatusSection(t *testing.T) {
	t.Parallel()
	row := ComposeBar(BarOpts{
		Width:             80,
		SessionID:         "work",
		ShowWindows:       true,
		Windows:           []Window{{Index: 0, Name: "sh", Active: true}, {Index: 1, Name: "vim"}},
		Time:              time.Date(2026, 12, 21, 9, 8, 0, 0, time.Local),
		Hostname:          "testhost",
		NotifyText:        "Build: ok",
		NotifyWidth:       24,
		NotificationCount: 1,
	})
	text := cellsText(row)
	if !strings.Contains(text, "Build: ok") {
		t.Fatalf("notification missing: %q", text)
	}
	if strings.Index(text, "Build: ok") < strings.Index(text, "0:sh*") {
		t.Fatalf("notification invaded the window list: %q", text)
	}
	if strings.HasPrefix(strings.TrimSpace(text), "Build: ok") {
		t.Fatalf("notification still drawn as a left region: %q", text)
	}
	if !strings.Contains(text, "[1]") {
		t.Fatalf("count missing: %q", text)
	}
}

func TestLayoutBarUsesWindowItems(t *testing.T) {
	t.Parallel()
	layout := LayoutBar(BarOpts{
		Width:       80,
		SessionID:   "alpha",
		ShowWindows: true,
		Windows:     []Window{{Index: 0, Name: "sh", Active: true}, {Index: 1, Name: "vim"}},
		Time:        time.Date(2026, 12, 21, 9, 8, 0, 0, time.Local),
		Hostname:    "testhost",
	})
	if layout.Left != "alpha" {
		t.Fatalf("left = %q", layout.Left)
	}
	if len(layout.Items) != 2 || layout.Items[0].Label != "0:sh*" || layout.Items[1].Label != "1:vim" {
		t.Fatalf("items = %+v", layout.Items)
	}
	if layout.Active != 0 {
		t.Fatalf("active = %d", layout.Active)
	}
	if !strings.Contains(layout.Right, "testhost") || !strings.Contains(layout.Right, "[0]") {
		t.Fatalf("right = %q", layout.Right)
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
