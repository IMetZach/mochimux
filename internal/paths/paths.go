// Package paths resolves XDG runtime, socket, pid, and log locations.
package paths

import (
	"fmt"
	"os"
	"path/filepath"
)

const (
	// DefaultSocketName is the socket file used when -S is not given.
	DefaultSocketName = "default"
	dirMode           = 0o700
)

// RuntimeDir returns the per-user runtime directory without creating it.
// $XDG_RUNTIME_DIR/mochimux-<uid>/ when set, otherwise /tmp/mochimux-<uid>/.
func RuntimeDir() string {
	uid := os.Getuid()
	if xdg := os.Getenv("XDG_RUNTIME_DIR"); xdg != "" {
		return filepath.Join(xdg, fmt.Sprintf("mochimux-%d", uid))
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("mochimux-%d", uid))
}

// EnsureRuntimeDir creates the runtime directory with mode 0700.
func EnsureRuntimeDir() (string, error) {
	dir := RuntimeDir()
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return "", err
	}
	if err := os.Chmod(dir, dirMode); err != nil {
		return "", err
	}
	return dir, nil
}

// SocketPath returns the Unix socket path. An absolute override (from -S)
// is returned unchanged. A relative name is placed in the runtime directory.
func SocketPath(override string) (string, error) {
	if override != "" && filepath.IsAbs(override) {
		return override, nil
	}
	name := override
	if name == "" {
		name = DefaultSocketName
	}
	return filepath.Join(RuntimeDir(), name), nil
}

// EnsureSocketDir creates the parent directory of socketPath. The default
// runtime directory is forced to mode 0700. An override parent that already
// exists (for example /tmp) is left unchanged.
func EnsureSocketDir(socketPath string) error {
	dir := filepath.Dir(socketPath)
	info, err := os.Stat(dir)
	if os.IsNotExist(err) {
		if err := os.MkdirAll(dir, dirMode); err != nil {
			return err
		}
		return os.Chmod(dir, dirMode)
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", dir)
	}
	if dir == RuntimeDir() {
		return os.Chmod(dir, dirMode)
	}
	return nil
}

// NotifyFileName is the notify socket basename next to the client socket.
const NotifyFileName = "notify"

// NotifyPath is the Unix notify socket alongside socketPath. The default
// client socket $runtime/default yields $runtime/notify.
func NotifyPath(socketPath string) string {
	return filepath.Join(filepath.Dir(socketPath), NotifyFileName)
}

// PIDPath is the pid file next to the socket.
func PIDPath(socketPath string) string {
	return socketPath + ".pid"
}

// LogPath is the server log file. Prefer $XDG_STATE_HOME/mochimux/, then
// ~/.local/state/mochimux/, then the runtime directory.
func LogPath() string {
	if state := os.Getenv("XDG_STATE_HOME"); state != "" {
		return filepath.Join(state, "mochimux", "server.log")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".local", "state", "mochimux", "server.log")
	}
	return filepath.Join(RuntimeDir(), "server.log")
}
