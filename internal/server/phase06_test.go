package server

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/IMetZach/mochimux/internal/config"
	"github.com/IMetZach/mochimux/internal/protocol"
)

var copyIndicator = regexp.MustCompile(`copy (\d+)/(\d+)`)

func TestHistoryLimitHonoredByServer(t *testing.T) {
	cfg := loadHistoryConfig(t, 5)
	socket, _ := startTestServerCfg(t, cfg, nil)
	mustOK(t, socket, "new-session", "0")
	cl := attachRaw(t, socket, "0", 80, 24)
	defer cl.close()

	sendShell(t, cl, "i=0; while [ $i -lt 40 ]; do printf 'H%02d\\n' $i; i=$((i+1)); done; printf 'HIST%s\\n' END\n")
	waitGrid(t, cl, func(fr protocol.FrameFull) bool {
		return strings.Contains(gridText(fr), "HISTEND")
	})
	enterCopy(t, cl)
	fr := waitGrid(t, cl, func(fr protocol.FrameFull) bool {
		m := copyIndicator.FindStringSubmatch(gridText(fr))
		return len(m) == 3 && m[2] == "5"
	})
	if !strings.Contains(rowText(fr, fr.Rows-1), "copy") {
		t.Fatalf("status missing copy flag: %q", rowText(fr, fr.Rows-1))
	}
}

func TestCopyModeKeysYankAndPaste(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")
	cl := attachRaw(t, socket, "0", 80, 24)
	defer cl.close()

	sendShell(t, cl, "i=0; while [ $i -lt 30 ]; do printf 'Y%02d\\n' $i; i=$((i+1)); done; printf 'YANK%s\\n' END\n")
	waitGrid(t, cl, func(fr protocol.FrameFull) bool {
		return strings.Contains(gridText(fr), "YANKEND")
	})

	enterCopy(t, cl)
	fr := waitGrid(t, cl, func(fr protocol.FrameFull) bool {
		return strings.Contains(gridText(fr), "copy ")
	})
	if !strings.Contains(rowText(fr, fr.Rows-1), "copy") {
		t.Fatalf("status = %q", rowText(fr, fr.Rows-1))
	}

	// Keys in copy mode must not reach the pty.
	sendInput(t, cl, "echo LEAK99\n")
	assertAbsent(t, cl, "LEAK99", 400*time.Millisecond)

	// k moves up; enough steps leave the live screen and scroll history.
	for i := 0; i < 28; i++ {
		sendKey(t, cl, "k")
	}
	fr = waitGrid(t, cl, func(fr protocol.FrameFull) bool {
		m := copyIndicator.FindStringSubmatch(gridText(fr))
		return len(m) == 3 && m[1] != "0"
	})
	_ = fr

	sendKey(t, cl, "G")
	waitGrid(t, cl, func(fr protocol.FrameFull) bool {
		m := copyIndicator.FindStringSubmatch(gridText(fr))
		return len(m) == 3 && m[1] == "0"
	})

	sendKey(t, cl, "v")
	sendKey(t, cl, "l")
	sendKey(t, cl, "l")
	sendKey(t, cl, "y")
	text := waitClipboard(t, cl)
	if text == "" {
		t.Fatal("yank did not send a clipboard payload")
	}
	waitGrid(t, cl, func(fr protocol.FrameFull) bool {
		return !strings.Contains(rowText(fr, fr.Rows-1), " copy")
	})

	listed := mustOK(t, socket, "list-buffers")
	if strings.Contains(listed.Text, "(no paste buffers)") {
		t.Fatalf("yank did not fill a buffer: %q", listed.Text)
	}
	mustOK(t, socket, "paste-buffer")
}

func TestPaneOSC52Forwarded(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")
	cl := attachRaw(t, socket, "0", 80, 24)
	defer cl.close()

	sendShell(t, cl, "printf '\\033]52;c;aGk=\\007'\n")
	if got := waitClipboard(t, cl); got != "hi" {
		t.Fatalf("clipboard = %q, want hi", got)
	}
}

func TestHistoryAndBuffersSurviveDetach(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")
	cl := attachRaw(t, socket, "0", 80, 24)

	sendShell(t, cl, "printf 'HIST%s\\n' START; i=0; while [ $i -lt 40 ]; do printf 'H%02d\\n' $i; i=$((i+1)); done; printf 'HIST%s\\n' END\n")
	waitGrid(t, cl, func(fr protocol.FrameFull) bool {
		return strings.Contains(gridText(fr), "HISTEND")
	})
	enterCopy(t, cl)
	sendKey(t, cl, "g")
	fr := waitGrid(t, cl, func(fr protocol.FrameFull) bool {
		return strings.Contains(gridText(fr), "HISTSTART") && copyIndicator.MatchString(gridText(fr))
	})
	before := historyCount(t, fr)
	if before < 1 {
		t.Fatalf("expected scrollback, indicator %q", copyIndicator.FindString(gridText(fr)))
	}
	sendKey(t, cl, "y")
	_ = waitClipboard(t, cl)
	detachRaw(t, cl)

	listed := mustOK(t, socket, "list-buffers")
	if strings.Contains(listed.Text, "(no paste buffers)") {
		t.Fatalf("buffers did not survive detach: %q", listed.Text)
	}

	cl = attachRaw(t, socket, "0", 80, 24)
	defer cl.close()
	enterCopy(t, cl)
	sendKey(t, cl, "g")
	fr = waitGrid(t, cl, func(fr protocol.FrameFull) bool {
		return strings.Contains(gridText(fr), "HISTSTART") && copyIndicator.MatchString(gridText(fr))
	})
	after := historyCount(t, fr)
	if after != before {
		t.Fatalf("history length changed across detach: %d -> %d", before, after)
	}
}

func TestKillPaneDropsHistory(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")
	cl := attachRaw(t, socket, "0", 80, 24)
	defer cl.close()

	sendShell(t, cl, "printf 'HIST%s\\n' START; i=0; while [ $i -lt 40 ]; do printf 'H%02d\\n' $i; i=$((i+1)); done; printf 'HIST%s\\n' END\n")
	waitGrid(t, cl, func(fr protocol.FrameFull) bool {
		return strings.Contains(gridText(fr), "HISTEND")
	})
	mustOK(t, socket, "split-window", "-h")
	mustOK(t, socket, "kill-pane", "-t", "%0")
	layout := mustOK(t, socket, "list-layout")
	if strings.Contains(layout.Text, "%0") {
		t.Fatalf("killed pane still listed: %s", layout.Text)
	}
	enterCopy(t, cl)
	sendKey(t, cl, "g")
	fr := waitGrid(t, cl, func(fr protocol.FrameFull) bool {
		return strings.Contains(gridText(fr), "copy ")
	})
	if strings.Contains(gridText(fr), "HISTSTART") {
		t.Fatalf("killed pane history still visible:\n%s", gridText(fr))
	}
}

func TestListBuffersFromCommandPrompt(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")
	cl := attachRaw(t, socket, "0", 80, 24)
	defer cl.close()
	waitGrid(t, cl, func(fr protocol.FrameFull) bool { return fr.Rows == 24 })

	sendKey(t, cl, "C-a")
	sendKey(t, cl, ":")
	for _, name := range []string{"l", "i", "s", "t", "-", "b", "u", "f", "f", "e", "r", "s"} {
		sendKey(t, cl, name)
	}
	sendKey(t, cl, "Enter")
	fr := waitGrid(t, cl, func(fr protocol.FrameFull) bool {
		return strings.Contains(gridText(fr), "paste buffers")
	})
	if !strings.Contains(gridText(fr), "(no paste buffers)") {
		t.Fatalf("list-buffers overlay:\n%s", gridText(fr))
	}
}

func TestCopyModeIsPerClient(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")
	a := attachRaw(t, socket, "0", 80, 24)
	defer a.close()
	b := attachRaw(t, socket, "0", 80, 24)
	defer b.close()

	enterCopy(t, a)
	fr := waitGrid(t, a, func(fr protocol.FrameFull) bool {
		return strings.Contains(gridText(fr), "copy ")
	})
	if !strings.Contains(rowText(fr, fr.Rows-1), "copy") {
		t.Fatalf("copy client status = %q", rowText(fr, fr.Rows-1))
	}
	// The other client should keep the live view. Give the clock a moment
	// and make sure its frames do not grow a copy indicator.
	deadline := time.Now().Add(1500 * time.Millisecond)
	var last protocol.FrameFull
	for time.Now().Before(deadline) {
		select {
		case msg, ok := <-b.ch:
			if !ok {
				t.Fatal("client b closed")
			}
			last = foldFrame(last, msg)
			if last.Rows > 0 && strings.Contains(gridText(last), "copy ") {
				t.Fatalf("live client saw copy mode:\n%s", gridText(last))
			}
		default:
			time.Sleep(20 * time.Millisecond)
		}
	}
}

func loadHistoryConfig(t *testing.T, limit int) *config.File {
	t.Helper()
	body := strings.Replace(string(config.DefaultBytes()), "history_limit = 1000", fmt.Sprintf("history_limit = %d", limit), 1)
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HistoryLimit != limit {
		t.Fatalf("history_limit = %d", cfg.HistoryLimit)
	}
	return cfg
}

func sendShell(t *testing.T, cl *rawClient, line string) {
	t.Helper()
	sendInput(t, cl, line)
}

func sendInput(t *testing.T, cl *rawClient, data string) {
	t.Helper()
	if err := protocol.Write(cl.conn, protocol.Input{Data: []byte(data)}); err != nil {
		t.Fatal(err)
	}
}

func sendKey(t *testing.T, cl *rawClient, name string) {
	t.Helper()
	if err := protocol.Write(cl.conn, protocol.Key{Name: name}); err != nil {
		t.Fatal(err)
	}
}

func enterCopy(t *testing.T, cl *rawClient) {
	t.Helper()
	sendKey(t, cl, "C-a")
	sendKey(t, cl, "[")
}

func detachRaw(t *testing.T, cl *rawClient) {
	t.Helper()
	sendKey(t, cl, "C-a")
	sendKey(t, cl, "d")
	deadline := time.After(3 * time.Second)
	for {
		select {
		case msg, ok := <-cl.ch:
			if !ok {
				return
			}
			if _, is := msg.(protocol.Detach); is {
				return
			}
		case <-deadline:
			t.Fatal("detach timeout")
		}
	}
}

func waitGrid(t *testing.T, cl *rawClient, pred func(protocol.FrameFull) bool) protocol.FrameFull {
	t.Helper()
	deadline := time.After(5 * time.Second)
	var last protocol.FrameFull
	for {
		select {
		case msg, ok := <-cl.ch:
			if !ok {
				t.Fatalf("client closed; last grid:\n%s", gridText(last))
			}
			last = foldFrame(last, msg)
			if last.Rows > 0 && pred(last) {
				return last
			}
		case <-deadline:
			t.Fatalf("timeout waiting for grid:\n%s", gridText(last))
		}
	}
}

func waitClipboard(t *testing.T, cl *rawClient) string {
	t.Helper()
	deadline := time.After(5 * time.Second)
	var last protocol.FrameFull
	for {
		select {
		case msg, ok := <-cl.ch:
			if !ok {
				t.Fatal("client closed")
			}
			if clip, is := msg.(protocol.Clipboard); is {
				return clip.Text
			}
			last = foldFrame(last, msg)
		case <-deadline:
			t.Fatalf("timeout waiting for clipboard; last grid:\n%s", gridText(last))
		}
	}
}

func assertAbsent(t *testing.T, cl *rawClient, needle string, wait time.Duration) {
	t.Helper()
	deadline := time.Now().Add(wait)
	var last protocol.FrameFull
	for time.Now().Before(deadline) {
		select {
		case msg, ok := <-cl.ch:
			if !ok {
				t.Fatal("client closed")
			}
			last = foldFrame(last, msg)
			if last.Rows > 0 && strings.Contains(gridText(last), needle) {
				t.Fatalf("%q leaked into the pane:\n%s", needle, gridText(last))
			}
		default:
			time.Sleep(20 * time.Millisecond)
		}
	}
}

func foldFrame(last protocol.FrameFull, msg protocol.Message) protocol.FrameFull {
	switch m := msg.(type) {
	case protocol.FrameFull:
		return m
	case protocol.FrameDiff:
		if last.Cols == 0 || last.Cols != m.Cols || last.Rows != m.Rows {
			return last
		}
		cells := append([]protocol.Cell(nil), last.Cells...)
		for _, d := range m.Cells {
			if d.X < 0 || d.Y < 0 || d.X >= last.Cols || d.Y >= last.Rows {
				continue
			}
			cells[d.Y*last.Cols+d.X] = d.Cell
		}
		last.Cells = cells
		return last
	default:
		return last
	}
}

func historyCount(t *testing.T, fr protocol.FrameFull) int {
	t.Helper()
	m := copyIndicator.FindStringSubmatch(gridText(fr))
	if len(m) != 3 {
		t.Fatalf("no copy indicator in:\n%s", gridText(fr))
	}
	n := 0
	for _, c := range m[2] {
		n = n*10 + int(c-'0')
	}
	return n
}
