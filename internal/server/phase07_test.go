package server

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/IMetZach/mochimux/internal/config"
	"github.com/IMetZach/mochimux/internal/paths"
)

func TestPaneEnvironOnEverySpawnPath(t *testing.T) {
	t.Setenv("MOCHIMUX", "0")
	t.Setenv("MOCHIMUX_SESSION", "outer")
	t.Setenv("MOCHIMUX_WINDOW", "9")
	t.Setenv("MOCHIMUX_PANE", "%99")
	t.Setenv("MOCHIMUX_PANE_PID", "1")
	t.Setenv("MOCHIMUX_NOTIFY_SOCKET", "/tmp/stale-notify")

	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "alpha")
	cl := attachRaw(t, socket, "alpha", 100, 30)
	defer cl.close()

	dir := t.TempDir()
	env0 := filepath.Join(dir, "w0")
	env1 := filepath.Join(dir, "w1")
	env2 := filepath.Join(dir, "split")
	env2b := filepath.Join(dir, "after-break")

	writePaneEnv(t, cl, env0)
	got0 := waitEnvFile(t, env0)
	assertPaneEnv(t, got0, paneEnvWant{
		Session: "alpha",
		Window:  "0",
		Pane:    "%0",
		Notify:  paths.NotifyPath(socket),
	})
	if got0["MOCHIMUX_PANE"] == "%99" || got0["MOCHIMUX_SESSION"] == "outer" {
		t.Fatalf("stale outer ids leaked: %v", got0)
	}
	serverPID := readServerPID(t, socket)
	if got0["MOCHIMUX_PANE_PID"] == serverPID {
		t.Fatalf("MOCHIMUX_PANE_PID is the server pid %s", serverPID)
	}
	if got0["MOCHIMUX_PANE_PID"] != got0["SHELL_PID"] {
		t.Fatalf("pane pid %q != shell pid %q", got0["MOCHIMUX_PANE_PID"], got0["SHELL_PID"])
	}
	if os.Getenv("MOCHIMUX_PANE") != "%99" {
		t.Fatal("pane env was injected into the client process")
	}

	mustOK(t, socket, "new-window")
	writePaneEnv(t, cl, env1)
	got1 := waitEnvFile(t, env1)
	assertPaneEnv(t, got1, paneEnvWant{Session: "alpha", Window: "1", Pane: "%1", Notify: paths.NotifyPath(socket)})
	if got1["SHELL_PID"] == got0["SHELL_PID"] {
		t.Fatal("new-window reused the first pane process")
	}

	mustOK(t, socket, "split-window", "-h")
	writePaneEnv(t, cl, env2)
	got2 := waitEnvFile(t, env2)
	assertPaneEnv(t, got2, paneEnvWant{Session: "alpha", Window: "1", Pane: "%2", Notify: paths.NotifyPath(socket)})

	mustOK(t, socket, "break-pane")
	writePaneEnv(t, cl, env2b)
	got2b := waitEnvFile(t, env2b)
	if got2b["MOCHIMUX_WINDOW"] != "1" || got2b["MOCHIMUX_PANE"] != "%2" || got2b["SHELL_PID"] != got2["SHELL_PID"] {
		t.Fatalf("break-pane refreshed a live process env: before %v after %v", got2, got2b)
	}

	sendShell(t, cl, "python3 -c 'import os,socket; s=socket.socket(socket.AF_UNIX); s.connect(os.environ[\"MOCHIMUX_NOTIFY_SOCKET\"]); s.sendall(b\"from-pane\\n\"); s.close()'\n")
	listed := waitNotifyList(t, socket, 1)
	if !strings.Contains(listed, "from-pane") {
		t.Fatalf("pane write did not reach the queue: %q", listed)
	}
}

func TestDefaultCommandInjectsPaneEnv(t *testing.T) {
	cfg, err := config.DefaultFile()
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "default-command.env")
	cfg.DefaultCommand = "env > " + shellQuote(out) + "; printf '\\nSHELL_PID=%s\\n' \"$$\" >> " + shellQuote(out)
	cfg.RemainOnExit = true

	socket, _ := startTestServerCfg(t, cfg, nil)
	mustOK(t, socket, "new-session", "0")
	got := waitEnvFile(t, out)
	assertPaneEnv(t, got, paneEnvWant{
		Session: "0",
		Window:  "0",
		Pane:    "%0",
		Notify:  paths.NotifyPath(socket),
	})
	if got["MOCHIMUX_PANE_PID"] != got["SHELL_PID"] {
		t.Fatalf("default-command pid %q != shell pid %q", got["MOCHIMUX_PANE_PID"], got["SHELL_PID"])
	}
}

func TestStatusCountAfterPlayAndClear(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")
	cl := attachRaw(t, socket, "0", 80, 24)
	defer cl.close()

	waitFrame(t, cl, func(row string) bool { return strings.Contains(row, "[0]") })
	sendNotify(t, socket, "one")
	waitFrame(t, cl, func(row string) bool { return strings.Contains(row, "[1]") })
	mustOK(t, socket, "play-notifications")
	waitFrame(t, cl, func(row string) bool { return strings.Contains(row, "[1]") })
	mustOK(t, socket, "clear-notifications")
	waitFrame(t, cl, func(row string) bool { return strings.Contains(row, "[0]") })
	listed := mustOK(t, socket, "list-notifications")
	if !strings.Contains(listed.Text, "(no notifications)") {
		t.Fatalf("queue after clear: %q", listed.Text)
	}
}

type paneEnvWant struct {
	Session string
	Window  string
	Pane    string
	Notify  string
}

func assertPaneEnv(t *testing.T, got map[string]string, want paneEnvWant) {
	t.Helper()
	if got["MOCHIMUX"] != "1" {
		t.Fatalf("MOCHIMUX = %q", got["MOCHIMUX"])
	}
	if got["MOCHIMUX_SESSION"] != want.Session {
		t.Fatalf("MOCHIMUX_SESSION = %q, want %q", got["MOCHIMUX_SESSION"], want.Session)
	}
	if got["MOCHIMUX_WINDOW"] != want.Window {
		t.Fatalf("MOCHIMUX_WINDOW = %q, want %q", got["MOCHIMUX_WINDOW"], want.Window)
	}
	if got["MOCHIMUX_PANE"] != want.Pane {
		t.Fatalf("MOCHIMUX_PANE = %q, want %q", got["MOCHIMUX_PANE"], want.Pane)
	}
	pid, err := strconv.Atoi(got["MOCHIMUX_PANE_PID"])
	if err != nil || pid <= 1 {
		t.Fatalf("MOCHIMUX_PANE_PID = %q", got["MOCHIMUX_PANE_PID"])
	}
	if !filepath.IsAbs(got["MOCHIMUX_NOTIFY_SOCKET"]) {
		t.Fatalf("notify path %q is not absolute", got["MOCHIMUX_NOTIFY_SOCKET"])
	}
	if got["MOCHIMUX_NOTIFY_SOCKET"] != want.Notify {
		t.Fatalf("notify path %q, want %q", got["MOCHIMUX_NOTIFY_SOCKET"], want.Notify)
	}
}

func writePaneEnv(t *testing.T, cl *rawClient, path string) {
	t.Helper()
	cmd := "printf 'MOCHIMUX=%s\\nMOCHIMUX_SESSION=%s\\nMOCHIMUX_WINDOW=%s\\nMOCHIMUX_PANE=%s\\nMOCHIMUX_PANE_PID=%s\\nMOCHIMUX_NOTIFY_SOCKET=%s\\nSHELL_PID=%s\\n' " +
		"\"$MOCHIMUX\" \"$MOCHIMUX_SESSION\" \"$MOCHIMUX_WINDOW\" \"$MOCHIMUX_PANE\" \"$MOCHIMUX_PANE_PID\" \"$MOCHIMUX_NOTIFY_SOCKET\" \"$$\" > " +
		shellQuote(path) + "\n"
	sendShell(t, cl, cmd)
}

func waitEnvFile(t *testing.T, path string) map[string]string {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	var last string
	for time.Now().Before(deadline) {
		b, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(b), "MOCHIMUX_NOTIFY_SOCKET=") && strings.Contains(string(b), "SHELL_PID=") {
			return parseEnvDump(string(b))
		}
		if err == nil {
			last = string(b)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("env file %s not ready: %q", path, last)
	return nil
}

func parseEnvDump(text string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		key, val, ok := strings.Cut(line, "=")
		if !ok || key == "" {
			continue
		}
		out[key] = val
	}
	return out
}

func readServerPID(t *testing.T, socket string) string {
	t.Helper()
	b, err := os.ReadFile(paths.PIDPath(socket))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
