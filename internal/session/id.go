// Package session holds the multiplexer data model: sessions, windows,
// panes, tmux-style IDs, and target parsing. The server owns this state.
package session

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// PaneID is a server-global pane identifier. It is rendered as %0, %1, …
// IDs are never reused for the life of the server.
type PaneID uint32

// FormatPaneID renders id as %N with no padding.
func FormatPaneID(id PaneID) string {
	return "%" + strconv.FormatUint(uint64(id), 10)
}

// ParsePaneID accepts exactly % followed by one or more decimal digits.
func ParsePaneID(s string) (PaneID, error) {
	if len(s) < 2 || s[0] != '%' {
		return 0, fmt.Errorf("invalid pane id %q", s)
	}
	for _, r := range s[1:] {
		if !unicode.IsDigit(r) {
			return 0, fmt.Errorf("invalid pane id %q", s)
		}
	}
	n, err := strconv.ParseUint(s[1:], 10, 32)
	if err != nil {
		return 0, fmt.Errorf("invalid pane id %q", s)
	}
	return PaneID(n), nil
}

// Allocator issues server-global pane IDs starting at 0.
type Allocator struct {
	next uint32
}

// Next returns the next unused pane ID.
func (a *Allocator) Next() PaneID {
	id := PaneID(a.next)
	a.next++
	return id
}

// Peek is the ID that Next will return, used by tests.
func (a *Allocator) Peek() PaneID {
	return PaneID(a.next)
}

// Target is a documented subset of tmux target grammar.
//
//	%N                 pane id
//	:.   or empty      current pane
//	:.+                next pane in layout order
//	:.-                previous pane in layout order
//	session            named session
//	session:           named session, current window
//	session:N          window index
//	session:N.M        window index and pane index in layout order
//	:N                 current session, window index
type Target struct {
	Session    string
	HasSession bool
	Window     int
	HasWindow  bool
	Pane       string
	HasPane    bool
	PaneID     PaneID
	HasPaneID  bool
	Cycle      int // +1 or -1 for :.+ / :.-
}

// ParseTarget parses the Phase 02 target subset.
func ParseTarget(s string) (Target, error) {
	s = strings.TrimSpace(s)
	var t Target
	if s == "" || s == "." || s == ":." {
		return t, nil
	}
	if s == ":.+" || s == ".+" {
		t.Cycle = 1
		return t, nil
	}
	if s == ":.-" || s == ".-" {
		t.Cycle = -1
		return t, nil
	}
	if strings.HasPrefix(s, "%") {
		id, err := ParsePaneID(s)
		if err != nil {
			return Target{}, err
		}
		t.HasPaneID = true
		t.PaneID = id
		return t, nil
	}

	sessionPart, rest, hasColon := strings.Cut(s, ":")
	if hasColon {
		if sessionPart != "" {
			t.Session = sessionPart
			t.HasSession = true
		}
		if rest == "" || rest == "." {
			return t, nil
		}
		winPart, panePart, hasDot := strings.Cut(rest, ".")
		if winPart != "" && winPart != "." {
			n, err := strconv.Atoi(winPart)
			if err != nil || n < 0 {
				return Target{}, fmt.Errorf("invalid window index %q", winPart)
			}
			t.Window = n
			t.HasWindow = true
		}
		if hasDot && panePart != "" {
			if panePart == "+" {
				t.Cycle = 1
				return t, nil
			}
			if panePart == "-" {
				t.Cycle = -1
				return t, nil
			}
			if strings.HasPrefix(panePart, "%") {
				id, err := ParsePaneID(panePart)
				if err != nil {
					return Target{}, err
				}
				t.HasPaneID = true
				t.PaneID = id
				return t, nil
			}
			t.Pane = panePart
			t.HasPane = true
		}
		return t, nil
	}

	t.Session = s
	t.HasSession = true
	return t, nil
}
