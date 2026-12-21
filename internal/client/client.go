// Package client connects to a MochiMux server, forwards tty input, and
// writes server output. It does not own layout or ptys.
package client

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"sync"
	"syscall"

	"golang.org/x/term"

	"github.com/IMetZach/daifuku"

	"github.com/IMetZach/mochimux/internal/osc52"
	"github.com/IMetZach/mochimux/internal/protocol"
	"github.com/IMetZach/mochimux/internal/transport"
)

// DetachByte is the Phase 01 hard-coded detach key: Ctrl-\ (FS, 0x1c).
// Prefix-key bindings arrive in Phase 04; detach-client is already a protocol command.
const DetachByte = 0x1c

// Config controls an attach session.
type Config struct {
	Transport transport.Transport
	Endpoint  string
	Session   string
	In        io.Reader
	Out       io.Writer
	Display   Display
	Term      string
	Cols      uint16
	Rows      uint16
	TTY       *os.File
}

type lockedConn struct {
	c  transport.Conn
	mu sync.Mutex
}

func (l *lockedConn) write(msg protocol.Message) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return protocol.Write(l.c, msg)
}

// Attach dials the server, performs the handshake, and runs the attach loop
// until detach, session exit, or error. The tty is restored on every return path.
func Attach(cfg Config) error {
	if cfg.Transport == nil {
		cfg.Transport = transport.Unix{}
	}
	if cfg.In == nil {
		cfg.In = os.Stdin
	}
	if cfg.Out == nil {
		cfg.Out = os.Stdout
	}
	if cfg.Display == nil {
		cfg.Display = &WriterDisplay{W: cfg.Out}
	}
	if cfg.Term == "" {
		cfg.Term = os.Getenv("TERM")
	}
	if cfg.Term == "" {
		cfg.Term = "screen-256color"
	}

	restore := func() {}
	var scr *daifuku.Screen
	useDaifuku := cfg.TTY != nil && term.IsTerminal(int(cfg.TTY.Fd()))
	if useDaifuku {
		fd := int(cfg.TTY.Fd())
		if cfg.Cols == 0 || cfg.Rows == 0 {
			w, h, err := term.GetSize(fd)
			if err == nil {
				cfg.Cols = uint16(w)
				cfg.Rows = uint16(h)
			}
		}
		out := cfg.Out
		if f, ok := cfg.Out.(*os.File); ok {
			out = f
		} else if cfg.TTY != nil {
			out = cfg.TTY
		}
		var err error
		// Presenter strategy: open Daifuku on the client tty only to blit
		// the server's cell grid and to read Events. Pane planes and layout
		// stay on the server.
		scr, err = daifuku.Open(
			daifuku.WithInput(cfg.TTY),
			daifuku.WithOutput(out),
			daifuku.WithGraphics(daifuku.GraphicsNone),
		)
		if err != nil {
			return fmt.Errorf("daifuku: %w", err)
		}
		restore = func() { _ = scr.Close() }
		if cfg.Display == nil || isWriterDisplay(cfg.Display) {
			cfg.Display = NewDaifukuDisplay(scr)
		}
		if w, h := scr.Size(); w > 0 && h > 0 {
			cfg.Cols, cfg.Rows = uint16(w), uint16(h)
		}
	} else if cfg.TTY != nil && term.IsTerminal(int(cfg.TTY.Fd())) {
		fd := int(cfg.TTY.Fd())
		old, err := term.MakeRaw(fd)
		if err != nil {
			return fmt.Errorf("raw mode: %w", err)
		}
		restore = func() { _ = term.Restore(fd, old) }
	}
	defer restore()

	if cfg.Cols == 0 {
		cfg.Cols = 80
	}
	if cfg.Rows == 0 {
		cfg.Rows = 24
	}

	conn, err := cfg.Transport.Dial(cfg.Endpoint)
	if err != nil {
		return fmt.Errorf("connect %s: %w", cfg.Endpoint, err)
	}
	defer conn.Close()
	lc := &lockedConn{c: conn}

	if err := lc.write(protocol.Hello{
		Version: protocol.Version,
		Rows:    cfg.Rows,
		Cols:    cfg.Cols,
		Term:    cfg.Term,
		PID:     os.Getpid(),
		Mode:    protocol.ModeAttach,
		Session: cfg.Session,
	}); err != nil {
		return err
	}
	msg, err := protocol.Read(conn)
	if err != nil {
		return fmt.Errorf("handshake: %w", err)
	}
	switch m := msg.(type) {
	case protocol.HelloOK:
		// attached
	case protocol.HelloReject:
		return fmt.Errorf("server rejected attach: %s", m.Reason)
	default:
		return fmt.Errorf("unexpected handshake reply %T", msg)
	}

	errCh := make(chan error, 3)
	done := make(chan struct{})
	var once sync.Once
	stop := func() { once.Do(func() { close(done) }) }
	defer stop()

	sigCh := make(chan os.Signal, 4)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM, syscall.SIGWINCH, syscall.SIGUSR1)
	defer signal.Stop(sigCh)

	go func() {
		defer recoverClient(errCh)
		for {
			select {
			case <-done:
				return
			case sig := <-sigCh:
				switch sig {
				case syscall.SIGWINCH:
					if cfg.TTY != nil {
						w, h, err := term.GetSize(int(cfg.TTY.Fd()))
						if err == nil {
							_ = lc.write(protocol.Resize{Cols: uint16(w), Rows: uint16(h)})
						}
					}
				case syscall.SIGUSR1:
					_ = lc.write(protocol.Command{Name: "detach-client"})
				default:
					_ = conn.Close()
					errCh <- nil
					return
				}
			}
		}
	}()

	if scr != nil {
		go func() {
			defer recoverClient(errCh)
			for ev := range scr.Events() {
				select {
				case <-done:
					return
				default:
				}
				switch e := ev.(type) {
				case daifuku.KeyEvent:
					if e.Key.IsCtrl('\\') {
						_ = lc.write(protocol.Command{Name: "detach-client"})
						return
					}
					if name := KeyName(e.Key); name != "" {
						if werr := lc.write(protocol.Key{Name: name}); werr != nil {
							errCh <- werr
							return
						}
					}
				case daifuku.PasteEvent:
					if e.Text != "" {
						_ = lc.write(protocol.Input{Data: []byte(e.Text)})
					}
				case daifuku.ResizeEvent:
					_ = lc.write(protocol.Resize{Cols: uint16(e.Width), Rows: uint16(e.Height)})
					_ = cfg.Display.Resize(e.Width, e.Height)
				case daifuku.SignalEvent:
					_ = conn.Close()
					errCh <- nil
					return
				}
			}
		}()
	} else {
		go func() {
			defer recoverClient(errCh)
			buf := make([]byte, 4096)
			for {
				n, err := cfg.In.Read(buf)
				if n > 0 {
					data := buf[:n]
					if i := indexByte(data, DetachByte); i >= 0 {
						if i > 0 {
							_ = lc.write(protocol.Input{Data: append([]byte(nil), data[:i]...)})
						}
						_ = lc.write(protocol.Command{Name: "detach-client"})
						return
					}
					if werr := lc.write(protocol.Input{Data: append([]byte(nil), data...)}); werr != nil {
						errCh <- werr
						return
					}
				}
				if err != nil {
					if errors.Is(err, io.EOF) {
						_ = lc.write(protocol.Command{Name: "detach-client"})
						return
					}
					errCh <- err
					return
				}
			}
		}()
	}

	go func() {
		defer recoverClient(errCh)
		for {
			msg, err := protocol.Read(conn)
			if err != nil {
				errCh <- err
				return
			}
			switch m := msg.(type) {
			case protocol.Output:
				if err := cfg.Display.WriteOutput(m.Data); err != nil {
					errCh <- err
					return
				}
			case protocol.FrameFull:
				if err := cfg.Display.ApplyFull(m); err != nil {
					errCh <- err
					return
				}
			case protocol.FrameDiff:
				if err := cfg.Display.ApplyDiff(m); err != nil {
					errCh <- err
					return
				}
			case protocol.Cursor:
				if err := cfg.Display.ApplyCursor(m); err != nil {
					errCh <- err
					return
				}
			case protocol.Clipboard:
				// The client owns the outer tty, so it emits OSC 52.
				// An oversize payload is skipped; paste-buffer still works.
				if err := EmitClipboard(cfg.Out, m.Text); err != nil {
					errCh <- err
					return
				}
			case protocol.Layout:
				// The server owns geometry. The client does not compute splits.
			case protocol.SessionList:
				// Control-mode listing; attach ignores it.
			case protocol.Detach:
				errCh <- nil
				return
			case protocol.Exit:
				if m.Reason != "" {
					_, _ = fmt.Fprintf(cfg.Out, "\r\n[%s]\r\n", m.Reason)
				}
				errCh <- nil
				return
			case protocol.CommandResult:
				// detach-client ack; Detach follows
			case protocol.Error:
				errCh <- errors.New(m.Message)
				return
			default:
				errCh <- fmt.Errorf("unexpected message %T", msg)
				return
			}
		}
	}()

	err = <-errCh
	stop()
	_ = conn.Close()
	if err == nil || errors.Is(err, io.EOF) || errors.Is(err, io.ErrClosedPipe) || errors.Is(err, net.ErrClosed) || errors.Is(err, syscall.ECONNRESET) {
		return nil
	}
	return err
}

// EmitClipboard writes an OSC 52 sequence for text to the outer terminal.
// It does nothing when text is empty or longer than the OSC 52 cap.
func EmitClipboard(w io.Writer, text string) error {
	frame, ok := osc52.Encode(text)
	if !ok || w == nil {
		return nil
	}
	_, err := w.Write(frame)
	return err
}

// recoverClient keeps a Daifuku screen from being abandoned when a client
// goroutine panics. Attach's deferred Close still runs on the returned error.
// The client never calls os.Exit while that screen is open.
func recoverClient(errCh chan<- error) {
	rec := recover()
	if rec == nil {
		return
	}
	select {
	case errCh <- fmt.Errorf("client panic: %v", rec):
	default:
	}
}

func isWriterDisplay(d Display) bool {
	_, ok := d.(*WriterDisplay)
	return ok
}

func indexByte(b []byte, c byte) int {
	for i, v := range b {
		if v == c {
			return i
		}
	}
	return -1
}

// Control sends a single command on a control connection and returns the result text.
func Control(tr transport.Transport, endpoint string, cmd protocol.Command) (protocol.CommandResult, error) {
	if tr == nil {
		tr = transport.Unix{}
	}
	conn, err := tr.Dial(endpoint)
	if err != nil {
		return protocol.CommandResult{}, fmt.Errorf("connect %s: %w", endpoint, err)
	}
	defer conn.Close()

	if err := protocol.Write(conn, protocol.Hello{
		Version: protocol.Version,
		PID:     os.Getpid(),
		Mode:    protocol.ModeControl,
	}); err != nil {
		return protocol.CommandResult{}, err
	}
	msg, err := protocol.Read(conn)
	if err != nil {
		return protocol.CommandResult{}, err
	}
	switch m := msg.(type) {
	case protocol.HelloOK:
	case protocol.HelloReject:
		return protocol.CommandResult{}, fmt.Errorf("server rejected control connection: %s", m.Reason)
	default:
		return protocol.CommandResult{}, fmt.Errorf("unexpected handshake reply %T", msg)
	}
	if err := protocol.Write(conn, cmd); err != nil {
		return protocol.CommandResult{}, err
	}
	msg, err = protocol.Read(conn)
	if err != nil {
		return protocol.CommandResult{}, err
	}
	switch m := msg.(type) {
	case protocol.CommandResult:
		return m, nil
	case protocol.SessionList:
		return protocol.CommandResult{OK: true, Text: protocol.FormatSessionList(m)}, nil
	default:
		return protocol.CommandResult{}, fmt.Errorf("unexpected command reply %T", msg)
	}
}
