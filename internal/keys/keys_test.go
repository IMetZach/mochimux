package keys

import (
	"testing"
	"time"
)

func TestParseRejectsBareCtrl(t *testing.T) {
	t.Parallel()
	if _, err := Parse("C-"); err == nil {
		t.Fatal("expected error for C-")
	}
}

func TestParseCanonicalNames(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"C-a":   "C-a",
		"c-A":   "C-a",
		"Left":  "Left",
		"left":  "Left",
		"%":     "%",
		"\"":    "\"",
		"F1":    "F1",
		"M-x":   "M-x",
		"Space": "Space",
	}
	for in, want := range cases {
		got, err := Parse(in)
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		if got.Name != want {
			t.Fatalf("%q: got %q want %q", in, got.Name, want)
		}
	}
}

func TestPrefixStateMachineTable(t *testing.T) {
	t.Parallel()

	binds := Table{
		"d":    "detach-client",
		"%":    "split-window -h",
		"\"":   "split-window -v",
		"Left": "select-pane -L",
	}
	now := time.Unix(0, 0)

	t.Run("prefix d detach", func(t *testing.T) {
		m := NewMachine(Key{Name: "C-a"}, binds)
		if res := m.Feed(Key{Name: "C-a"}, now); res.Action != ActionNone {
			t.Fatalf("prefix: %+v", res)
		}
		res := m.Feed(Key{Name: "d"}, now)
		if res.Action != ActionCommand || res.Command != "detach-client" {
			t.Fatalf("got %+v", res)
		}
	})

	t.Run("prefix percent split", func(t *testing.T) {
		m := NewMachine(Key{Name: "C-a"}, binds)
		m.Feed(Key{Name: "C-a"}, now)
		res := m.Feed(Key{Name: "%"}, now)
		if res.Action != ActionCommand || res.Command != "split-window -h" {
			t.Fatalf("got %+v", res)
		}
	})

	t.Run("double prefix literal", func(t *testing.T) {
		m := NewMachine(Key{Name: "C-a"}, binds)
		m.Feed(Key{Name: "C-a"}, now)
		res := m.Feed(Key{Name: "C-a"}, now)
		if res.Action != ActionLiteralPrefix {
			t.Fatalf("got %+v", res)
		}
	})

	t.Run("x without prefix is pane input", func(t *testing.T) {
		m := NewMachine(Key{Name: "C-a"}, binds)
		res := m.Feed(Key{Name: "x"}, now)
		if res.Action != ActionPane || res.Key.Name != "x" {
			t.Fatalf("got %+v", res)
		}
	})
}

func TestFeedBytesPrefixAndPane(t *testing.T) {
	t.Parallel()
	binds := Table{"d": "detach-client", "%": "split-window -h"}
	m := NewMachine(Key{Name: "C-a"}, binds)
	now := time.Unix(1, 0)

	results, pane, left := m.FeedBytes([]byte("x"), now)
	if len(results) != 0 || string(pane) != "x" || len(left) != 0 {
		t.Fatalf("pane x: results=%v pane=%q left=%q", results, pane, left)
	}

	results, pane, left = m.FeedBytes([]byte{0x01, 'd'}, now)
	if string(pane) != "" || len(left) != 0 {
		t.Fatalf("prefix d leftover pane=%q left=%q", pane, left)
	}
	if len(results) != 2 || results[1].Action != ActionCommand || results[1].Command != "detach-client" {
		t.Fatalf("prefix d results=%+v", results)
	}

	results, pane, left = m.FeedBytes([]byte{0x01, 0x01}, now)
	if len(results) != 2 || results[1].Action != ActionLiteralPrefix {
		t.Fatalf("double prefix results=%+v pane=%q left=%q", results, pane, left)
	}
}

func TestDecodeArrows(t *testing.T) {
	t.Parallel()
	k, n, inc := Decode([]byte("\x1b[D"))
	if inc || n != 3 || k.Name != "Left" {
		t.Fatalf("Left: %+v n=%d inc=%v", k, n, inc)
	}
}
