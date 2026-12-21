package client

import (
	"os"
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

	before, err := unix.IoctlGetTermios(int(tty.Fd()), unix.TCGETS)
	if err != nil {
		t.Fatal(err)
	}

	socket := t.TempDir() + "/c.sock"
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

	after, err := unix.IoctlGetTermios(int(tty.Fd()), unix.TCGETS)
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
