// Package paneenv builds the environment block injected into every pane.
//
// The six v1 variables are applied after the inherited environment so a
// nested shell cannot see stale MOCHIMUX_* IDs from an outer multiplexer.
// MOCHIMUX_PANE_PID may be 0 at construction time: the pty starter replaces
// that placeholder with the child PID before the pane command runs.
package paneenv

import (
	"path/filepath"
	"strconv"
	"strings"
)

// PaneIDs are the identifiers a newly spawned pane must see.
type PaneIDs struct {
	Session string
	Window  string
	Pane    string
	// PID is the pane child. Zero means the starter will fill it at exec.
	PID int
}

var paneKeys = map[string]bool{
	"MOCHIMUX":               true,
	"MOCHIMUX_SESSION":       true,
	"MOCHIMUX_WINDOW":        true,
	"MOCHIMUX_PANE":          true,
	"MOCHIMUX_PANE_PID":      true,
	"MOCHIMUX_NOTIFY_SOCKET": true,
}

// PaneEnviron copies base, drops any inherited v1 pane variables, and appends
// the current values. notifySocket is made absolute when possible.
func PaneEnviron(base []string, ids PaneIDs, notifySocket string) []string {
	out := make([]string, 0, len(base)+6)
	for _, e := range base {
		key, _, _ := strings.Cut(e, "=")
		if paneKeys[key] {
			continue
		}
		out = append(out, e)
	}
	socket := notifySocket
	if socket != "" && !filepath.IsAbs(socket) {
		if abs, err := filepath.Abs(socket); err == nil {
			socket = abs
		}
	}
	out = append(out,
		"MOCHIMUX=1",
		"MOCHIMUX_SESSION="+ids.Session,
		"MOCHIMUX_WINDOW="+ids.Window,
		"MOCHIMUX_PANE="+ids.Pane,
		"MOCHIMUX_PANE_PID="+strconv.Itoa(ids.PID),
		"MOCHIMUX_NOTIFY_SOCKET="+socket,
	)
	return out
}

// NeedsPanePID reports whether env still carries the spawn placeholder.
func NeedsPanePID(env []string) bool {
	for _, e := range env {
		if e == "MOCHIMUX_PANE_PID=0" || e == "MOCHIMUX_PANE_PID=" {
			return true
		}
	}
	return false
}
