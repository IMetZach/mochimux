package server

import (
	"bytes"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/IMetZach/mochimux/internal/client"
	"github.com/IMetZach/mochimux/internal/config"
	"github.com/IMetZach/mochimux/internal/paths"
	"github.com/IMetZach/mochimux/internal/protocol"
	"github.com/IMetZach/mochimux/internal/transport"
)

// shortTempDir returns a directory under /tmp. Darwin Unix sockets fail with
// "invalid argument" when the path exceeds 104 bytes, and t.TempDir() on
// macOS is under a long /var/folders prefix plus the test name.
func shortTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "mx")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func skipWithoutPTY(t *testing.T) {
	t.Helper()
	f, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Skipf("cannot open /dev/ptmx: %v", err)
	}
	_ = f.Close()
}

func startTestServer(t *testing.T) (socket string, stop func()) {
	t.Helper()
	return startTestServerCfg(t, nil, nil)
}

func startTestServerCfg(t *testing.T, file *config.File, now func() time.Time) (socket string, stop func()) {
	t.Helper()
	skipWithoutPTY(t)

	t.Setenv("XDG_RUNTIME_DIR", shortTempDir(t))
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("MOCHIMUX_CONFIG", "")
	dir, err := paths.EnsureRuntimeDir()
	if err != nil {
		t.Fatal(err)
	}
	socket = filepath.Join(dir, "default")
	logger := log.New(io.Discard, "", 0)
	errc := make(chan error, 1)
	go func() {
		errc <- Run(Config{SocketPath: socket, Foreground: true, Logger: logger, Shell: "/bin/sh", File: file, Now: now})
	}()
	if err := WaitReady(socket, 3*time.Second); err != nil {
		t.Fatalf("server ready: %v", err)
	}
	var once sync.Once
	stop = func() {
		once.Do(func() {
			_, _ = client.Control(transport.Unix{}, socket, protocol.Command{Name: "kill-server"})
			select {
			case <-errc:
			case <-time.After(3 * time.Second):
				t.Errorf("server did not exit")
			}
		})
	}
	t.Cleanup(stop)
	return socket, stop
}

func TestHandshakeRejectsMismatchedVersion(t *testing.T) {
	socket, _ := startTestServer(t)

	conn, err := transport.Unix{}.Dial(socket)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := protocol.Write(conn, protocol.Hello{Version: protocol.Version + 7, Mode: protocol.ModeControl}); err != nil {
		t.Fatal(err)
	}
	msg, err := protocol.Read(conn)
	if err != nil {
		t.Fatal(err)
	}
	rej, ok := msg.(protocol.HelloReject)
	if !ok {
		t.Fatalf("got %T, want HelloReject", msg)
	}
	if !strings.Contains(rej.Reason, "version") {
		t.Fatalf("reason = %q", rej.Reason)
	}
}

func TestAttachDetachReattachSameShell(t *testing.T) {
	socket, _ := startTestServer(t)

	res, err := client.Control(transport.Unix{}, socket, protocol.Command{Name: "new-session", Args: []string{"0"}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK {
		t.Fatalf("new-session: %s", res.Error)
	}

	marker := filepath.Join(t.TempDir(), "marker")
	if err := attachAndRun(t, socket, "0", "echo $$ > "+marker+"; echo WROTE_MARKER\n", "WROTE_MARKER"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	pidBytes, err := os.ReadFile(marker)
	if err != nil {
		t.Fatalf("marker not written before detach completed: %v", err)
	}
	wantPID := strings.TrimSpace(string(pidBytes))

	listed, err := client.Control(transport.Unix{}, socket, protocol.Command{Name: "list-sessions"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(listed.Text, "0:") {
		t.Fatalf("list-sessions = %q", listed.Text)
	}

	out, err := attachAndCapture(t, socket, "0", "cat "+marker+"\n", wantPID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, wantPID) {
		t.Fatalf("reattach output %q does not contain original shell pid %s", out, wantPID)
	}

	info, err := os.Stat(socket)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode = %o, want 0600", info.Mode().Perm())
	}
	dirInfo, err := os.Stat(filepath.Dir(socket))
	if err != nil {
		t.Fatal(err)
	}
	if dirInfo.Mode().Perm() != 0o700 {
		t.Fatalf("socket dir mode = %o, want 0700", dirInfo.Mode().Perm())
	}
}

func TestKillServerRemovesSocket(t *testing.T) {
	socket, stop := startTestServer(t)
	res, err := client.Control(transport.Unix{}, socket, protocol.Command{Name: "new-session", Args: []string{"0"}})
	if err != nil || !res.OK {
		t.Fatalf("new-session: %v %v", err, res)
	}
	stop()
	if _, err := os.Stat(socket); !os.IsNotExist(err) {
		t.Fatalf("socket still present: %v", err)
	}
}

func attachAndRun(t *testing.T, socket, session, input, waitFor string) error {
	t.Helper()
	_, err := attachAndCapture(t, socket, session, input, waitFor)
	return err
}

func attachAndCapture(t *testing.T, socket, session, input, waitFor string) (string, error) {
	t.Helper()

	inR, inW := io.Pipe()
	var out safeBuffer
	errc := make(chan error, 1)
	go func() {
		errc <- client.Attach(client.Config{
			Transport: transport.Unix{},
			Endpoint:  socket,
			Session:   session,
			In:        inR,
			Out:       &out,
			Display:   &client.WriterDisplay{W: &out},
			Cols:      80,
			Rows:      24,
			Term:      "screen-256color",
		})
	}()

	time.Sleep(150 * time.Millisecond)
	if _, err := io.WriteString(inW, input); err != nil {
		return "", err
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(out.String(), waitFor) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(out.String(), waitFor) {
		_ = inW.Close()
		return out.String(), io.ErrUnexpectedEOF
	}
	if _, err := inW.Write([]byte{client.DetachByte}); err != nil {
		return out.String(), err
	}
	_ = inW.Close()

	select {
	case err := <-errc:
		return out.String(), err
	case <-time.After(3 * time.Second):
		return out.String(), io.ErrUnexpectedEOF
	}
}

type safeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *safeBuffer) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Len()
}

func (s *safeBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}
