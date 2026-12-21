package server

import (
	"io"
	"strings"
	"testing"
	"time"

	"github.com/IMetZach/mochimux/internal/client"
	"github.com/IMetZach/mochimux/internal/protocol"
	"github.com/IMetZach/mochimux/internal/transport"
)

func control(t *testing.T, socket string, name string, args ...string) protocol.CommandResult {
	t.Helper()
	res, err := client.Control(transport.Unix{}, socket, protocol.Command{Name: name, Args: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return res
}

func mustOK(t *testing.T, socket string, name string, args ...string) protocol.CommandResult {
	t.Helper()
	res := control(t, socket, name, args...)
	if !res.OK {
		t.Fatalf("%s %v: %s", name, args, res.Error)
	}
	return res
}

func TestPaneIDsStartAtZeroAndAreNotReused(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")

	layout := mustOK(t, socket, "list-layout")
	if !strings.Contains(layout.Text, "%0") {
		t.Fatalf("first pane missing: %s", layout.Text)
	}

	split := mustOK(t, socket, "split-window", "-h")
	if split.Text != "%1" {
		t.Fatalf("second pane = %q, want %%1", split.Text)
	}

	mustOK(t, socket, "kill-pane", "-t", "%0")
	split = mustOK(t, socket, "split-window", "-v")
	if split.Text != "%2" {
		t.Fatalf("after kill %%0 next pane = %q, want %%2", split.Text)
	}
}

func TestSplitSelectZoomAndWindows(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")

	mustOK(t, socket, "split-window", "-h")
	mustOK(t, socket, "split-window", "-v")
	tree := mustOK(t, socket, "list-layout")
	if !strings.Contains(tree.Text, "split -h") || !strings.Contains(tree.Text, "split -v") {
		t.Fatalf("layout tree = %s", tree.Text)
	}

	mustOK(t, socket, "select-pane", "-t", "%0")
	got := mustOK(t, socket, "select-pane", "-R")
	if got.Text != "%1" && got.Text != "%2" {
		// right of %0 is the right-hand split; active after -h then -v on %1 is %2,
		// so the right column's top is %1.
		t.Fatalf("select-pane -R from %%0 = %q", got.Text)
	}

	mustOK(t, socket, "select-pane", "-t", ":.+")
	zoom := mustOK(t, socket, "resize-pane", "-Z")
	if zoom.Text != "zoomed" {
		t.Fatalf("zoom = %q", zoom.Text)
	}
	layout := mustOK(t, socket, "list-layout")
	if !strings.Contains(layout.Text, "zoom=true") {
		t.Fatalf("expected zoom: %s", layout.Text)
	}
	unzoom := mustOK(t, socket, "resize-pane", "-Z")
	if unzoom.Text != "unzoomed" {
		t.Fatalf("unzoom = %q", unzoom.Text)
	}

	mustOK(t, socket, "new-window")
	mustOK(t, socket, "rename-window", "logs")
	listed := mustOK(t, socket, "choose-window")
	if !strings.Contains(listed.Text, "logs") {
		t.Fatalf("choose-window = %q", listed.Text)
	}
	mustOK(t, socket, "previous-window")
	mustOK(t, socket, "next-window")
	mustOK(t, socket, "last-window")
	mustOK(t, socket, "choose-window", "1")
	mustOK(t, socket, "kill-window")
	left := mustOK(t, socket, "choose-window")
	if strings.Contains(left.Text, "logs") {
		t.Fatalf("killed window still listed: %q", left.Text)
	}
}

func TestKillLastPaneClosesWindowAndSession(t *testing.T) {
	socket, stop := startTestServer(t)
	mustOK(t, socket, "new-session", "0")
	mustOK(t, socket, "new-window")
	mustOK(t, socket, "kill-pane")
	listed := mustOK(t, socket, "list-sessions")
	if !strings.Contains(listed.Text, "0:") {
		t.Fatalf("session should remain after killing one window: %q", listed.Text)
	}
	mustOK(t, socket, "kill-pane")
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !Alive(socket) {
			stop()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("server stayed up after last pane/session was killed")
}

func TestRemainOnExitFalseRemovesPane(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")
	mustOK(t, socket, "split-window", "-h")

	inR, inW := io.Pipe()
	var out safeBuffer
	errc := make(chan error, 1)
	go func() {
		errc <- client.Attach(client.Config{
			Transport: transport.Unix{},
			Endpoint:  socket,
			Session:   "0",
			In:        inR,
			Out:       &out,
			Display:   &client.WriterDisplay{W: &out},
			Cols:      80,
			Rows:      24,
			Term:      "screen-256color",
		})
	}()
	time.Sleep(150 * time.Millisecond)
	if _, err := io.WriteString(inW, "exit\n"); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		layout := control(t, socket, "list-layout")
		if layout.OK && strings.Count(layout.Text, "pane %") == 1 {
			_, _ = inW.Write([]byte{client.DetachByte})
			_ = inW.Close()
			select {
			case <-errc:
			case <-time.After(3 * time.Second):
			}
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("pane did not close after child exit; layout=%v out=%q", control(t, socket, "list-layout"), out.String())
}

func TestTwoClientsShareViewAndMinSize(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")

	a := attachRaw(t, socket, "0", 80, 24)
	defer a.close()
	b := attachRaw(t, socket, "0", 100, 40)
	defer b.close()

	mustOK(t, socket, "split-window", "-h")
	waitLayout(t, a, func(l protocol.Layout) bool { return len(l.Panes) == 2 })
	waitLayout(t, b, func(l protocol.Layout) bool { return len(l.Panes) == 2 })

	size := mustOK(t, socket, "list-layout")
	if !strings.Contains(size.Text, "client 80x24") || !strings.Contains(size.Text, "content 80x23") {
		t.Fatalf("min size layout = %s", size.Text)
	}

	mustOK(t, socket, "select-pane", "-t", "%0")
	waitLayout(t, a, func(l protocol.Layout) bool { return l.ActivePane == "%0" })
	waitLayout(t, b, func(l protocol.Layout) bool { return l.ActivePane == "%0" })

	a.close()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		size = control(t, socket, "list-layout")
		if size.OK && strings.Contains(size.Text, "client 100x40") && strings.Contains(size.Text, "content 100x39") {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("size did not grow after small client detached: %s", size.Text)
}

func TestRenameAndKillSession(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")
	mustOK(t, socket, "new-session", "1")
	mustOK(t, socket, "rename-session", "-t", "1", "work")
	listed := mustOK(t, socket, "list-sessions")
	if !strings.Contains(listed.Text, "work:") {
		t.Fatalf("list = %q", listed.Text)
	}
	mustOK(t, socket, "kill-session", "-t", "work")
	listed = mustOK(t, socket, "list-sessions")
	if strings.Contains(listed.Text, "work:") {
		t.Fatalf("killed session still listed: %q", listed.Text)
	}
}

func TestBreakAndJoinPane(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")
	mustOK(t, socket, "split-window", "-h")
	mustOK(t, socket, "break-pane")
	listed := mustOK(t, socket, "choose-window")
	if strings.Count(listed.Text, ":") < 2 {
		t.Fatalf("expected two windows after break-pane: %q", listed.Text)
	}
	mustOK(t, socket, "join-pane", "-s", "%0")
	layout := mustOK(t, socket, "list-layout")
	if !strings.Contains(layout.Text, "%0") || !strings.Contains(layout.Text, "%1") {
		t.Fatalf("join-pane layout = %s", layout.Text)
	}
}

type rawClient struct {
	conn transport.Conn
	ch   chan protocol.Message
}

func attachRaw(t *testing.T, socket, session string, cols, rows uint16) *rawClient {
	t.Helper()
	conn, err := transport.Unix{}.Dial(socket)
	if err != nil {
		t.Fatal(err)
	}
	if err := protocol.Write(conn, protocol.Hello{
		Version: protocol.Version,
		Cols:    cols,
		Rows:    rows,
		Term:    "screen-256color",
		PID:     1,
		Mode:    protocol.ModeAttach,
		Session: session,
	}); err != nil {
		t.Fatal(err)
	}
	msg, err := protocol.Read(conn)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := msg.(protocol.HelloOK); !ok {
		t.Fatalf("handshake %T", msg)
	}
	rc := &rawClient{conn: conn, ch: make(chan protocol.Message, 512)}
	go func() {
		for {
			m, err := protocol.Read(conn)
			if err != nil {
				close(rc.ch)
				return
			}
			rc.ch <- m
		}
	}()
	waitLayout(t, rc, func(protocol.Layout) bool { return true })
	return rc
}

func (c *rawClient) close() {
	if c != nil && c.conn != nil {
		_ = c.conn.Close()
		c.conn = nil
	}
}

func waitLayout(t *testing.T, c *rawClient, pred func(protocol.Layout) bool) protocol.Layout {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case msg, ok := <-c.ch:
			if !ok {
				t.Fatal("client closed while waiting for layout")
			}
			if layout, is := msg.(protocol.Layout); is && pred(layout) {
				return layout
			}
		case <-deadline:
			t.Fatal("timeout waiting for layout")
		}
	}
}
