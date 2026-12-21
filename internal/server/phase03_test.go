package server

import (
	"strings"
	"testing"
	"time"

	"github.com/IMetZach/mochimux/internal/protocol"
)

func TestAttachSendsFrameWithStatus(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")

	cl := attachRaw(t, socket, "0", 80, 24)
	defer cl.close()

	deadline := time.After(3 * time.Second)
	var frame protocol.FrameFull
	got := false
	for !got {
		select {
		case msg, ok := <-cl.ch:
			if !ok {
				t.Fatal("client closed")
			}
			if f, is := msg.(protocol.FrameFull); is {
				frame = f
				got = true
			}
		case <-deadline:
			t.Fatal("timeout waiting for FrameFull")
		}
	}
	if frame.Cols != 80 || frame.Rows != 24 {
		t.Fatalf("frame size %dx%d", frame.Cols, frame.Rows)
	}
	if len(frame.Cells) != 80*24 {
		t.Fatalf("cells = %d", len(frame.Cells))
	}
	status := rowText(frame, 23)
	if !strings.Contains(status, "[0]") {
		t.Fatalf("status row %q", status)
	}
}

func TestSplitFrameHasSingleLineBorder(t *testing.T) {
	socket, _ := startTestServer(t)
	mustOK(t, socket, "new-session", "0")
	cl := attachRaw(t, socket, "0", 80, 24)
	defer cl.close()
	mustOK(t, socket, "split-window", "-h")

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case msg, ok := <-cl.ch:
			if !ok {
				t.Fatal("closed")
			}
			switch m := msg.(type) {
			case protocol.FrameFull:
				if strings.Contains(gridText(m), "│") {
					return
				}
			case protocol.FrameDiff:
				for _, c := range m.Cells {
					if c.Cell.Rune == '│' {
						return
					}
				}
			}
		default:
			time.Sleep(20 * time.Millisecond)
		}
	}
	t.Fatal("split frame never showed a single-line border")
}

func rowText(fr protocol.FrameFull, y int) string {
	var b strings.Builder
	for x := 0; x < fr.Cols; x++ {
		i := y*fr.Cols + x
		if i >= len(fr.Cells) {
			break
		}
		c := fr.Cells[i]
		if c.Width == 0 {
			continue
		}
		if c.Rune == 0 {
			b.WriteByte(' ')
			continue
		}
		b.WriteRune(c.Rune)
	}
	return b.String()
}

func gridText(fr protocol.FrameFull) string {
	var b strings.Builder
	for y := 0; y < fr.Rows; y++ {
		b.WriteString(rowText(fr, y))
		b.WriteByte('\n')
	}
	return b.String()
}
