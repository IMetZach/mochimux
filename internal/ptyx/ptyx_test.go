package ptyx

import (
	"bytes"
	"io"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func skipWithoutPTY(t *testing.T) {
	t.Helper()
	f, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Skipf("cannot open /dev/ptmx: %v", err)
	}
	_ = f.Close()
}

func TestSpawnEchoHello(t *testing.T) {
	skipWithoutPTY(t)

	s, err := Start(Options{
		Command: "/bin/sh",
		Args:    []string{"-c", "echo hello"},
		Cols:    80,
		Rows:    24,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer s.Close()

	if s.Pid() <= 0 {
		t.Fatalf("pid = %d", s.Pid())
	}

	got, err := readUntil(s, "hello", 3*time.Second)
	if err != nil {
		t.Fatalf("read: %v (got %q)", err, got)
	}
	if !strings.Contains(got, "hello") {
		t.Fatalf("output %q does not contain hello", got)
	}
	if err := s.Wait(); err != nil {
		t.Fatalf("Wait: %v", err)
	}
}

func TestResizeDoesNotError(t *testing.T) {
	skipWithoutPTY(t)

	s, err := Start(Options{
		Command: "/bin/sh",
		Args:    []string{"-c", "sleep 2"},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer s.Close()

	if err := s.Resize(100, 40); err != nil {
		t.Fatalf("Resize: %v", err)
	}
}

func TestEnvTERM(t *testing.T) {
	skipWithoutPTY(t)

	s, err := Start(Options{
		Command: "/bin/sh",
		Args:    []string{"-c", "printf %s \"$TERM\""},
		Term:    "mochimux-test",
		Env:     []string{"PATH=/usr/bin:/bin", "TERM=dumb"},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer s.Close()

	got, err := readUntil(s, "mochimux-test", 3*time.Second)
	if err != nil {
		t.Fatalf("read: %v (got %q)", err, got)
	}
	if !strings.Contains(got, "mochimux-test") {
		t.Fatalf("TERM output = %q", got)
	}
}

func TestPanePIDPlaceholderBecomesChildPID(t *testing.T) {
	skipWithoutPTY(t)

	s, err := Start(Options{
		Command: "/bin/sh",
		Args:    []string{"-c", `printf %s "$MOCHIMUX_PANE_PID"`},
		Env:     []string{"PATH=/usr/bin:/bin", "MOCHIMUX=1", "MOCHIMUX_PANE_PID=0"},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer s.Close()

	want := strconv.Itoa(s.Pid())
	got, err := readUntil(s, want, 3*time.Second)
	if err != nil {
		t.Fatalf("read: %v (got %q)", err, got)
	}
	if !strings.Contains(got, want) {
		t.Fatalf("MOCHIMUX_PANE_PID output %q, want child pid %s", got, want)
	}
	if strings.Contains(got, "0") && !strings.Contains(got, want) {
		t.Fatalf("placeholder PID leaked: %q", got)
	}
}

func TestExplicitPanePIDIsPreserved(t *testing.T) {
	skipWithoutPTY(t)

	s, err := Start(Options{
		Command: "/bin/sh",
		Args:    []string{"-c", `printf %s "$MOCHIMUX_PANE_PID"`},
		Env:     []string{"PATH=/usr/bin:/bin", "MOCHIMUX_PANE_PID=4242"},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer s.Close()

	got, err := readUntil(s, "4242", 3*time.Second)
	if err != nil {
		t.Fatalf("read: %v (got %q)", err, got)
	}
	if !strings.Contains(got, "4242") {
		t.Fatalf("MOCHIMUX_PANE_PID output %q, want 4242", got)
	}
}

func readUntil(r io.Reader, needle string, timeout time.Duration) (string, error) {
	type result struct {
		s   string
		err error
	}
	ch := make(chan result, 1)
	go func() {
		var buf bytes.Buffer
		tmp := make([]byte, 256)
		for {
			n, err := r.Read(tmp)
			if n > 0 {
				buf.Write(tmp[:n])
				if strings.Contains(buf.String(), needle) {
					ch <- result{buf.String(), nil}
					return
				}
			}
			if err != nil {
				ch <- result{buf.String(), err}
				return
			}
		}
	}()
	select {
	case res := <-ch:
		return res.s, res.err
	case <-time.After(timeout):
		return "", io.ErrUnexpectedEOF
	}
}
