package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBinaryLifecycle(t *testing.T) {
	if _, err := os.Stat("/dev/ptmx"); err != nil {
		t.Skip("no pty")
	}

	bin := filepath.Join(t.TempDir(), "mochimux")
	build := exec.Command("go", "build", "-o", bin, "github.com/IMetZach/mochimux/cmd/mochimux")
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOTOOLCHAIN=local")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}

	sockDir, err := os.MkdirTemp("/tmp", "mx")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	socket := filepath.Join(sockDir, "e2e.sock")
	home := t.TempDir()
	xdg := t.TempDir()
	run := func(args ...string) (string, string, error) {
		cmd := exec.Command(bin, append([]string{"-S", socket}, args...)...)
		cmd.Env = append(os.Environ(),
			"HOME="+home,
			"XDG_CONFIG_HOME="+xdg,
			"MOCHIMUX_CONFIG=",
			"CGO_ENABLED=0",
			"GOTOOLCHAIN=local",
		)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		return stdout.String(), stderr.String(), err
	}

	if _, _, err := run("attach"); err == nil {
		t.Fatal("attach without server should fail")
	}

	stdout, stderr, err := run("new-session", "-d", "-s", "0")
	if err != nil {
		t.Fatalf("new-session -d: %v\nstdout %s\nstderr %s", err, stdout, stderr)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(socket); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	info, err := os.Stat(socket)
	if err != nil {
		t.Fatalf("socket: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode = %o, want 0600", info.Mode().Perm())
	}

	stdout, stderr, err = run("ls")
	if err != nil {
		t.Fatalf("ls: %v\nstderr %s", err, stderr)
	}
	if !strings.Contains(stdout, "0:") {
		t.Fatalf("ls output %q", stdout)
	}

	stdout, stderr, err = run("kill-server")
	if err != nil {
		t.Fatalf("kill-server: %v\nstderr %s", err, stderr)
	}

	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(socket); os.IsNotExist(err) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("socket was not removed after kill-server")
}
