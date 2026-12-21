package server

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/IMetZach/mochimux/internal/config"
	"github.com/IMetZach/mochimux/internal/notify"
	"github.com/IMetZach/mochimux/internal/paths"
	"github.com/IMetZach/mochimux/internal/protocol"
)

func TestNotifySocketJSONAndPlainText(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")

	sendNotify(t, socket, `{"title":"Build","body":"ok"}`)
	waitNotifyList(t, socket, 1)

	sendNotify(t, socket, "hello")
	text := waitNotifyList(t, socket, 2)
	if !strings.Contains(text, "Build: ok") || !strings.Contains(text, "hello") {
		t.Fatalf("list = %q", text)
	}
}

func TestNotifyMaxQueueDropsOldest(t *testing.T) {
	cfg := loadNotifyConfig(t, `max_queue = 2`)
	socket, _ := startTestServerCfg(t, cfg, nil)
	mustOK(t, socket, "new-session", "0")

	if cfg.NotifyMaxQueue != 2 {
		t.Fatalf("max_queue = %d, want 2", cfg.NotifyMaxQueue)
	}

	sendNotify(t, socket, "one")
	waitNotifyList(t, socket, 1)
	sendNotify(t, socket, "two")
	waitNotifyList(t, socket, 2)
	sendNotify(t, socket, "three")
	deadline := time.Now().Add(3 * time.Second)
	var text string
	for time.Now().Before(deadline) {
		text = mustOK(t, socket, "list-notifications").Text
		if strings.Contains(text, "three") && !strings.Contains(text, "one") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if strings.Contains(text, "one") {
		t.Fatalf("oldest was not dropped: %q", text)
	}
	if !strings.Contains(text, "two") || !strings.Contains(text, "three") {
		t.Fatalf("queue = %q", text)
	}
}

func TestNotifyDetachReattachAndDetachedEnqueue(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")

	cl := attachRaw(t, socket, "0", 80, 24)
	sendNotify(t, socket, "first")
	waitNotifyList(t, socket, 1)
	cl.close()
	waitDetached(t, socket)

	sendNotify(t, socket, "second")
	waitNotifyList(t, socket, 2)

	cl = attachRaw(t, socket, "0", 80, 24)
	defer cl.close()
	frame := waitFrame(t, cl, func(row string) bool { return strings.Contains(row, "[2]") })
	if !strings.Contains(rowText(frame, 23), "[2]") {
		t.Fatalf("status after reattach = %q", rowText(frame, 23))
	}
	if strings.Contains(rowText(frame, 23), "first") || strings.Contains(rowText(frame, 23), "second") {
		t.Fatalf("manual mode played on attach: %q", rowText(frame, 23))
	}
}

func TestManualModeWaitsForPlay(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")
	cl := attachRaw(t, socket, "0", 80, 24)
	defer cl.close()

	sendNotify(t, socket, `{"title":"hi","body":"there"}`)
	frame := waitFrame(t, cl, func(row string) bool { return strings.Contains(row, "[1]") })
	row := rowText(frame, 23)
	if strings.Contains(row, "hi: there") {
		t.Fatalf("manual mode started playback: %q", row)
	}

	mustOK(t, socket, "play-notifications")
	frame = waitFrame(t, cl, func(row string) bool { return strings.Contains(row, "hi: there") })
	if !strings.Contains(rowText(frame, 23), "[1]") {
		t.Fatalf("count missing while playing: %q", rowText(frame, 23))
	}
}

func TestAutoModePlaysOnArrival(t *testing.T) {
	cfg := loadNotifyConfig(t, `mode = "auto"`)
	socket, _ := startTestServerCfg(t, cfg, nil)
	mustOK(t, socket, "new-session", "0")
	cl := attachRaw(t, socket, "0", 80, 24)
	defer cl.close()

	sendNotify(t, socket, `{"title":"hi","body":"there"}`)
	frame := waitFrame(t, cl, func(row string) bool { return strings.Contains(row, "hi: there") })
	if !strings.Contains(rowText(frame, 23), "[1]") {
		t.Fatalf("auto status = %q", rowText(frame, 23))
	}
}

func TestClearNotificationsStopsPlayback(t *testing.T) {
	cfg := loadNotifyConfig(t, `mode = "auto"`)
	socket, _ := startTestServerCfg(t, cfg, nil)
	mustOK(t, socket, "new-session", "0")
	cl := attachRaw(t, socket, "0", 80, 24)
	defer cl.close()

	sendNotify(t, socket, `{"title":"hi","body":"there"}`)
	waitFrame(t, cl, func(row string) bool { return strings.Contains(row, "hi: there") })

	mustOK(t, socket, "clear-notifications")
	frame := waitFrame(t, cl, func(row string) bool {
		return strings.Contains(row, "[0]") && !strings.Contains(row, "hi: there")
	})
	if strings.Contains(rowText(frame, 23), "hi: there") {
		t.Fatalf("region still playing: %q", rowText(frame, 23))
	}
	listed := mustOK(t, socket, "list-notifications")
	if !strings.Contains(listed.Text, "(no notifications)") {
		t.Fatalf("list after clear = %q", listed.Text)
	}
}

func TestDurationExpiresWithFakeClock(t *testing.T) {
	clk := newFakeClock(time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC))
	cfg := loadNotifyConfig(t, `mode = "auto"`+"\n"+`duration = "5s"`)
	socket, _ := startTestServerCfg(t, cfg, clk.Now)
	mustOK(t, socket, "new-session", "0")
	cl := attachRaw(t, socket, "0", 80, 24)
	defer cl.close()

	sendNotify(t, socket, `{"title":"hi","body":"there"}`)
	waitFrame(t, cl, func(row string) bool { return strings.Contains(row, "hi: there") })

	clk.Advance(5*time.Second - time.Millisecond)
	time.Sleep(notify.MarqueeStep + 50*time.Millisecond)
	listed := mustOK(t, socket, "list-notifications")
	if !strings.Contains(listed.Text, "hi: there") {
		t.Fatalf("item left before 5s: %q", listed.Text)
	}

	clk.Advance(2 * time.Millisecond)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		listed = mustOK(t, socket, "list-notifications")
		if strings.Contains(listed.Text, "(no notifications)") {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("item still queued after 5s: %q", listed.Text)
}

func TestNotifyRejectsEmptyAndOversize(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")

	sendNotify(t, socket, "")
	sendNotify(t, socket, "   \n")
	big := strings.Repeat("a", notify.MaxPayload+1)
	sendNotify(t, socket, big)

	mustOK(t, socket, "has-session")
	listed := mustOK(t, socket, "list-notifications")
	if !strings.Contains(listed.Text, "(no notifications)") {
		t.Fatalf("rejected payloads were queued: %q", listed.Text)
	}

	sendNotify(t, socket, "still-up")
	waitNotifyList(t, socket, 1)
}

func TestNotifySocketModeAndPaneEnv(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")

	npath := paths.NotifyPath(socket)
	info, err := os.Stat(npath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("notify mode = %o, want 0600", info.Mode().Perm())
	}

	out := filepath.Join(t.TempDir(), "env.txt")
	cl := attachRaw(t, socket, "0", 80, 24)
	defer cl.close()
	cmd := "printf %s \"$MOCHIMUX_NOTIFY_SOCKET\" > " + out + "\n"
	if err := protocol.Write(cl.conn, protocol.Input{Data: []byte(cmd)}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	var got string
	for time.Now().Before(deadline) {
		b, err := os.ReadFile(out)
		if err == nil && len(b) > 0 {
			got = string(b)
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got != npath {
		t.Fatalf("MOCHIMUX_NOTIFY_SOCKET = %q, want %q", got, npath)
	}
}

func TestStatusCountTracksQueue(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")
	cl := attachRaw(t, socket, "0", 80, 24)
	defer cl.close()

	waitFrame(t, cl, func(row string) bool { return strings.Contains(row, "[0]") })
	sendNotify(t, socket, "one")
	waitFrame(t, cl, func(row string) bool { return strings.Contains(row, "[1]") })
	sendNotify(t, socket, "two")
	waitFrame(t, cl, func(row string) bool { return strings.Contains(row, "[2]") })
}

func TestPlayNotificationsUnboundFromPromptPath(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")
	res := control(t, socket, "play-notifications")
	if !res.OK {
		t.Fatalf("play-notifications: %s", res.Error)
	}
	res = control(t, socket, "list-notifications")
	if !res.OK {
		t.Fatalf("list-notifications: %s", res.Error)
	}
	res = control(t, socket, "clear-notifications")
	if !res.OK {
		t.Fatalf("clear-notifications: %s", res.Error)
	}
}

func sendNotify(t *testing.T, socket, payload string) {
	t.Helper()
	conn, err := net.Dial("unix", paths.NotifyPath(socket))
	if err != nil {
		t.Fatal(err)
	}
	if payload != "" {
		if _, err := conn.Write([]byte(payload)); err != nil {
			_ = conn.Close()
			t.Fatal(err)
		}
	}
	_ = conn.Close()
}

func waitNotifyList(t *testing.T, socket string, n int) string {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	var last string
	for time.Now().Before(deadline) {
		res := control(t, socket, "list-notifications")
		if res.OK {
			last = res.Text
			if n == 0 && strings.Contains(res.Text, "(no notifications)") {
				return res.Text
			}
			if n > 0 && strings.Count(res.Text, "\n")+1 >= n && !strings.Contains(res.Text, "(no notifications)") {
				return res.Text
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("queue never reached %d: %q", n, last)
	return last
}

func waitFrame(t *testing.T, cl *rawClient, pred func(statusRow string) bool) protocol.FrameFull {
	t.Helper()
	deadline := time.After(3 * time.Second)
	var last protocol.FrameFull
	for {
		select {
		case msg, ok := <-cl.ch:
			if !ok {
				t.Fatal("client closed")
			}
			switch m := msg.(type) {
			case protocol.FrameFull:
				last = m
			case protocol.FrameDiff:
				if last.Cols == 0 || last.Cols != m.Cols || last.Rows != m.Rows {
					continue
				}
				cells := append([]protocol.Cell(nil), last.Cells...)
				for _, d := range m.Cells {
					if d.X < 0 || d.Y < 0 || d.X >= last.Cols || d.Y >= last.Rows {
						continue
					}
					cells[d.Y*last.Cols+d.X] = d.Cell
				}
				last.Cells = cells
			default:
				continue
			}
			if last.Rows > 0 && pred(rowText(last, last.Rows-1)) {
				return last
			}
		case <-deadline:
			t.Fatalf("timeout waiting for frame; last status %q", rowText(last, last.Rows-1))
		}
	}
}

func waitDetached(t *testing.T, socket string) {
	t.Helper()
	time.Sleep(80 * time.Millisecond)
	mustOK(t, socket, "list-sessions")
}

func loadNotifyConfig(t *testing.T, extra string) *config.File {
	t.Helper()
	body := string(config.DefaultBytes())
	if strings.Contains(extra, `mode = "auto"`) {
		body = strings.Replace(body, `mode = "manual"`, `mode = "auto"`, 1)
	}
	if strings.Contains(extra, "max_queue") {
		body = strings.Replace(body, `# max_queue = 50`, extra[strings.Index(extra, "max_queue"):], 1)
	}
	if strings.Contains(extra, "duration") {
		// keep default 5s
	}
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newFakeClock(t time.Time) *fakeClock { return &fakeClock{t: t} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}
