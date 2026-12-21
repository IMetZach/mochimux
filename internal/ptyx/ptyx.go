// Package ptyx allocates a pty, starts a child process, and exposes
// master I/O, resize, pid, and wait. The spawn API accepts an explicit
// environment. When that environment carries MOCHIMUX_PANE_PID=0, Start
// fills in the child PID before the pane command runs.
package ptyx

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/creack/pty"

	"github.com/IMetZach/mochimux/internal/paneenv"
)

const (
	defaultCols = 80
	defaultRows = 24
	defaultTerm = "screen-256color"
)

// Options control pty spawn.
type Options struct {
	Command string
	Args    []string
	Env     []string
	Dir     string
	Cols    uint16
	Rows    uint16
	Term    string
}

// Session is a live pty and its child process.
type Session struct {
	mu     sync.Mutex
	master *os.File
	cmd    *exec.Cmd
	closed bool

	waitOnce sync.Once
	waitErr  error
	waitCh   chan struct{}
}

// DefaultShell returns $SHELL or /bin/sh.
func DefaultShell() string {
	if sh := os.Getenv("SHELL"); sh != "" {
		return sh
	}
	return "/bin/sh"
}

// Start allocates a pty and starts the child. If Command is empty, DefaultShell is used.
func Start(opts Options) (*Session, error) {
	if opts.Command == "" {
		opts.Command = DefaultShell()
	}
	if opts.Cols == 0 {
		opts.Cols = defaultCols
	}
	if opts.Rows == 0 {
		opts.Rows = defaultRows
	}
	if opts.Term == "" {
		opts.Term = defaultTerm
	}

	env := withTerm(opts.Env, opts.Term)
	command, args := opts.Command, opts.Args
	// The child PID is unknown until fork. A short POSIX wrapper exports
	// $$ and execs the real pane command, which keeps the same PID.
	if paneenv.NeedsPanePID(env) {
		command, args = wrapPanePID(command, args)
	}

	cmd := exec.Command(command, args...)
	cmd.Dir = opts.Dir
	cmd.Env = env

	master, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: opts.Cols, Rows: opts.Rows})
	if err != nil {
		return nil, fmt.Errorf("pty start: %w", err)
	}

	s := &Session{
		master: master,
		cmd:    cmd,
		waitCh: make(chan struct{}),
	}
	go s.reap()
	return s, nil
}

// wrapPanePID runs command through /bin/sh so MOCHIMUX_PANE_PID is the
// process that owns the pty slave. exec keeps that PID.
func wrapPanePID(command string, args []string) (string, []string) {
	wrapped := make([]string, 0, 3+len(args))
	wrapped = append(wrapped, "-c", `export MOCHIMUX_PANE_PID=$$; exec "$0" "$@"`, command)
	wrapped = append(wrapped, args...)
	return "/bin/sh", wrapped
}

func withTerm(env []string, term string) []string {
	if env == nil {
		env = os.Environ()
	}
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, e := range env {
		if len(e) >= 5 && e[:5] == "TERM=" {
			out = append(out, "TERM="+term)
			replaced = true
			continue
		}
		out = append(out, e)
	}
	if !replaced {
		out = append(out, "TERM="+term)
	}
	return out
}

func (s *Session) reap() {
	s.waitOnce.Do(func() {
		s.waitErr = s.cmd.Wait()
		close(s.waitCh)
	})
}

func (s *Session) file() *os.File {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.master
}

// Read reads from the pty master.
func (s *Session) Read(p []byte) (int, error) {
	f := s.file()
	if f == nil {
		return 0, os.ErrClosed
	}
	return f.Read(p)
}

// Write writes to the pty master.
func (s *Session) Write(p []byte) (int, error) {
	f := s.file()
	if f == nil {
		return 0, os.ErrClosed
	}
	return f.Write(p)
}

// Resize propagates window size with TIOCSWINSZ.
func (s *Session) Resize(cols, rows uint16) error {
	if cols == 0 {
		cols = defaultCols
	}
	if rows == 0 {
		rows = defaultRows
	}
	f := s.file()
	if f == nil {
		return os.ErrClosed
	}
	return pty.Setsize(f, &pty.Winsize{Cols: cols, Rows: rows})
}

// ForegroundCommand returns the foreground process name on the pty, or "".
func (s *Session) ForegroundCommand() string {
	f := s.file()
	if f == nil {
		return ""
	}
	var pgrp int32
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), syscall.TIOCGPGRP, uintptr(unsafe.Pointer(&pgrp)))
	if errno != 0 || pgrp <= 0 {
		return ""
	}
	b, err := os.ReadFile("/proc/" + strconv.Itoa(int(pgrp)) + "/comm")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// CommandName is the basename of the spawned command, used as a fallback title.
func CommandName(command string) string {
	if command == "" {
		return "sh"
	}
	return filepath.Base(command)
}

// Pid is the child process id.
func (s *Session) Pid() int {
	if s.cmd.Process == nil {
		return 0
	}
	return s.cmd.Process.Pid
}

// Wait blocks until the child exits.
func (s *Session) Wait() error {
	<-s.waitCh
	return s.waitErr
}

// Done is closed when the child has been reaped.
func (s *Session) Done() <-chan struct{} {
	return s.waitCh
}

// Close closes the master and reaps the child. It is safe to call more than once.
func (s *Session) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		_ = s.Wait()
		return nil
	}
	s.closed = true
	f := s.master
	s.master = nil
	s.mu.Unlock()

	var err error
	if f != nil {
		err = f.Close()
	}
	if s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
	}
	_ = s.Wait()
	return err
}
