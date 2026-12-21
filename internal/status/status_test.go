package status

import (
	"strings"
	"testing"
	"time"

	"github.com/IMetZach/mochimux/internal/config"
)

func TestDefaultFormatContainsTimeAndZeroCount(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 21, 15, 4, 5, 0, time.Local)
	got := Expand(config.DefaultStatusFormat, Context{Time: now, NotificationCount: 0})
	if !strings.Contains(got, "15:04") {
		t.Fatalf("time missing: %q", got)
	}
	if !strings.Contains(got, "[0]") {
		t.Fatalf("count missing: %q", got)
	}
}

func TestUnknownTokenDoesNotCrash(t *testing.T) {
	t.Parallel()
	got := Expand("x#{nope}y#{session_name}z", Context{SessionName: "work"})
	if got != "xyworkz" {
		t.Fatalf("got %q", got)
	}
	got = Expand("keep #{unterminated", Context{})
	if got != "keep #{unterminated" {
		t.Fatalf("unterminated = %q", got)
	}
}

func TestFormatTokens(t *testing.T) {
	t.Parallel()
	got := Expand("#{session_name} #{window_index} #{window_name} #{window_flags} #{pane_id} #{notification_count}", Context{
		SessionName:       "0",
		WindowIndex:       2,
		WindowName:        "vim",
		WindowFlags:       "*",
		PaneID:            "%3",
		NotificationCount: 4,
	})
	if got != "0 2 vim * %3 4" {
		t.Fatalf("got %q", got)
	}
}

func TestWindowListToken(t *testing.T) {
	t.Parallel()
	got := Expand("#{window_list}", Context{
		Windows: []Window{
			{Index: 0, Name: "sh", Last: true},
			{Index: 1, Name: "vim", Active: true},
		},
	})
	if got != "0:sh- 1:vim*" {
		t.Fatalf("got %q", got)
	}
}

func TestRightAlignLastChar(t *testing.T) {
	t.Parallel()
	row := Place("15:04  [0]", 80, "right")
	if len(row) != 80 {
		t.Fatalf("len %d", len(row))
	}
	last := LastInk(row)
	if last != 78 && last != 79 {
		t.Fatalf("last ink at %d, want 78 or 79; row=%q", last, string(row))
	}
}

func TestChangingFormatChangesText(t *testing.T) {
	t.Parallel()
	ctx := Context{SessionName: "alpha", PaneID: "%0"}
	a := Expand(config.DefaultStatusFormat, ctx)
	b := Expand("#{session_name} #{pane_id}", ctx)
	if a == b {
		t.Fatal("format change had no effect")
	}
	if b != "alpha %0" {
		t.Fatalf("got %q", b)
	}
}
