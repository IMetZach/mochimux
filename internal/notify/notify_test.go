package notify

import (
	"strings"
	"testing"
	"time"
)

func TestParseJSONAndPlainText(t *testing.T) {
	t.Parallel()
	msgs, err := ParsePayload([]byte(`{"title":"Build","body":"ok"}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].Title != "Build" || msgs[0].Body != "ok" {
		t.Fatalf("json = %+v", msgs)
	}

	msgs, err = ParsePayload([]byte("hello\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].Title != "" || msgs[0].Body != "hello" {
		t.Fatalf("plain = %+v", msgs)
	}

	msgs, err = ParsePayload([]byte("{\"title\":\"A\",\"body\":\"1\"}\nworld\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || msgs[0].Title != "A" || msgs[1].Body != "world" {
		t.Fatalf("ndjson = %+v", msgs)
	}
}

func TestParseRejectsEmptyAndOversize(t *testing.T) {
	t.Parallel()
	if _, err := ParsePayload(nil); err != ErrEmpty {
		t.Fatalf("nil: %v", err)
	}
	if _, err := ParsePayload([]byte("  \n")); err != ErrEmpty {
		t.Fatalf("blank: %v", err)
	}
	if _, err := ParsePayload([]byte(`{"title":"","body":""}`)); err != ErrEmpty {
		t.Fatalf("empty json: %v", err)
	}
	big := make([]byte, MaxPayload+1)
	for i := range big {
		big[i] = 'a'
	}
	if _, err := ParsePayload(big); err != ErrTooLarge {
		t.Fatalf("oversize: %v", err)
	}
}

func TestQueueFIFODropOldestAndCount(t *testing.T) {
	t.Parallel()
	q := NewQueue(2)
	q.Push(Notification{Title: "a", Body: "1"})
	q.Push(Notification{Title: "b", Body: "2"})
	if q.Len() != 2 {
		t.Fatalf("len = %d", q.Len())
	}
	_, dropped := q.Push(Notification{Title: "c", Body: "3"})
	if !dropped {
		t.Fatal("expected drop")
	}
	if q.Len() != 2 {
		t.Fatalf("len after drop = %d", q.Len())
	}
	items := q.Items()
	if items[0].Title != "b" || items[1].Title != "c" {
		t.Fatalf("items = %+v", items)
	}
	first, ok := q.Peek()
	if !ok || first.Title != "b" {
		t.Fatalf("peek = %+v", first)
	}
}

func TestRegionWidthMath(t *testing.T) {
	t.Parallel()
	if got := RegionWidth("small", 80); got != 20 {
		t.Fatalf("small = %d", got)
	}
	if got := RegionWidth("medium", 80); got != 24 {
		t.Fatalf("medium = %d", got)
	}
	if got := RegionWidth("large", 80); got != 40 {
		t.Fatalf("large = %d", got)
	}
}

func TestExpandFormatAndWindow(t *testing.T) {
	t.Parallel()
	got := ExpandFormat("", "Build", "ok")
	if got != "Build: ok" {
		t.Fatalf("format = %q", got)
	}
	if Window("short", 10, 3) != "short" {
		t.Fatal("fitting text should not scroll")
	}
	long := "abcdefghijklmnopqrstuvwxyz"
	vis := Window(long, 5, 0)
	if vis != "abcde" {
		t.Fatalf("offset 0 = %q", vis)
	}
	vis = Window(long, 5, 2)
	if vis != "cdefg" {
		t.Fatalf("offset 2 = %q", vis)
	}
}

func TestPlaybackExpiresAfterDurationWithFakeClock(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	var p Playback
	p.Start(1, start)
	if p.Expired(start.Add(5*time.Second-time.Nanosecond), 5*time.Second) {
		t.Fatal("expired too early")
	}
	if !p.Expired(start.Add(5*time.Second), 5*time.Second) {
		t.Fatal("should expire at 5s")
	}
	if p.Offset(start.Add(400*time.Millisecond)) != 2 {
		t.Fatalf("offset = %d", p.Offset(start.Add(400*time.Millisecond)))
	}
}

func TestFormatListOldestFirst(t *testing.T) {
	t.Parallel()
	text := FormatList([]Notification{
		{ID: 1, Title: "A", Body: "1"},
		{ID: 2, Body: "plain"},
	}, "")
	if !strings.Contains(text, "A: 1") || !strings.Contains(text, ": plain") {
		t.Fatalf("list = %q", text)
	}
	if FormatList(nil, "") != "(no notifications)" {
		t.Fatal("empty list")
	}
}
