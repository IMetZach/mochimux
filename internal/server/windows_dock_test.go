package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/IMetZach/mochimux/internal/config"
)

func TestWindowListOppositeBarAndSidebar(t *testing.T) {
	cfg := loadGlobalConfig(t, `status_windows_position = "top"`)
	socket, _ := startTestServerCfg(t, cfg, nil)
	mustOK(t, socket, "new-session", "work")
	cl := attachRaw(t, socket, "work", 80, 24)
	defer cl.close()

	frame := waitFrameAt(t, cl, 0, func(row string) bool {
		return strings.Contains(row, "0:")
	})
	if strings.Contains(rowText(frame, 23), "0:") && strings.Contains(rowText(frame, 23), "*") {
		t.Fatalf("status middle still lists windows: %q", rowText(frame, 23))
	}
	if !strings.Contains(rowText(frame, 23), "work") {
		t.Fatalf("status missing session: %q", rowText(frame, 23))
	}
	layout := mustOK(t, socket, "list-layout")
	if !strings.Contains(layout.Text, "content 80x22") {
		t.Fatalf("opposite bar should reserve two rows: %s", layout.Text)
	}

	cfg = loadGlobalConfig(t, `status_windows_position = "left"`)
	socket, _ = startTestServerCfg(t, cfg, nil)
	mustOK(t, socket, "new-session", "side")
	cl2 := attachRaw(t, socket, "side", 80, 24)
	defer cl2.close()
	mustOK(t, socket, "rename-window", "shell")
	frame = waitFrameAt(t, cl2, 0, func(row string) bool {
		return strings.Contains(row, "0:shell*")
	})
	if strings.Contains(rowText(frame, 23), "0:shell") {
		t.Fatalf("left sidebar left status middle filled: %q", rowText(frame, 23))
	}
	layout = mustOK(t, socket, "list-layout")
	if strings.Contains(layout.Text, "content 80x23") {
		t.Fatalf("left sidebar should shrink content width: %s", layout.Text)
	}
}

func TestWindowListDisabledHidesSidebar(t *testing.T) {
	body := string(config.DefaultBytes())
	body = strings.Replace(body, "status_windows = true", "status_windows = false", 1)
	body = strings.Replace(body, "[global]\n", "[global]\nstatus_windows_position = \"left\"\n", 1)
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	socket, _ := startTestServerCfg(t, cfg, nil)
	mustOK(t, socket, "new-session", "0")
	cl := attachRaw(t, socket, "0", 80, 24)
	defer cl.close()
	frame := waitFrame(t, cl, func(row string) bool { return strings.Contains(row, "[0]") })
	if strings.Contains(gridText(frame), "│") {
		t.Fatalf("disabled list still drew a sidebar: %q", gridText(frame))
	}
	layout := mustOK(t, socket, "list-layout")
	if !strings.Contains(layout.Text, "content 80x23") {
		t.Fatalf("disabled list reserved chrome: %s", layout.Text)
	}
}
