package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/IMetZach/mochimux/internal/config"
	"github.com/IMetZach/mochimux/internal/protocol"
	"github.com/IMetZach/mochimux/internal/status"
)

func TestStatusPositionTopPlacesBarOnFirstRow(t *testing.T) {
	cfg := loadGlobalConfig(t, `status_position = "top"`)
	socket, _ := startTestServerCfg(t, cfg, nil)
	mustOK(t, socket, "new-session", "work")
	cl := attachRaw(t, socket, "work", 80, 24)
	defer cl.close()

	frame := waitFrameAt(t, cl, 0, func(row string) bool {
		return strings.Contains(row, "work") && strings.Contains(row, "[0]")
	})
	top := rowText(frame, 0)
	if !strings.Contains(top, "work") {
		t.Fatalf("top status missing session ID: %q", top)
	}
	if strings.Contains(rowText(frame, 23), "[0]") {
		t.Fatalf("status still on bottom: %q", rowText(frame, 23))
	}
	layout := mustOK(t, socket, "list-layout")
	if !strings.Contains(layout.Text, "content 80x23") {
		t.Fatalf("layout = %s", layout.Text)
	}
	if !strings.Contains(layout.Text, "%0 0,1 ") {
		t.Fatalf("top status should offset pane to y=1: %s", layout.Text)
	}
}

func TestThemedStatusBarOnAttach(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")
	cl := attachRaw(t, socket, "0", 80, 24)
	defer cl.close()

	host := status.Hostname()
	frame := waitFrame(t, cl, func(row string) bool {
		return strings.Contains(row, "[0]") && strings.Contains(row, "0:sh")
	})
	row := rowText(frame, 23)
	if !strings.HasPrefix(strings.TrimLeft(row, " "), "0") {
		t.Fatalf("session ID missing: %q", row)
	}
	if !hostVisible(row, host) {
		t.Fatalf("hostname missing: %q (host %q)", row, host)
	}
	if strings.Contains(row, "tokyo-night") {
		t.Fatalf("theme name displayed: %q", row)
	}
}

func hostVisible(row, host string) bool {
	if host == "" {
		return true
	}
	if strings.Contains(row, host) {
		return true
	}
	runes := []rune(host)
	for n := len(runes); n >= 4; n-- {
		if strings.Contains(row, string(runes[:n])) {
			return true
		}
	}
	return false
}

func TestPaneBorderStyleNoneOmitsSplitGlyph(t *testing.T) {
	cfg := loadGlobalConfig(t, `pane_border_style = "none"`)
	socket, _ := startTestServerCfg(t, cfg, nil)
	mustOK(t, socket, "new-session", "0")
	cl := attachRaw(t, socket, "0", 80, 24)
	defer cl.close()
	mustOK(t, socket, "split-window", "-h")
	frame := waitFrame(t, cl, func(row string) bool { return strings.Contains(row, "[0]") })
	if strings.Contains(gridText(frame), "│") {
		t.Fatalf("none style still drew a border: %q", gridText(frame))
	}
}

func loadGlobalConfig(t *testing.T, line string) *config.File {
	t.Helper()
	body := string(config.DefaultBytes())
	switch {
	case strings.Contains(line, "status_position") && !strings.Contains(line, "status_windows_position"):
		body = strings.Replace(body, `status_position = "bottom"`, line, 1)
	case strings.Contains(line, "pane_border_style"):
		body = strings.Replace(body, `pane_border_style = "single"`, line, 1)
	default:
		body = strings.Replace(body, "[global]\n", "[global]\n"+line+"\n", 1)
	}
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func waitFrameAt(t *testing.T, cl *rawClient, y int, pred func(statusRow string) bool) protocol.FrameFull {
	t.Helper()
	deadline := time.After(3 * time.Second)
	var last protocol.FrameFull
	for {
		select {
		case msg, ok := <-cl.ch:
			if !ok {
				t.Fatal("client closed")
			}
			switch m := msg.(type) {
			case protocol.FrameFull:
				last = m
			case protocol.FrameDiff:
				if last.Cols == 0 || last.Cols != m.Cols || last.Rows != m.Rows {
					continue
				}
				cells := append([]protocol.Cell(nil), last.Cells...)
				for _, d := range m.Cells {
					if d.X < 0 || d.Y < 0 || d.X >= last.Cols || d.Y >= last.Rows {
						continue
					}
					cells[d.Y*last.Cols+d.X] = d.Cell
				}
				last.Cells = cells
			default:
				continue
			}
			if last.Rows > 0 && y >= 0 && y < last.Rows && pred(rowText(last, y)) {
				return last
			}
		case <-deadline:
			t.Fatalf("timeout waiting for frame; last row %d %q", y, rowText(last, y))
		}
	}
}
