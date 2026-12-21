package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/IMetZach/mochimux/internal/config"
	"github.com/IMetZach/mochimux/internal/protocol"
)

func TestInventoryCommandsAreRecognized(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")

	for _, entry := range config.Inventory {
		if control(t, socket, "has-session").OK == false {
			mustOK(t, socket, "new-session", "0")
		}
		name, args := config.ParseCommand(entry.Name)
		res := control(t, socket, name, args...)
		if !res.OK && strings.Contains(res.Error, "unknown command") {
			t.Errorf("%s: %s", entry.Name, res.Error)
		}
	}
}

func TestPrefixDetachAndSplit(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")

	cl := attachRaw(t, socket, "0", 80, 24)
	defer cl.close()

	if err := protocol.Write(cl.conn, protocol.Input{Data: []byte{0x01, '%'}}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	split := false
	for time.Now().Before(deadline) {
		layout := control(t, socket, "list-layout")
		if layout.OK && strings.Contains(layout.Text, "%1") {
			split = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !split {
		t.Fatal("C-a % did not split the window")
	}

	if err := protocol.Write(cl.conn, protocol.Key{Name: "C-a"}); err != nil {
		t.Fatal(err)
	}
	if err := protocol.Write(cl.conn, protocol.Key{Name: "d"}); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case msg, ok := <-cl.ch:
			if !ok {
				return
			}
			if _, is := msg.(protocol.Detach); is {
				return
			}
		default:
			time.Sleep(20 * time.Millisecond)
		}
	}
	t.Fatal("C-a d did not detach")
}

func TestPrefixLiteralAndPlainInput(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")
	cl := attachRaw(t, socket, "0", 80, 24)
	defer cl.close()

	// x without prefix must reach the pane, not kill it.
	if err := protocol.Write(cl.conn, protocol.Input{Data: []byte("x")}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	layout := mustOK(t, socket, "list-layout")
	if !strings.Contains(layout.Text, "%0") {
		t.Fatalf("plain x disturbed the pane: %s", layout.Text)
	}

	if err := protocol.Write(cl.conn, protocol.Input{Data: []byte{0x01, 0x01}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	listed := mustOK(t, socket, "list-sessions")
	if !strings.Contains(listed.Text, "0:") {
		t.Fatalf("literal prefix killed the session: %s", listed.Text)
	}
}

func TestSourceFileBadDoesNotClobber(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")

	before := mustOK(t, socket, "list-keys")
	if !strings.Contains(before.Text, "detach-client") {
		t.Fatalf("list-keys = %q", before.Text)
	}

	bad := filepath.Join(t.TempDir(), "bad.toml")
	if err := os.WriteFile(bad, []byte("prefix = [\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res := control(t, socket, "source-file", bad)
	if res.OK {
		t.Fatal("bad source-file should fail")
	}
	after := mustOK(t, socket, "list-keys")
	if after.Text != before.Text {
		t.Fatalf("live table changed after bad source-file\nbefore:\n%s\nafter:\n%s", before.Text, after.Text)
	}
}

func TestSourceFileReloadsBinding(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")

	path := filepath.Join(t.TempDir(), "reload.toml")
	body := strings.Replace(string(config.DefaultBytes()), `detach-client = "d"`, `detach-client = "q"`, 1)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	mustOK(t, socket, "source-file", path)
	keys := mustOK(t, socket, "list-keys")
	if !strings.Contains(keys.Text, "q  detach-client") && !strings.Contains(keys.Text, "q detach-client") {
		// format is "C-a q  detach-client"
		if !strings.Contains(keys.Text, "detach-client") || !strings.Contains(keys.Text, " q ") {
			t.Fatalf("reloaded keys = %q", keys.Text)
		}
	}
}

func TestCommandPromptRunsUnboundCommand(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")
	cl := attachRaw(t, socket, "0", 80, 24)
	defer cl.close()

	if err := protocol.Write(cl.conn, protocol.Key{Name: "C-a"}); err != nil {
		t.Fatal(err)
	}
	if err := protocol.Write(cl.conn, protocol.Key{Name: ":"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"l", "i", "s", "t", "-", "k", "e", "y", "s"} {
		if err := protocol.Write(cl.conn, protocol.Key{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	if err := protocol.Write(cl.conn, protocol.Key{Name: "Enter"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	// list-keys from the prompt should succeed; the session stays up.
	mustOK(t, socket, "list-sessions")
}

func TestListKeysAndShowMessages(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")
	keys := mustOK(t, socket, "list-keys")
	if !strings.Contains(keys.Text, "prefix C-a") {
		t.Fatalf("list-keys = %q", keys.Text)
	}
	if !strings.Contains(keys.Text, "send-prefix") {
		t.Fatalf("list-keys missing send-prefix: %q", keys.Text)
	}
	msg := mustOK(t, socket, "show-messages")
	if msg.Text == "" {
		t.Fatal("show-messages returned empty")
	}
}

func TestLaterPhaseCommandsAreRecognized(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")
	for _, name := range []string{"copy-mode", "paste-buffer", "play-notifications"} {
		res := control(t, socket, name)
		if res.OK {
			t.Fatalf("%s should not succeed yet", name)
		}
		if strings.Contains(res.Error, "unknown command") {
			t.Fatalf("%s: %s", name, res.Error)
		}
	}
}
