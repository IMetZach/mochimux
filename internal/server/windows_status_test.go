package server

import (
	"strings"
	"testing"

	"github.com/IMetZach/mochimux/internal/protocol"
)

func TestStatusWindowListRenameAndSwitch(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")
	cl := attachRaw(t, socket, "0", 80, 24)
	defer cl.close()

	mustOK(t, socket, "rename-window", "shell")
	frame := waitFrame(t, cl, func(row string) bool { return strings.Contains(row, "0:shell*") })
	if !strings.Contains(rowText(frame, 23), "[0]") {
		t.Fatalf("count missing: %q", rowText(frame, 23))
	}

	mustOK(t, socket, "new-window")
	mustOK(t, socket, "rename-window", "logs")
	frame = waitFrame(t, cl, func(row string) bool {
		return strings.Contains(row, "1:logs*") && strings.Contains(row, "0:shell-")
	})
	row := rowText(frame, 23)
	if !strings.Contains(row, "[0]") {
		t.Fatalf("status after new window = %q", row)
	}

	mustOK(t, socket, "previous-window")
	frame = waitFrame(t, cl, func(row string) bool {
		return strings.Contains(row, "0:shell*") && strings.Contains(row, "1:logs-")
	})
	if !windowLabelActive(frame, "0:shell*") {
		t.Fatalf("active window not highlighted: %q", rowText(frame, 23))
	}
}

func TestStatusWindowListNarrowClient(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")
	cl := attachRaw(t, socket, "0", 24, 10)
	defer cl.close()

	mustOK(t, socket, "rename-window", "shell")
	for i := 0; i < 6; i++ {
		mustOK(t, socket, "new-window")
		mustOK(t, socket, "rename-window", "workspace")
	}
	frame := waitFrame(t, cl, func(row string) bool {
		return strings.Contains(row, "[0]") && (strings.Contains(row, "workspace") || strings.Contains(row, ":"))
	})
	row := rowText(frame, frame.Rows-1)
	if len([]rune(row)) != 24 {
		t.Fatalf("narrow status width %d: %q", len([]rune(row)), row)
	}
	if !strings.Contains(row, "[0]") {
		t.Fatalf("clock/count missing: %q", row)
	}
}

func windowLabelActive(fr protocol.FrameFull, label string) bool {
	row := rowText(fr, fr.Rows-1)
	idx := strings.Index(row, label)
	if idx < 0 {
		return false
	}
	seen := 0
	for x := 0; x < fr.Cols; x++ {
		c := fr.Cells[(fr.Rows-1)*fr.Cols+x]
		if c.Width == 0 {
			continue
		}
		r := c.Rune
		if r == 0 {
			r = ' '
		}
		if seen == idx {
			bar := fr.Cells[(fr.Rows-1)*fr.Cols]
			return c.BG != bar.BG
		}
		seen += len(string(r))
	}
	return false
}
