// Package server accepts clients, owns sessions and ptys, and stays alive
// across client detach until it is explicitly asked to exit or the last
// session ends.
package server

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/IMetZach/mochimux/internal/paths"
	"github.com/IMetZach/mochimux/internal/protocol"
	"github.com/IMetZach/mochimux/internal/ptyx"
	"github.com/IMetZach/mochimux/internal/transport"
)

const replayLimit = 64 << 10

// Config controls a server process.
type Config struct {
	SocketPath string
	Foreground bool
	Logger     *log.Logger
	Shell      string
}

// Server is the multiplexer process state. Sessions are stored in a map so
// later phases can add windows and panes without replacing the process model.
type Server struct {
	cfg Config
	tr  transport.Transport
	ln  transport.Listener
	log *log.Logger

	mu       sync.Mutex
	sessions map[string]*session
	lastUsed string
	nextID   int
	closing  bool

	wg     sync.WaitGroup
	stopCh chan struct{}
}

type session struct {
	id   string
	name string
	pty  *ptyx.Session

	mu      sync.Mutex
	clients map[*peer]struct{}
	replay  []byte
	closed  bool
}

type peer struct {
	conn transport.Conn
	wmu  sync.Mutex
}

func (c *peer) write(msg protocol.Message) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	return protocol.Write(c.conn, msg)
}

// Run listens on the Unix socket and serves until shutdown.
func Run(cfg Config) error {
	if cfg.SocketPath == "" {
		p, err := paths.SocketPath("")
		if err != nil {
			return err
		}
		cfg.SocketPath = p
	}
	if err := paths.EnsureSocketDir(cfg.SocketPath); err != nil {
		return err
	}
	logger := cfg.Logger
	if logger == nil {
		logger = log.New(os.Stderr, "mochimux: ", log.LstdFlags)
	}
	if err := prepareSocket(cfg.SocketPath, logger); err != nil {
		return err
	}

	s := &Server{
		cfg:      cfg,
		tr:       transport.Unix{},
		log:      logger,
		sessions: make(map[string]*session),
		stopCh:   make(chan struct{}),
	}
	ln, err := s.tr.Listen(cfg.SocketPath)
	if err != nil {
		return err
	}
	s.ln = ln
	if err := writePID(cfg.SocketPath); err != nil {
		_ = ln.Close()
		return err
	}
	defer s.cleanup()

	s.log.Printf("listening on %s", cfg.SocketPath)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)
	go func() {
		select {
		case <-sigCh:
			s.Shutdown()
		case <-s.stopCh:
		}
	}()

	for {
		conn, err := ln.Accept()
		if err != nil {
			select {
			case <-s.stopCh:
				s.wg.Wait()
				return nil
			default:
				if s.isClosing() {
					s.wg.Wait()
					return nil
				}
				s.log.Printf("accept: %v", err)
				continue
			}
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.handle(conn)
		}()
	}
}

func (s *Server) isClosing() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closing
}

// Shutdown stops the accept loop, kills sessions, and unlinks the socket.
func (s *Server) Shutdown() {
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return
	}
	s.closing = true
	sessions := make([]*session, 0, len(s.sessions))
	for _, sess := range s.sessions {
		sessions = append(sessions, sess)
	}
	s.sessions = make(map[string]*session)
	ln := s.ln
	s.mu.Unlock()

	close(s.stopCh)
	if ln != nil {
		_ = ln.Close()
	}
	for _, sess := range sessions {
		s.closeSession(sess, "server shutting down")
	}
}

func (s *Server) cleanup() {
	_ = os.Remove(s.cfg.SocketPath)
	_ = os.Remove(paths.PIDPath(s.cfg.SocketPath))
}

func (s *Server) handle(conn transport.Conn) {
	defer conn.Close()
	cl := &peer{conn: conn}

	msg, err := protocol.Read(conn)
	if err != nil {
		if !errors.Is(err, io.EOF) {
			s.log.Printf("handshake read: %v", err)
		}
		return
	}
	hello, ok := msg.(protocol.Hello)
	if !ok {
		_ = cl.write(protocol.Error{Message: "expected hello"})
		return
	}
	if hello.Version != protocol.Version {
		_ = cl.write(protocol.HelloReject{Reason: fmt.Sprintf("unsupported protocol version %d", hello.Version)})
		return
	}

	mode := hello.Mode
	if mode == "" {
		mode = protocol.ModeAttach
	}

	switch mode {
	case protocol.ModeControl:
		_ = cl.write(protocol.HelloOK{Version: protocol.Version, Session: s.currentName(), SessionID: s.currentName()})
		s.serveControl(cl)
	case protocol.ModeAttach:
		sess, err := s.sessionForAttach(hello.Session)
		if err != nil {
			_ = cl.write(protocol.HelloReject{Reason: err.Error()})
			return
		}
		if err := cl.write(protocol.HelloOK{Version: protocol.Version, Session: sess.name, SessionID: sess.id}); err != nil {
			return
		}
		s.attach(cl, sess, hello)
	default:
		_ = cl.write(protocol.HelloReject{Reason: "unknown hello mode"})
	}
}

func (s *Server) currentName() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastUsed
}

func (s *Server) sessionForAttach(name string) (*session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if name == "" {
		name = s.lastUsed
	}
	if name == "" {
		return nil, errors.New("no sessions")
	}
	sess, ok := s.sessions[name]
	if !ok {
		return nil, fmt.Errorf("session %q not found", name)
	}
	s.lastUsed = name
	return sess, nil
}

func (s *Server) serveControl(cl *peer) {
	for {
		msg, err := protocol.Read(cl.conn)
		if err != nil {
			return
		}
		cmd, ok := msg.(protocol.Command)
		if !ok {
			_ = cl.write(protocol.Error{Message: "expected command"})
			return
		}
		result, shutdown := s.dispatch(cmd, nil)
		_ = cl.write(result)
		if shutdown {
			s.Shutdown()
			return
		}
	}
}

func (s *Server) attach(cl *peer, sess *session, hello protocol.Hello) {
	if hello.Cols > 0 && hello.Rows > 0 {
		_ = sess.pty.Resize(hello.Cols, hello.Rows)
	}
	sess.mu.Lock()
	if sess.closed {
		sess.mu.Unlock()
		_ = cl.write(protocol.Exit{Reason: "session ended"})
		return
	}
	sess.clients[cl] = struct{}{}
	replay := append([]byte(nil), sess.replay...)
	sess.mu.Unlock()

	defer s.detachClient(sess, cl)

	if len(replay) > 0 {
		if err := cl.write(protocol.Output{Data: replay}); err != nil {
			return
		}
	}

	for {
		msg, err := protocol.Read(cl.conn)
		if err != nil {
			return
		}
		switch m := msg.(type) {
		case protocol.Input:
			if _, err := sess.pty.Write(m.Data); err != nil {
				return
			}
		case protocol.Resize:
			_ = sess.pty.Resize(m.Cols, m.Rows)
		case protocol.Command:
			result, shutdown := s.dispatch(m, sess)
			_ = cl.write(result)
			if m.Name == "detach-client" && result.OK {
				_ = cl.write(protocol.Detach{Reason: "client request"})
				return
			}
			if shutdown {
				s.Shutdown()
				return
			}
		default:
			_ = cl.write(protocol.Error{Message: "unexpected message"})
			return
		}
	}
}

func (s *Server) detachClient(sess *session, cl *peer) {
	sess.mu.Lock()
	delete(sess.clients, cl)
	sess.mu.Unlock()
}

func (s *Server) dispatch(cmd protocol.Command, attached *session) (protocol.CommandResult, bool) {
	switch cmd.Name {
	case "detach-client":
		if attached == nil {
			return protocol.CommandResult{OK: false, Error: "not attached"}, false
		}
		return protocol.CommandResult{OK: true}, false
	case "list-sessions":
		return protocol.CommandResult{OK: true, Text: s.listSessions()}, false
	case "kill-server":
		return protocol.CommandResult{OK: true, Text: "server shutting down"}, true
	case "new-session":
		name := ""
		if len(cmd.Args) > 0 {
			name = cmd.Args[0]
		}
		sess, err := s.createSession(name)
		if err != nil {
			return protocol.CommandResult{OK: false, Error: err.Error()}, false
		}
		return protocol.CommandResult{OK: true, Text: sess.name}, false
	case "has-session":
		s.mu.Lock()
		n := len(s.sessions)
		s.mu.Unlock()
		if n == 0 {
			return protocol.CommandResult{OK: false, Error: "no sessions"}, false
		}
		return protocol.CommandResult{OK: true, Text: s.currentName()}, false
	default:
		return protocol.CommandResult{OK: false, Error: fmt.Sprintf("unknown command %q", cmd.Name)}, false
	}
}

func (s *Server) listSessions() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.sessions) == 0 {
		return ""
	}
	// Stable numeric order when names are integers; otherwise map order is fine
	// for Phase 01's small set. Sort by insertion id via nextID names.
	names := make([]string, 0, len(s.sessions))
	for i := 0; i < s.nextID; i++ {
		name := strconv.Itoa(i)
		if _, ok := s.sessions[name]; ok {
			names = append(names, name)
		}
	}
	for name := range s.sessions {
		found := false
		for _, n := range names {
			if n == name {
				found = true
				break
			}
		}
		if !found {
			names = append(names, name)
		}
	}
	var b strings.Builder
	for i, name := range names {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "%s: 1 panes", name)
	}
	return b.String()
}

func (s *Server) createSession(name string) (*session, error) {
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return nil, errors.New("server is shutting down")
	}
	if name == "" {
		name = strconv.Itoa(s.nextID)
	}
	if _, exists := s.sessions[name]; exists {
		s.mu.Unlock()
		return nil, fmt.Errorf("session %q already exists", name)
	}
	id := name
	s.mu.Unlock()

	shell := s.cfg.Shell
	if shell == "" {
		shell = ptyx.DefaultShell()
	}
	p, err := ptyx.Start(ptyx.Options{Command: shell, Cols: 80, Rows: 24})
	if err != nil {
		return nil, err
	}

	sess := &session{
		id:      id,
		name:    name,
		pty:     p,
		clients: make(map[*peer]struct{}),
	}

	s.mu.Lock()
	if _, exists := s.sessions[name]; exists {
		s.mu.Unlock()
		_ = p.Close()
		return nil, fmt.Errorf("session %q already exists", name)
	}
	s.sessions[name] = sess
	s.lastUsed = name
	if n, err := strconv.Atoi(name); err == nil && n >= s.nextID {
		s.nextID = n + 1
	}
	s.mu.Unlock()

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.pumpPTY(sess)
	}()
	return sess, nil
}

func (s *Server) pumpPTY(sess *session) {
	buf := make([]byte, 32*1024)
	for {
		n, err := sess.pty.Read(buf)
		if n > 0 {
			chunk := append([]byte(nil), buf[:n]...)
			s.broadcast(sess, chunk)
		}
		if err != nil {
			break
		}
	}
	_ = sess.pty.Wait()
	s.sessionEnded(sess, "shell exited")
}

func (s *Server) broadcast(sess *session, chunk []byte) {
	sess.mu.Lock()
	sess.replay = append(sess.replay, chunk...)
	if len(sess.replay) > replayLimit {
		sess.replay = append([]byte(nil), sess.replay[len(sess.replay)-replayLimit:]...)
	}
	clients := make([]*peer, 0, len(sess.clients))
	for cl := range sess.clients {
		clients = append(clients, cl)
	}
	sess.mu.Unlock()

	for _, cl := range clients {
		_ = cl.write(protocol.Output{Data: chunk})
	}
}

func (s *Server) sessionEnded(sess *session, reason string) {
	s.mu.Lock()
	if _, ok := s.sessions[sess.name]; ok {
		delete(s.sessions, sess.name)
		if s.lastUsed == sess.name {
			s.lastUsed = ""
			for name := range s.sessions {
				s.lastUsed = name
				break
			}
		}
	}
	remaining := len(s.sessions)
	closing := s.closing
	s.mu.Unlock()

	s.closeSession(sess, reason)
	if remaining == 0 && !closing {
		s.Shutdown()
	}
}

func (s *Server) closeSession(sess *session, reason string) {
	sess.mu.Lock()
	if sess.closed {
		sess.mu.Unlock()
		return
	}
	sess.closed = true
	clients := make([]*peer, 0, len(sess.clients))
	for cl := range sess.clients {
		clients = append(clients, cl)
	}
	sess.clients = make(map[*peer]struct{})
	sess.mu.Unlock()

	for _, cl := range clients {
		_ = cl.write(protocol.Exit{Reason: reason})
		_ = cl.conn.Close()
	}
	if sess.pty != nil {
		_ = sess.pty.Close()
	}
}

func prepareSocket(path string, logger *log.Logger) error {
	_, err := os.Stat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	conn, err := net.DialTimeout("unix", path, 300*time.Millisecond)
	if err == nil {
		_ = conn.Close()
		return fmt.Errorf("server already running on %s", path)
	}
	if pidAlive(paths.PIDPath(path)) {
		return fmt.Errorf("server already running on %s", path)
	}
	logger.Printf("removing stale socket %s", path)
	_ = os.Remove(path)
	_ = os.Remove(paths.PIDPath(path))
	return nil
}

func writePID(socketPath string) error {
	return os.WriteFile(paths.PIDPath(socketPath), []byte(strconv.Itoa(os.Getpid())+"\n"), 0o600)
}

func pidAlive(pidPath string) bool {
	b, err := os.ReadFile(pidPath)
	if err != nil {
		return false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 0 {
		return false
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return proc.Signal(syscall.Signal(0)) == nil
}

// Alive reports whether a server is accepting connections on socketPath.
func Alive(socketPath string) bool {
	c, err := transport.Unix{}.Dial(socketPath)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// StartBackground execs this binary as a detached server.
func StartBackground(socketPath string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := paths.EnsureSocketDir(socketPath); err != nil {
		return err
	}
	logPath := paths.LogPath()
	if err := os.MkdirAll(filepath.Dir(logPath), 0o700); err != nil {
		return err
	}
	logf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, "-S", socketPath, "server", "-D")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdin = nil
	cmd.Stdout = logf
	cmd.Stderr = logf
	if err := cmd.Start(); err != nil {
		_ = logf.Close()
		return err
	}
	_ = logf.Close()
	return cmd.Process.Release()
}

// WaitReady polls until the server accepts a connection or timeout elapses.
func WaitReady(socketPath string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var last error
	for time.Now().Before(deadline) {
		c, err := transport.Unix{}.Dial(socketPath)
		if err == nil {
			_ = c.Close()
			return nil
		}
		last = err
		time.Sleep(20 * time.Millisecond)
	}
	if last == nil {
		last = errors.New("timeout")
	}
	return fmt.Errorf("server did not become ready: %w", last)
}

// EnsureRunning starts a background server if none is listening.
func EnsureRunning(socketPath string) error {
	if Alive(socketPath) {
		return nil
	}
	if err := StartBackground(socketPath); err != nil {
		return err
	}
	return WaitReady(socketPath, 3*time.Second)
}
