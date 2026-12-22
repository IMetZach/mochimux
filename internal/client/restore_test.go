package client

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
	"golang.org/x/term"

	"github.com/IMetZach/mochimux/internal/protocol"
	"github.com/IMetZach/mochimux/internal/transport"
)

func TestAttachDetachRestoresTTY(t *testing.T) {
	if _, err := os.Stat("/dev/ptmx"); err != nil {
		t.Skip("no /dev/ptmx")
	}

	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Skipf("pty: %v", err)
	}
	defer ptmx.Close()
	defer tty.Close()

	if err := pty.Setsize(ptmx, &pty.Winsize{Cols: 80, Rows: 24}); err != nil {
		t.Fatal(err)
	}

	before, err := getTermios(int(tty.Fd()))
	if err != nil {
		t.Fatal(err)
	}

	socket := shortUnixSocket(t)
	ln, err := transport.Unix{}.Listen(socket)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		msg, err := protocol.Read(conn)
		if err != nil {
			return
		}
		if _, ok := msg.(protocol.Hello); !ok {
			return
		}
		_ = protocol.Write(conn, protocol.HelloOK{Version: protocol.Version, Session: "0", SessionID: "0"})
		_ = protocol.Write(conn, protocol.FrameFull{Cols: 4, Rows: 2, Cells: []protocol.Cell{
			{Rune: 'o', Width: 1}, {Rune: 'k', Width: 1}, {Rune: ' ', Width: 1}, {Rune: ' ', Width: 1},
			{Rune: ' ', Width: 1}, {Rune: ' ', Width: 1}, {Rune: ' ', Width: 1}, {Rune: ' ', Width: 1},
		}})
		for {
			m, err := protocol.Read(conn)
			if err != nil {
				return
			}
			if cmd, ok := m.(protocol.Command); ok && cmd.Name == "detach-client" {
				_ = protocol.Write(conn, protocol.CommandResult{OK: true})
				_ = protocol.Write(conn, protocol.Detach{Reason: "client request"})
				return
			}
		}
	}()

	errc := make(chan error, 1)
	go func() {
		errc <- Attach(Config{
			Transport: transport.Unix{},
			Endpoint:  socket,
			Session:   "0",
			In:        tty,
			Out:       tty,
			TTY:       tty,
			Cols:      80,
			Rows:      24,
			Term:      "screen-256color",
		})
	}()

	time.Sleep(250 * time.Millisecond)
	if _, err := ptmx.Write([]byte{DetachByte}); err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-errc:
		if err != nil {
			t.Fatalf("attach: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("client did not detach")
	}
	<-done

	after, err := getTermios(int(tty.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	if before.Lflag != after.Lflag || before.Iflag != after.Iflag {
		t.Fatalf("tty not restored: before L=%#x I=%#x after L=%#x I=%#x", before.Lflag, before.Iflag, after.Lflag, after.Iflag)
	}
	if !term.IsTerminal(int(tty.Fd())) {
		t.Fatal("tty no longer usable")
	}
}

func TestAttachExitAndDisconnectRestoreTTY(t *testing.T) {
	for _, tc := range []struct {
		name  string
		after func(conn transport.Conn)
	}{
		{"exit", func(conn transport.Conn) {
			_ = protocol.Write(conn, protocol.Exit{Reason: "pane exited"})
		}},
		{"server close", func(conn transport.Conn) {
			_ = conn.Close()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tty, before := openClientTTY(t)
			err := attachOnce(t, tty, nil, func(conn transport.Conn) {
				_ = protocol.Write(conn, protocol.HelloOK{Version: protocol.Version, Session: "0", SessionID: "0"})
				tc.after(conn)
			})
			if err != nil {
				t.Fatal(err)
			}
			assertTTYRestored(t, tty, before)
		})
	}
}

func TestAttachPanicRestoresTTY(t *testing.T) {
	tty, before := openClientTTY(t)
	err := attachOnce(t, tty, boomDisplay{}, func(conn transport.Conn) {
		_ = protocol.Write(conn, protocol.HelloOK{Version: protocol.Version, Session: "0", SessionID: "0"})
		_ = protocol.Write(conn, protocol.FrameFull{Cols: 1, Rows: 1, Cells: []protocol.Cell{{Rune: 'x', Width: 1}}})
		time.Sleep(time.Second)
	})
	if err == nil || !strings.Contains(err.Error(), "client panic") {
		t.Fatalf("attach error = %v, want client panic", err)
	}
	assertTTYRestored(t, tty, before)
}

func TestAttachSignalRestoresTTY(t *testing.T) {
	for _, sig := range []os.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			tty, before := openClientTTY(t)
			errc := make(chan error, 1)
			go func() {
				errc <- attachOnce(t, tty, nil, func(conn transport.Conn) {
					_ = protocol.Write(conn, protocol.HelloOK{Version: protocol.Version, Session: "0", SessionID: "0"})
					_ = protocol.Write(conn, protocol.FrameFull{Cols: 1, Rows: 1, Cells: []protocol.Cell{{Rune: 'x', Width: 1}}})
					time.Sleep(2 * time.Second)
				})
			}()
			time.Sleep(300 * time.Millisecond)
			if err := syscall.Kill(os.Getpid(), sig.(syscall.Signal)); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-errc:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("client did not return after signal")
			}
			assertTTYRestored(t, tty, before)
		})
	}
}

type boomDisplay struct{}

func (boomDisplay) WriteOutput([]byte) error           { return nil }
func (boomDisplay) ApplyFull(protocol.FrameFull) error { panic("boom") }
func (boomDisplay) ApplyDiff(protocol.FrameDiff) error { return nil }
func (boomDisplay) ApplyCursor(protocol.Cursor) error  { return nil }
func (boomDisplay) Resize(int, int) error              { return nil }
func (boomDisplay) Close() error                       { return nil }

func openClientTTY(t *testing.T) (*os.File, *unix.Termios) {
	t.Helper()
	if _, err := os.Stat("/dev/ptmx"); err != nil {
		t.Skip("no /dev/ptmx")
	}
	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Skipf("pty: %v", err)
	}
	t.Cleanup(func() {
		_ = ptmx.Close()
		_ = tty.Close()
	})
	if err := pty.Setsize(ptmx, &pty.Winsize{Cols: 80, Rows: 24}); err != nil {
		t.Fatal(err)
	}
	before, err := getTermios(int(tty.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	return tty, before
}

func attachOnce(t *testing.T, tty *os.File, display Display, serve func(transport.Conn)) error {
	t.Helper()
	socket := shortUnixSocket(t)
	ln, err := transport.Unix{}.Listen(socket)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		msg, err := protocol.Read(conn)
		if err != nil {
			return
		}
		if _, ok := msg.(protocol.Hello); !ok {
			return
		}
		serve(conn)
	}()
	return Attach(Config{
		Transport: transport.Unix{},
		Endpoint:  socket,
		Session:   "0",
		In:        tty,
		Out:       tty,
		TTY:       tty,
		Display:   display,
		Cols:      80,
		Rows:      24,
		Term:      "screen-256color",
	})
}

// shortUnixSocket returns a Unix socket path under /tmp. Darwin rejects
// bind/connect when sun_path exceeds 104 bytes, and t.TempDir() on macOS
// lives under a long /var/folders prefix plus the test name.
func shortUnixSocket(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "mx")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "c.sock")
}

func assertTTYRestored(t *testing.T, tty *os.File, before *unix.Termios) {
	t.Helper()
	after, err := getTermios(int(tty.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	if before.Lflag != after.Lflag || before.Iflag != after.Iflag {
		t.Fatalf("tty not restored: before L=%#x I=%#x after L=%#x I=%#x", before.Lflag, before.Iflag, after.Lflag, after.Iflag)
	}
	if !term.IsTerminal(int(tty.Fd())) {
		t.Fatal("tty no longer usable")
	}
}
