package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestVersionAndHelpDoNotNeedServer(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{{"-V"}, {"version"}, {"--version"}} {
		var stdout, stderr bytes.Buffer
		code := MainIO(args, bytes.NewReader(nil), &stdout, &stderr)
		if code != ExitOK {
			t.Fatalf("%v: exit %d stderr %s", args, code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "mochimux ") {
			t.Fatalf("%v: stdout %q", args, stdout.String())
		}
	}

	for _, args := range [][]string{{"-h"}, {"help"}, {"--help"}} {
		var stdout, stderr bytes.Buffer
		code := MainIO(args, bytes.NewReader(nil), &stdout, &stderr)
		if code != ExitOK {
			t.Fatalf("%v: exit %d stderr %s", args, code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "Usage:") {
			t.Fatalf("%v: stdout %q", args, stdout.String())
		}
	}
}

func TestAttachWithoutServerExitsNonZero(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("MOCHIMUX_CONFIG", "")
	socket := filepath.Join(t.TempDir(), "missing.sock")
	var stdout, stderr bytes.Buffer
	code := MainIO([]string{"-S", socket, "attach"}, bytes.NewReader(nil), &stdout, &stderr)
	if code == ExitOK {
		t.Fatal("expected non-zero exit")
	}
	if !strings.Contains(stderr.String(), "no server running") {
		t.Fatalf("stderr = %q", stderr.String())
	}
	if !strings.Contains(stderr.String(), socket) {
		t.Fatalf("connect error should name the socket path %q: %q", socket, stderr.String())
	}
}

func TestHelpListsCoreCommandsAndSocketFlag(t *testing.T) {
	t.Parallel()

	var stdout, stderr bytes.Buffer
	code := MainIO([]string{"-h"}, bytes.NewReader(nil), &stdout, &stderr)
	if code != ExitOK {
		t.Fatalf("exit %d stderr %s", code, stderr.String())
	}
	text := stdout.String()
	for _, want := range []string{"attach", "new-session", "ls", "kill-server", "-S"} {
		if !strings.Contains(text, want) {
			t.Errorf("help missing %q:\n%s", want, text)
		}
	}
}

func TestKillServerWithoutServerIsClearError(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("MOCHIMUX_CONFIG", "")
	socket := filepath.Join(t.TempDir(), "missing.sock")
	var stdout, stderr bytes.Buffer
	code := MainIO([]string{"-S", socket, "kill-server"}, bytes.NewReader(nil), &stdout, &stderr)
	if code == ExitOK {
		t.Fatal("expected non-zero exit")
	}
	if !strings.Contains(stderr.String(), "no server running") {
		t.Fatalf("stderr = %q", stderr.String())
	}
	if !strings.Contains(stderr.String(), socket) {
		t.Fatalf("error should name the socket path %q: %q", socket, stderr.String())
	}
}

func TestVersionStringIsNonEmpty(t *testing.T) {
	t.Parallel()

	var stdout, stderr bytes.Buffer
	code := MainIO([]string{"-V"}, bytes.NewReader(nil), &stdout, &stderr)
	if code != ExitOK {
		t.Fatalf("exit %d stderr %s", code, stderr.String())
	}
	fields := strings.Fields(stdout.String())
	if len(fields) < 2 || fields[0] != "mochimux" || fields[1] == "" {
		t.Fatalf("version output %q", stdout.String())
	}
}

func TestTCPFlagsRefused(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{{"--tcp"}, {"-H", "127.0.0.1:9999"}, {"-H127.0.0.1:9999"}} {
		var stdout, stderr bytes.Buffer
		code := MainIO(args, bytes.NewReader(nil), &stdout, &stderr)
		if code != ExitError {
			t.Fatalf("%v: exit %d, want %d", args, code, ExitError)
		}
		if !strings.Contains(stderr.String(), "TCP transport is disabled") {
			t.Fatalf("%v: stderr %q", args, stderr.String())
		}
	}
}

func TestUnknownCommandIsUsageError(t *testing.T) {
	t.Parallel()

	var stdout, stderr bytes.Buffer
	code := MainIO([]string{"not-a-command"}, bytes.NewReader(nil), &stdout, &stderr)
	if code != ExitUsage {
		t.Fatalf("exit %d, want %d", code, ExitUsage)
	}
}

func TestMissingSocketFlagIsUsageError(t *testing.T) {
	t.Parallel()

	var stdout, stderr bytes.Buffer
	code := MainIO([]string{"-S"}, bytes.NewReader(nil), &stdout, &stderr)
	if code != ExitUsage {
		t.Fatalf("exit %d, want %d", code, ExitUsage)
	}
}
