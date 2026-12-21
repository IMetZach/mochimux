package paneenv

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var paneIDPattern = regexp.MustCompile(`^%[0-9]+$`)

func TestPaneEnvironSetsSixKeysAndReplacesStale(t *testing.T) {
	base := []string{
		"PATH=/bin",
		"MOCHIMUX=0",
		"MOCHIMUX_SESSION=outer",
		"MOCHIMUX_WINDOW=9",
		"MOCHIMUX_PANE=%99",
		"MOCHIMUX_PANE_PID=1",
		"MOCHIMUX_NOTIFY_SOCKET=/tmp/stale",
		"MOCHIMUX_CONFIG=/tmp/config.toml",
		"TERM=dumb",
	}
	got := PaneEnviron(base, PaneIDs{
		Session: "work",
		Window:  "2",
		Pane:    "%3",
		PID:     4242,
	}, "/run/user/1000/mochimux-1000/notify")

	env := envMap(got)
	for _, key := range []string{
		"MOCHIMUX",
		"MOCHIMUX_SESSION",
		"MOCHIMUX_WINDOW",
		"MOCHIMUX_PANE",
		"MOCHIMUX_PANE_PID",
		"MOCHIMUX_NOTIFY_SOCKET",
	} {
		if _, ok := env[key]; !ok {
			t.Errorf("missing %s", key)
		}
	}
	if env["MOCHIMUX"] != "1" {
		t.Fatalf("MOCHIMUX = %q, want 1", env["MOCHIMUX"])
	}
	if env["MOCHIMUX_SESSION"] != "work" {
		t.Fatalf("MOCHIMUX_SESSION = %q", env["MOCHIMUX_SESSION"])
	}
	if env["MOCHIMUX_WINDOW"] != "2" {
		t.Fatalf("MOCHIMUX_WINDOW = %q", env["MOCHIMUX_WINDOW"])
	}
	if !paneIDPattern.MatchString(env["MOCHIMUX_PANE"]) {
		t.Fatalf("MOCHIMUX_PANE = %q, want %% + digits", env["MOCHIMUX_PANE"])
	}
	if env["MOCHIMUX_PANE"] != "%3" {
		t.Fatalf("stale pane id was not replaced: %q", env["MOCHIMUX_PANE"])
	}
	if env["MOCHIMUX_PANE_PID"] != "4242" {
		t.Fatalf("MOCHIMUX_PANE_PID = %q", env["MOCHIMUX_PANE_PID"])
	}
	if !filepath.IsAbs(env["MOCHIMUX_NOTIFY_SOCKET"]) {
		t.Fatalf("notify path %q is not absolute", env["MOCHIMUX_NOTIFY_SOCKET"])
	}
	if env["PATH"] != "/bin" || env["TERM"] != "dumb" {
		t.Fatalf("inherited env was dropped: %v", env)
	}
	if env["MOCHIMUX_CONFIG"] != "/tmp/config.toml" {
		t.Fatalf("MOCHIMUX_CONFIG should be preserved, got %q", env["MOCHIMUX_CONFIG"])
	}
	if countKey(got, "MOCHIMUX_PANE") != 1 {
		t.Fatalf("MOCHIMUX_PANE appeared more than once: %v", got)
	}
}

func TestPaneEnvironMakesRelativeNotifyPathAbsolute(t *testing.T) {
	got := PaneEnviron(nil, PaneIDs{Session: "0", Window: "0", Pane: "%0", PID: 0}, "notify")
	env := envMap(got)
	if !filepath.IsAbs(env["MOCHIMUX_NOTIFY_SOCKET"]) {
		t.Fatalf("notify path %q is not absolute", env["MOCHIMUX_NOTIFY_SOCKET"])
	}
	if !NeedsPanePID(got) {
		t.Fatal("PID 0 should be the spawn placeholder")
	}
}

func envMap(env []string) map[string]string {
	out := make(map[string]string, len(env))
	for _, e := range env {
		key, val, ok := strings.Cut(e, "=")
		if !ok {
			continue
		}
		out[key] = val
	}
	return out
}

func countKey(env []string, key string) int {
	n := 0
	prefix := key + "="
	for _, e := range env {
		if strings.HasPrefix(e, prefix) {
			n++
		}
	}
	return n
}
