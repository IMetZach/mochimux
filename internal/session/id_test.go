package session

import "testing"

func TestAllocatorNoReuse(t *testing.T) {
	t.Parallel()
	var a Allocator
	if got := a.Next(); got != 0 {
		t.Fatalf("first = %d, want 0", got)
	}
	if got := a.Next(); got != 1 {
		t.Fatalf("second = %d, want 1", got)
	}
	// Killing %0 does not rewind the allocator.
	if got := a.Next(); got != 2 {
		t.Fatalf("after kill = %d, want 2", got)
	}
}

func TestParseFormatPaneID(t *testing.T) {
	t.Parallel()
	ok := []struct {
		in string
		id PaneID
	}{
		{"%0", 0},
		{"%12", 12},
	}
	for _, tc := range ok {
		id, err := ParsePaneID(tc.in)
		if err != nil {
			t.Fatalf("ParsePaneID(%q): %v", tc.in, err)
		}
		if id != tc.id {
			t.Fatalf("ParsePaneID(%q) = %d, want %d", tc.in, id, tc.id)
		}
		if FormatPaneID(id) != tc.in {
			t.Fatalf("FormatPaneID(%d) = %q, want %q", id, FormatPaneID(id), tc.in)
		}
	}
	for _, bad := range []string{"%", "0", "%x", "%", "%%1", "%1a", ""} {
		if _, err := ParsePaneID(bad); err == nil {
			t.Fatalf("ParsePaneID(%q) succeeded", bad)
		}
	}
}

func TestParseTargetSubset(t *testing.T) {
	t.Parallel()
	cur, err := ParseTarget(":.")
	if err != nil || cur.HasPaneID || cur.Cycle != 0 {
		t.Fatalf(":. = %+v %v", cur, err)
	}
	cyc, err := ParseTarget(":.+")
	if err != nil || cyc.Cycle != 1 {
		t.Fatalf(":.+ = %+v %v", cyc, err)
	}
	p, err := ParseTarget("%3")
	if err != nil || !p.HasPaneID || p.PaneID != 3 {
		t.Fatalf("%%3 = %+v %v", p, err)
	}
	full, err := ParseTarget("work:1.%2")
	if err != nil || full.Session != "work" || !full.HasWindow || full.Window != 1 || !full.HasPaneID || full.PaneID != 2 {
		t.Fatalf("work:1.%%2 = %+v %v", full, err)
	}
}
