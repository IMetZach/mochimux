package paths

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestRuntimeDirUsesXDG(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/1000")
	got := RuntimeDir()
	want := filepath.Join("/run/user/1000", "mochimux-"+strconv.Itoa(os.Getuid()))
	if got != want {
		t.Fatalf("RuntimeDir = %q, want %q", got, want)
	}
}

func TestRuntimeDirFallsBackToTemp(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "")
	got := RuntimeDir()
	want := filepath.Join(os.TempDir(), "mochimux-"+strconv.Itoa(os.Getuid()))
	if got != want {
		t.Fatalf("RuntimeDir = %q, want %q", got, want)
	}
}

func TestSocketPathOverrideAndDefault(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/1000")

	got, err := SocketPath("/tmp/custom.sock")
	if err != nil {
		t.Fatal(err)
	}
	if got != "/tmp/custom.sock" {
		t.Fatalf("absolute override = %q", got)
	}

	got, err = SocketPath("")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(RuntimeDir(), DefaultSocketName)
	if got != want {
		t.Fatalf("default socket = %q, want %q", got, want)
	}
}

func TestNotifyPathSitsBesideClientSocket(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/1000")
	sock, err := SocketPath("")
	if err != nil {
		t.Fatal(err)
	}
	got := NotifyPath(sock)
	want := filepath.Join(RuntimeDir(), NotifyFileName)
	if got != want {
		t.Fatalf("NotifyPath = %q, want %q", got, want)
	}
	if NotifyPath("/tmp/custom.sock") != "/tmp/notify" {
		t.Fatalf("override notify = %q", NotifyPath("/tmp/custom.sock"))
	}
}

func TestEnsureRuntimeDirMode(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", dir)
	got, err := EnsureRuntimeDir()
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(got)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Fatalf("mode = %o, want 0700", info.Mode().Perm())
	}
}

func TestEnsureSocketDirDoesNotChmodExistingOverrideParent(t *testing.T) {
	parent := t.TempDir()
	if err := os.Chmod(parent, 0o755); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(parent, "custom.sock")
	if err := EnsureSocketDir(socket); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(parent)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Fatalf("override parent mode = %o, want 0755", info.Mode().Perm())
	}
}
