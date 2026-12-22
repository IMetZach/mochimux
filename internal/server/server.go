// Package server accepts clients, owns sessions and ptys, and stays alive
// across client detach until kill-server or the last session ends.
//
// Last-session policy (Phase 02): when the last session is destroyed the
// server exits, matching Phase 01. tmux stays up with zero sessions; either
// choice is allowed. kill-server always works.
//
// Window indices are stable: killing a window does not renumber the others.
//
// Shared view: every client attached to a session sees the same current
// window, active pane, and layout. Input from any attached client goes to
// that active pane. There is no per-client active pane in v1.
//
// Copy mode is per client. One attached client can scroll that pane's
// history while another keeps typing into the live pty. The copy-mode
// viewport is painted with Daifuku onto the pane plane for that client only.
//
// Size: the session content size is the minimum width and height among
// attached clients after reserving chrome (status bar, opposite window
// list bar, or left/right sidebar). A larger client will letterbox. Zero
// attached clients keep the last size; ptys are never shrunk to 0×0.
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

	"github.com/IMetZach/mochimux/internal/config"
	"github.com/IMetZach/mochimux/internal/keys"
	"github.com/IMetZach/mochimux/internal/layout"
	"github.com/IMetZach/mochimux/internal/notify"
	"github.com/IMetZach/mochimux/internal/paneenv"
	"github.com/IMetZach/mochimux/internal/paste"
	"github.com/IMetZach/mochimux/internal/paths"
	"github.com/IMetZach/mochimux/internal/protocol"
	"github.com/IMetZach/mochimux/internal/ptyx"
	"github.com/IMetZach/mochimux/internal/render"
	"github.com/IMetZach/mochimux/internal/session"
	"github.com/IMetZach/mochimux/internal/status"
	"github.com/IMetZach/mochimux/internal/transport"
	"github.com/IMetZach/mochimux/internal/vt"
)

// Config controls a server process.
type Config struct {
	SocketPath string
	ConfigPath string
	Foreground bool
	Logger     *log.Logger
	Shell      string
	Options    session.Options
	Render     config.Render
	File       *config.File
	// Now, if set, is the clock used for notification playback. Tests
	// inject a fake clock; production leaves it nil and uses time.Now.
	Now func() time.Time
}

// Server is the multiplexer process state.
type Server struct {
	cfg    Config
	tr     transport.Transport
	ln     transport.Listener
	log    *log.Logger
	opts   session.Options
	render config.Render
	comp   *render.Compositor
	conf   *config.File

	mu       sync.Mutex
	sessions map[string]*liveSession
	panes    map[session.PaneID]*session.Pane
	owner    map[session.PaneID]paneOwner
	alloc    session.Allocator
	lastUsed string
	nextID   int
	closing  bool
	messages []string

	wg     sync.WaitGroup
	stopCh chan struct{}

	notifyPath    string
	notifyLn      transport.Listener
	notes         *notify.Queue
	play          notify.Playback
	manualPlaying bool

	buffers *paste.Stack
}

type paneOwner struct {
	session string
	window  int
}

type liveSession struct {
	*session.Session
	clients map[*peer]clientSize
	closed  bool
}

type clientSize struct {
	cols uint16
	rows uint16
}

type peer struct {
	conn     transport.Conn
	wmu      sync.Mutex
	attached bool
	sess     string
	cols     uint16
	rows     uint16
	last     render.Grid
	haveLast bool

	machine  *keys.Machine
	pending  []byte
	overlay  overlayKind
	prompt   string
	flash    string
	detached bool

	copy copyView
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
	notifyPath := paths.NotifyPath(cfg.SocketPath)
	if err := prepareSocket(notifyPath, logger); err != nil {
		return err
	}

	loaded := cfg.File
	if loaded == nil {
		var err error
		loaded, err = config.Ensure(cfg.ConfigPath)
		if err != nil {
			return err
		}
	}
	opts := cfg.Options
	if opts == (session.Options{}) {
		opts = session.DefaultOptions()
	}
	opts.DefaultCommand = loaded.DefaultCommand
	opts.DefaultShell = loaded.DefaultShell
	opts.AutomaticRename = loaded.AutomaticRename
	opts.RemainOnExit = loaded.RemainOnExit
	rnd := cfg.Render
	if rnd == (config.Render{}) {
		rnd = loaded.Render()
	}
	rnd = rnd.Normalize()
	opts.PaneBorder = rnd.PaneBorder
	opts.PaneBorderStyle = rnd.PaneBorderStyle
	if !rnd.BordersEnabled() {
		opts.PaneBorder = false
	}

	comp, err := render.New()
	if err != nil {
		return err
	}

	s := &Server{
		cfg:        cfg,
		tr:         transport.Unix{},
		log:        logger,
		opts:       opts,
		render:     rnd,
		comp:       comp,
		conf:       loaded,
		sessions:   make(map[string]*liveSession),
		panes:      make(map[session.PaneID]*session.Pane),
		owner:      make(map[session.PaneID]paneOwner),
		stopCh:     make(chan struct{}),
		notifyPath: notifyPath,
		notes:      notify.NewQueue(loaded.NotifyMaxQueue),
		buffers:    &paste.Stack{},
	}
	nln, err := s.tr.Listen(notifyPath)
	if err != nil {
		comp.Close()
		return err
	}
	s.notifyLn = nln
	ln, err := s.tr.Listen(cfg.SocketPath)
	if err != nil {
		_ = nln.Close()
		comp.Close()
		return err
	}
	s.ln = ln
	if err := writePID(cfg.SocketPath); err != nil {
		_ = ln.Close()
		_ = nln.Close()
		comp.Close()
		return err
	}
	defer s.cleanup()
	defer comp.Close()

	go s.clockLoop()
	go s.notifyLoop()
	go s.notifyTickLoop()

	s.log.Printf("listening on %s", cfg.SocketPath)
	s.log.Printf("notify socket %s", notifyPath)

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
	sessions := make([]*liveSession, 0, len(s.sessions))
	for _, sess := range s.sessions {
		sessions = append(sessions, sess)
	}
	s.sessions = make(map[string]*liveSession)
	ln := s.ln
	nln := s.notifyLn
	s.mu.Unlock()

	close(s.stopCh)
	if ln != nil {
		_ = ln.Close()
	}
	if nln != nil {
		_ = nln.Close()
	}
	for _, sess := range sessions {
		s.closeSession(sess, "server shutting down")
	}
}

func (s *Server) cleanup() {
	_ = os.Remove(s.cfg.SocketPath)
	_ = os.Remove(paths.PIDPath(s.cfg.SocketPath))
	if s.notifyPath != "" {
		_ = os.Remove(s.notifyPath)
	}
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
		if err := cl.write(protocol.HelloOK{Version: protocol.Version, Session: sess.Name, SessionID: sess.Name}); err != nil {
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

func (s *Server) sessionForAttach(name string) (*liveSession, error) {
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
		out := s.dispatch(cl, cmd)
		if out.list != nil {
			_ = cl.write(*out.list)
		} else {
			_ = cl.write(out.result)
		}
		if out.shutdown {
			s.Shutdown()
			return
		}
	}
}

func (s *Server) attach(cl *peer, sess *liveSession, hello protocol.Hello) {
	cols, rows := hello.Cols, hello.Rows
	if cols == 0 {
		cols = 80
	}
	if rows == 0 {
		rows = 24
	}
	cl.cols, cl.rows = cols, rows
	cl.attached = true
	cl.sess = sess.Name
	s.initClientInput(cl)

	s.mu.Lock()
	if sess.closed {
		s.mu.Unlock()
		_ = cl.write(protocol.Exit{Reason: "session ended"})
		return
	}
	sess.clients[cl] = clientSize{cols: cols, rows: rows}
	s.recomputeSizeLocked(sess)
	s.relayoutLocked(sess)
	layoutMsg := s.layoutMessageLocked(sess)
	s.mu.Unlock()

	defer s.detachClient(sess, cl)

	if err := cl.write(layoutMsg); err != nil {
		return
	}
	s.sendFrame(sess, cl, true)

	for {
		msg, err := protocol.Read(cl.conn)
		if err != nil {
			return
		}
		switch m := msg.(type) {
		case protocol.Input:
			if err := s.handleClientInput(sess, cl, m.Data); err != nil {
				return
			}
			if cl.detached {
				return
			}
		case protocol.Key:
			if err := s.handleClientKey(sess, cl, m.Name); err != nil {
				return
			}
			if cl.detached {
				return
			}
		case protocol.Resize:
			s.resizeClient(sess, cl, m.Cols, m.Rows)
		case protocol.Command:
			out := s.dispatch(cl, m)
			if out.list != nil {
				_ = cl.write(*out.list)
			} else {
				_ = cl.write(out.result)
			}
			if m.Name == "detach-client" && out.result.OK {
				_ = cl.write(protocol.Detach{Reason: "client request"})
				return
			}
			if out.shutdown {
				s.Shutdown()
				return
			}
			if cl.overlay != overlayNone || m.Name == "copy-mode" || m.Name == "paste-buffer" || m.Name == "list-buffers" {
				s.sendFrame(sess, cl, true)
			}
		default:
			_ = cl.write(protocol.Error{Message: "unexpected message"})
			return
		}
	}
}

func (s *Server) writeActive(sess *liveSession, data []byte) error {
	s.mu.Lock()
	win := sess.CurrentWindow()
	var pty *ptyx.Session
	if win != nil {
		if p := s.panes[win.Active]; p != nil && !p.Dead {
			pty = p.PTY
		}
	}
	s.mu.Unlock()
	if pty == nil {
		return nil
	}
	_, err := pty.Write(data)
	return err
}

func (s *Server) resizeClient(sess *liveSession, cl *peer, cols, rows uint16) {
	if cols == 0 || rows == 0 {
		return
	}
	s.mu.Lock()
	if sess.closed {
		s.mu.Unlock()
		return
	}
	cl.cols, cl.rows = cols, rows
	if _, ok := sess.clients[cl]; ok {
		sess.clients[cl] = clientSize{cols: cols, rows: rows}
	}
	s.recomputeSizeLocked(sess)
	s.relayoutLocked(sess)
	s.mu.Unlock()
	s.broadcastLayout(sess)
	s.broadcastFrames(sess, true)
}

func (s *Server) detachClient(sess *liveSession, cl *peer) {
	s.mu.Lock()
	delete(sess.clients, cl)
	if !sess.closed {
		s.recomputeSizeLocked(sess)
		s.relayoutLocked(sess)
	}
	closed := sess.closed
	s.mu.Unlock()
	if !closed {
		s.broadcastLayout(sess)
		s.broadcastFrames(sess, true)
	}
}

func (s *Server) recomputeSizeLocked(sess *liveSession) {
	if len(sess.clients) == 0 {
		return
	}
	minC, minR := 0, 0
	for _, sz := range sess.clients {
		c, r := int(sz.cols), int(sz.rows)
		if c <= 0 {
			c = 80
		}
		if r <= 0 {
			r = 24
		}
		if minC == 0 || c < minC {
			minC = c
		}
		if minR == 0 || r < minR {
			minR = r
		}
	}
	sess.ClientCols, sess.ClientRows = minC, minR
	content := s.contentAreaLocked(sess, minC, minR)
	sess.Cols, sess.Rows = content.Width, content.Height
}

func (s *Server) reservationLocked(sess *liveSession, cols, rows int) layout.Reservation {
	cfg := s.render.Normalize()
	show := cfg.StatusWindows && !strings.Contains(cfg.StatusFormat, "#{window_list}")
	side := 0
	if show && (cfg.StatusWindowsPosition == "left" || cfg.StatusWindowsPosition == "right") {
		side = status.SidebarWidth(statusWindowsLocked(sess), status.Context{
			WindowFormat:        cfg.StatusWindowFormat,
			WindowCurrentFormat: cfg.StatusWindowCurrentFormat,
		}, cfg.StatusWindowFormat, cfg.StatusWindowCurrentFormat, cfg.StatusWindowsMaxWidth, cols)
	}
	return layout.ReservationForChrome(layout.Chrome{
		StatusPosition:  cfg.StatusPosition,
		WindowsPosition: cfg.StatusWindowsPosition,
		ShowWindows:     show,
		SidebarWidth:    side,
	})
}

func (s *Server) contentAreaLocked(sess *liveSession, cols, rows int) layout.ContentRect {
	return s.reservationLocked(sess, cols, rows).Content(cols, rows)
}

func (s *Server) windowGeomLocked(sess *liveSession, win *session.Window) layout.Geom {
	if sess == nil || win == nil {
		return layout.Geom{}
	}
	area := s.contentAreaLocked(sess, sess.ClientCols, sess.ClientRows)
	if area.Width < 1 {
		area.Width = sess.Cols
	}
	if area.Height < 1 {
		area.Height = sess.Rows
	}
	opt := session.LayoutOptions(s.opts)
	var g layout.Geom
	if win.Zoomed {
		g = layout.ZoomGeom(uint32(win.Active), sess.Cols, sess.Rows)
	} else if win.Layout != nil {
		g, _ = layout.Compute(win.Layout, sess.Cols, sess.Rows, opt)
	}
	return layout.PlaceIn(g, area)
}

func (s *Server) relayoutLocked(sess *liveSession) {
	if sess == nil {
		return
	}
	if sess.ClientCols > 0 && sess.ClientRows > 0 {
		s.recomputeSizeLocked(sess)
		if len(sess.clients) == 0 {
			area := s.contentAreaLocked(sess, sess.ClientCols, sess.ClientRows)
			sess.Cols, sess.Rows = area.Width, area.Height
		}
	}
	win := sess.CurrentWindow()
	if win == nil || win.Layout == nil {
		return
	}
	s.autoRenameLocked(win)
	if sess.ClientCols > 0 && sess.ClientRows > 0 {
		s.recomputeSizeLocked(sess)
		if len(sess.clients) == 0 {
			area := s.contentAreaLocked(sess, sess.ClientCols, sess.ClientRows)
			sess.Cols, sess.Rows = area.Width, area.Height
		}
	}
	opt := session.LayoutOptions(s.opts)
	var g layout.Geom
	var err error
	if win.Zoomed {
		g = layout.ZoomGeom(uint32(win.Active), sess.Cols, sess.Rows)
	} else {
		g, err = layout.Compute(win.Layout, sess.Cols, sess.Rows, opt)
		if err != nil {
			s.log.Printf("layout %s:%d: %v", sess.Name, win.Index, err)
			return
		}
	}
	for id, r := range g.Leaves {
		p := s.panes[session.PaneID(id)]
		if p == nil {
			continue
		}
		p.Cols, p.Rows = r.W, r.H
		if p.Term != nil && r.W > 0 && r.H > 0 {
			p.Term.Resize(r.W, r.H)
		}
		if p.PTY != nil && r.W > 0 && r.H > 0 {
			_ = p.PTY.Resize(uint16(r.W), uint16(r.H))
		}
	}
}

func (s *Server) autoRenameLocked(win *session.Window) {
	if win == nil || win.ManualName || !s.opts.AutomaticRename {
		return
	}
	p := s.panes[win.Active]
	if p == nil {
		return
	}
	name := p.Title
	if name == "" && p.PTY != nil {
		name = p.PTY.ForegroundCommand()
	}
	if name == "" {
		name = win.Name
	}
	if name != "" {
		win.Name = name
	}
}

func (s *Server) layoutMessageLocked(sess *liveSession) protocol.Layout {
	win := sess.CurrentWindow()
	msg := protocol.Layout{
		Session:    sess.Name,
		ClientCols: sess.ClientCols,
		ClientRows: sess.ClientRows,
		Cols:       sess.Cols,
		Rows:       sess.Rows,
	}
	if win == nil {
		return msg
	}
	msg.WindowIndex = win.Index
	msg.WindowName = win.Name
	msg.ActivePane = session.FormatPaneID(win.Active)
	msg.Zoomed = win.Zoomed
	g := s.windowGeomLocked(sess, win)
	for _, id := range layout.Leaves(win.Layout) {
		r := g.Leaves[id]
		p := s.panes[session.PaneID(id)]
		lp := protocol.LayoutPane{
			ID:     session.FormatPaneID(session.PaneID(id)),
			X:      r.X,
			Y:      r.Y,
			W:      r.W,
			H:      r.H,
			Active: session.PaneID(id) == win.Active,
		}
		if win.Zoomed && session.PaneID(id) != win.Active {
			if p != nil {
				lp.W, lp.H = p.Cols, p.Rows
			}
		}
		if p != nil {
			lp.Title = p.Title
			lp.Dead = p.Dead
		}
		msg.Panes = append(msg.Panes, lp)
	}
	return msg
}

func (s *Server) activeReplayLocked(sess *liveSession) []byte {
	win := sess.CurrentWindow()
	if win == nil {
		return nil
	}
	p := s.panes[win.Active]
	if p == nil {
		return nil
	}
	return p.Replay()
}

func (s *Server) broadcastLayout(sess *liveSession) {
	s.mu.Lock()
	if sess.closed {
		s.mu.Unlock()
		return
	}
	msg := s.layoutMessageLocked(sess)
	clients := clientList(sess)
	s.mu.Unlock()
	for _, cl := range clients {
		_ = cl.write(msg)
	}
	s.broadcastFrames(sess, true)
}

func (s *Server) broadcastReplay(sess *liveSession) {
	s.broadcastFrames(sess, true)
}

func (s *Server) clockLoop() {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-s.stopCh:
			return
		case <-t.C:
			s.mu.Lock()
			sessions := make([]*liveSession, 0, len(s.sessions))
			for _, sess := range s.sessions {
				if len(sess.clients) > 0 {
					sessions = append(sessions, sess)
				}
			}
			s.mu.Unlock()
			now := time.Now()
			for _, sess := range sessions {
				s.mu.Lock()
				for cl := range sess.clients {
					if cl.machine != nil {
						cl.machine.Expire(now)
					}
				}
				s.mu.Unlock()
				s.broadcastFrames(sess, false)
			}
		}
	}
}

func (s *Server) paintLocked(sess *liveSession, viewer *peer) (render.Grid, string, error) {
	win := sess.CurrentWindow()
	cols, rows := sess.ClientCols, sess.ClientRows
	if cols < 1 {
		cols = 80
	}
	if rows < 1 {
		rows = 24
	}
	now := s.now()
	count := 0
	if s.notes != nil {
		count = s.notes.Len()
	}
	notifyText, notifyWidth := s.notifyPaintLocked(sess, now)
	content := s.contentAreaLocked(sess, cols, rows)
	req := render.Request{
		Cols:        cols,
		Rows:        rows,
		ContentRows: sess.Rows,
		Content:     content.Rect(),
		Cfg:         s.render,
		Now:         now,
		NotifyText:  notifyText,
		NotifyWidth: notifyWidth,
		Hostname:    status.Hostname(),
		Status: status.Context{
			NotificationCount: count,
			SessionName:       sess.Name,
			Hostname:          status.Hostname(),
		},
	}
	req.Windows = statusWindowsLocked(sess)
	req.Status.Windows = req.Windows
	req.Status.WindowFormat = s.render.StatusWindowFormat
	req.Status.WindowCurrentFormat = s.render.StatusWindowCurrentFormat
	if win != nil {
		req.Status.WindowIndex = win.Index
		req.Status.WindowName = win.Name
		req.Status.WindowFlags = status.Flags(status.Window{Active: true})
		req.Status.PaneID = session.FormatPaneID(win.Active)
		g := s.windowGeomLocked(sess, win)
		req.Borders = g.Borders
		req.Active = g.Leaves[uint32(win.Active)]
		for _, id := range layout.Leaves(win.Layout) {
			r, ok := g.Leaves[id]
			if !ok {
				continue
			}
			p := s.panes[session.PaneID(id)]
			if p == nil {
				continue
			}
			req.Panes = append(req.Panes, render.PaneView{
				ID:     id,
				Rect:   r,
				Term:   p.Term,
				Active: session.PaneID(id) == win.Active,
			})
		}
	}
	s.applyCopyOverrideLocked(&req, viewer)
	if viewer != nil && viewer.copy.on {
		req.Copy = true
	}
	grid, err := s.comp.Paint(req)
	return grid, sess.Name, err
}

func statusWindowsLocked(sess *liveSession) []status.Window {
	if sess == nil {
		return nil
	}
	idxs := sess.WindowIndices()
	out := make([]status.Window, 0, len(idxs))
	for _, idx := range idxs {
		win := sess.Windows[idx]
		if win == nil {
			continue
		}
		out = append(out, status.Window{
			Index:  idx,
			Name:   win.Name,
			Active: idx == sess.Current,
			Last:   sess.HasLast && idx == sess.LastWindow && idx != sess.Current,
		})
	}
	return out
}

func (s *Server) clientGridLocked(sess *liveSession, cl *peer, sessionGrid render.Grid, statusText string) render.Grid {
	cc, rr := int(cl.cols), int(cl.rows)
	if cc < 1 {
		cc = sessionGrid.Cols
	}
	if rr < 1 {
		rr = sessionGrid.Rows
	}
	copyOn := cl != nil && cl.copy.on
	if !copyOn && cc == sessionGrid.Cols && rr == sessionGrid.Rows {
		return sessionGrid
	}
	notifyText, notifyWidth := s.notifyPaintLocked(sess, s.now())
	show := s.render.StatusWindows && !strings.Contains(s.render.StatusFormat, "#{window_list}")
	now := s.now()
	count := 0
	if s.notes != nil {
		count = s.notes.Len()
	}
	return render.LetterboxStatus(sessionGrid, cc, rr, render.StatusBar{
		Text:            statusText,
		Align:           s.render.StatusAlign,
		NotifyText:      notifyText,
		NotifyWidth:     notifyWidth,
		Windows:         statusWindowsLocked(sess),
		ShowWindows:     show,
		WindowFormat:    s.render.StatusWindowFormat,
		CurrentFormat:   s.render.StatusWindowCurrentFormat,
		Theme:           s.render.Theme,
		Position:        s.render.StatusPosition,
		WindowsPosition: s.render.StatusWindowsPosition,
		WindowsMaxWidth: s.render.StatusWindowsMaxWidth,
		SessionID:       sess.Name,
		Hostname:        status.Hostname(),
		Copy:            copyOn,
		Now:             now,
		Context: status.Context{
			Time:                now,
			NotificationCount:   count,
			SessionName:         sess.Name,
			Hostname:            status.Hostname(),
			Windows:             statusWindowsLocked(sess),
			WindowFormat:        s.render.StatusWindowFormat,
			WindowCurrentFormat: s.render.StatusWindowCurrentFormat,
		},
	})
}

func (s *Server) sendFrame(sess *liveSession, cl *peer, full bool) {
	s.mu.Lock()
	if sess.closed || s.comp == nil {
		s.mu.Unlock()
		return
	}
	var viewer *peer
	if cl.copy.on {
		viewer = cl
	}
	grid, text, err := s.paintLocked(sess, viewer)
	if err != nil {
		s.mu.Unlock()
		s.log.Printf("paint: %v", err)
		return
	}
	clientGrid := s.clientGridLocked(sess, cl, grid, text)
	clientGrid = s.applyClientOverlayLocked(cl, clientGrid)
	prev := cl.last
	have := cl.haveLast
	cl.last = clientGrid
	cl.haveLast = true
	s.mu.Unlock()
	s.writeGrid(cl, clientGrid, prev, have && !full)
}

func (s *Server) broadcastFrames(sess *liveSession, full bool) {
	s.mu.Lock()
	if sess.closed || s.comp == nil {
		s.mu.Unlock()
		return
	}
	var normal, copying []*peer
	for cl := range sess.clients {
		if cl.copy.on {
			copying = append(copying, cl)
		} else {
			normal = append(normal, cl)
		}
	}
	type out struct {
		cl   *peer
		grid render.Grid
		prev render.Grid
		have bool
	}
	var batch []out
	queue := func(grid render.Grid, text string, clients []*peer) {
		for _, cl := range clients {
			cg := s.clientGridLocked(sess, cl, grid, text)
			cg = s.applyClientOverlayLocked(cl, cg)
			batch = append(batch, out{cl: cl, grid: cg, prev: cl.last, have: cl.haveLast})
			cl.last = cg
			cl.haveLast = true
		}
	}
	if len(normal) > 0 || len(copying) == 0 {
		grid, text, err := s.paintLocked(sess, nil)
		if err != nil {
			s.mu.Unlock()
			s.log.Printf("paint: %v", err)
			return
		}
		queue(grid, text, normal)
	}
	for _, cl := range copying {
		grid, text, err := s.paintLocked(sess, cl)
		if err != nil {
			s.log.Printf("paint: %v", err)
			continue
		}
		queue(grid, text, []*peer{cl})
	}
	s.mu.Unlock()
	for _, item := range batch {
		s.writeGrid(item.cl, item.grid, item.prev, item.have && !full)
	}
}

func (s *Server) applyClientOverlayLocked(cl *peer, grid render.Grid) render.Grid {
	if cl == nil {
		return grid
	}
	barY := layout.StatusRow(s.render.StatusPosition, grid.Rows)
	if cl.flash != "" && cl.overlay == overlayNone {
		return render.PaintStatusRowAt(grid, barY, cl.flash, "left", s.render.Theme)
	}
	switch cl.overlay {
	case overlayPrompt:
		return render.PaintStatusRowAt(grid, barY, ":"+cl.prompt, "left", s.render.Theme)
	case overlayListKeys:
		return render.OverlayLines(grid, strings.Split(s.formatListKeysLocked(), "\n"))
	case overlayMessages:
		lines := s.messages
		if len(lines) == 0 {
			lines = []string{"(no messages)"}
		}
		return render.OverlayLines(grid, append([]string{"messages (any key dismisses)"}, lines...))
	case overlayClock:
		now := time.Now().Format("15:04:05")
		lines := []string{"", "  " + now, "", "  clock-mode  (any key dismisses)"}
		return render.OverlayLines(grid, lines)
	case overlayNotifications:
		text := s.formatNotificationsLocked()
		lines := append([]string{"notifications (any key dismisses)"}, strings.Split(text, "\n")...)
		return render.OverlayLines(grid, lines)
	case overlayBuffers:
		text := "(no paste buffers)"
		if s.buffers != nil {
			text = s.buffers.List()
		}
		lines := append([]string{"paste buffers (any key dismisses)"}, strings.Split(text, "\n")...)
		return render.OverlayLines(grid, lines)
	default:
		return grid
	}
}

func (s *Server) writeGrid(cl *peer, grid, prev render.Grid, tryDiff bool) {
	if tryDiff {
		diff := render.Diff(prev, grid)
		if diff != nil && len(diff) < len(grid.Cells) {
			_ = cl.write(protocol.FrameDiff{Cols: grid.Cols, Rows: grid.Rows, Cells: diff})
			_ = cl.write(protocol.Cursor{X: grid.CursorX, Y: grid.CursorY, Visible: grid.CursorOn})
			return
		}
	}
	_ = cl.write(render.FullFrame(grid))
	_ = cl.write(protocol.Cursor{X: grid.CursorX, Y: grid.CursorY, Visible: grid.CursorOn})
}

func clientList(sess *liveSession) []*peer {
	clients := make([]*peer, 0, len(sess.clients))
	for cl := range sess.clients {
		clients = append(clients, cl)
	}
	return clients
}

func (s *Server) spawnPane(sessionName string, windowIndex, cols, rows int) (*session.Pane, error) {
	shell := s.opts.DefaultShell
	if shell == "" {
		shell = s.cfg.Shell
	}
	if shell == "" {
		shell = ptyx.DefaultShell()
	}
	// Allocate the pane id before spawn so the child environment can name it.
	// IDs are never reused, so a failed start simply leaves this id unused.
	id := s.alloc.Next()
	env := paneenv.PaneEnviron(os.Environ(), paneenv.PaneIDs{
		Session: sessionName,
		Window:  strconv.Itoa(windowIndex),
		Pane:    session.FormatPaneID(id),
		PID:     0, // ptyx fills the child PID before the pane command runs
	}, s.notifyPath)
	popts := ptyx.Options{Command: shell, Cols: uint16(cols), Rows: uint16(rows), Env: env}
	title := ptyx.CommandName(shell)
	if s.opts.DefaultCommand != "" {
		popts.Args = []string{"-c", s.opts.DefaultCommand}
		title = s.opts.DefaultCommand
	}
	p, err := ptyx.Start(popts)
	if err != nil {
		return nil, err
	}
	term := vt.New(cols, rows)
	if s.conf != nil && s.conf.HistoryLimit > 0 {
		term.SetHistoryLimit(s.conf.HistoryLimit)
	}
	pane := &session.Pane{
		ID:    id,
		PTY:   p,
		Cols:  cols,
		Rows:  rows,
		Title: title,
		Term:  term,
	}
	s.panes[id] = pane
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.pumpPane(pane)
	}()
	return pane, nil
}

func (s *Server) pumpPane(pane *session.Pane) {
	buf := make([]byte, 32*1024)
	for {
		n, err := pane.PTY.Read(buf)
		if n > 0 {
			chunk := append([]byte(nil), buf[:n]...)
			pane.AppendReplay(chunk)
			var clips []string
			if pane.Term != nil {
				pane.Term.Feed(chunk)
				clips = pane.Term.TakeClipboard()
				if title := pane.Term.Title(); title != "" {
					s.mu.Lock()
					pane.Title = title
					own := s.owner[pane.ID]
					sess := s.sessions[own.session]
					if sess != nil {
						if win := sess.Windows[own.window]; win != nil && win.Active == pane.ID {
							s.autoRenameLocked(win)
							s.relayoutLocked(sess)
						}
					}
					s.mu.Unlock()
				}
			} else if title, ok := session.ParseOSCTitle(chunk); ok {
				s.mu.Lock()
				pane.Title = title
				own := s.owner[pane.ID]
				sess := s.sessions[own.session]
				if sess != nil {
					if win := sess.Windows[own.window]; win != nil && win.Active == pane.ID {
						s.autoRenameLocked(win)
						s.relayoutLocked(sess)
					}
				}
				s.mu.Unlock()
			}
			s.mu.Lock()
			own := s.owner[pane.ID]
			sess := s.sessions[own.session]
			s.mu.Unlock()
			if sess != nil {
				s.broadcastFrames(sess, false)
				if len(clips) > 0 {
					s.fanoutClipboard(sess, clips)
				}
			}
		}
		if err != nil {
			break
		}
	}
	_ = pane.PTY.Wait()
	s.paneExited(pane)
}

func (s *Server) paneExited(pane *session.Pane) {
	if pane.Closed() {
		return
	}
	s.mu.Lock()
	remain := s.opts.RemainOnExit
	own, ok := s.owner[pane.ID]
	s.mu.Unlock()
	if !ok {
		return
	}
	if remain {
		s.mu.Lock()
		pane.Dead = true
		sess := s.sessions[own.session]
		s.mu.Unlock()
		if sess != nil {
			s.broadcastLayout(sess)
		}
		return
	}
	s.destroyPane(pane.ID, "pane exited")
}

func (s *Server) createSession(name string) (*liveSession, error) {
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
	content := layout.ReservationFor(s.render.StatusPosition).Content(80, 24)
	cols, rows := content.Width, content.Height
	pane, err := s.spawnPane(name, 0, cols, rows)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	sess := &liveSession{
		Session: session.NewSession(name),
		clients: make(map[*peer]clientSize),
	}
	win := &session.Window{
		Index:  0,
		Name:   pane.Title,
		Layout: layout.Leaf(uint32(pane.ID)),
		Active: pane.ID,
	}
	sess.Windows[0] = win
	sess.Current = 0
	sess.ClientCols, sess.ClientRows = 80, 24
	area := s.contentAreaLocked(sess, 80, 24)
	sess.Cols, sess.Rows = area.Width, area.Height
	s.sessions[name] = sess
	s.owner[pane.ID] = paneOwner{session: name, window: 0}
	s.lastUsed = name
	if n, err := strconv.Atoi(name); err == nil && n >= s.nextID {
		s.nextID = n + 1
	}
	s.relayoutLocked(sess)
	s.mu.Unlock()
	return sess, nil
}

func (s *Server) destroyPane(id session.PaneID, reason string) {
	s.mu.Lock()
	pane := s.panes[id]
	own, ok := s.owner[id]
	if pane == nil || !ok {
		s.mu.Unlock()
		return
	}
	sess := s.sessions[own.session]
	pane.MarkClosed()
	delete(s.panes, id)
	delete(s.owner, id)
	if sess != nil {
		for cl := range sess.clients {
			if cl.copy.on && cl.copy.pane == id {
				cl.copy.on = false
			}
		}
	}
	if sess == nil {
		s.mu.Unlock()
		if pane.PTY != nil {
			_ = pane.PTY.Close()
		}
		return
	}
	win := sess.Windows[own.window]
	windowEmpty := false
	sessionEmpty := false
	if win != nil {
		win.Layout = layout.Remove(win.Layout, uint32(id))
		win.Zoomed = false
		if win.Layout == nil {
			delete(sess.Windows, win.Index)
			windowEmpty = true
			if sess.Current == win.Index {
				idxs := sess.WindowIndices()
				if len(idxs) > 0 {
					sess.Current = idxs[0]
				}
			}
		} else if win.Active == id {
			leaves := layout.Leaves(win.Layout)
			if len(leaves) > 0 {
				win.Active = session.PaneID(leaves[0])
			}
		}
	}
	if len(sess.Windows) == 0 {
		sessionEmpty = true
		delete(s.sessions, sess.Name)
		if s.lastUsed == sess.Name {
			s.lastUsed = ""
			for name := range s.sessions {
				s.lastUsed = name
				break
			}
		}
	} else if !windowEmpty {
		s.relayoutLocked(sess)
	} else {
		s.relayoutLocked(sess)
	}
	remaining := len(s.sessions)
	closing := s.closing
	pty := pane.PTY
	s.mu.Unlock()

	if pty != nil {
		_ = pty.Close()
	}
	if sessionEmpty {
		s.closeSession(sess, reason)
		if remaining == 0 && !closing {
			s.Shutdown()
		}
		return
	}
	s.broadcastLayout(sess)
	s.broadcastReplay(sess)
}

func (s *Server) closeSession(sess *liveSession, reason string) {
	s.mu.Lock()
	if sess.closed {
		s.mu.Unlock()
		return
	}
	sess.closed = true
	clients := clientList(sess)
	sess.clients = make(map[*peer]clientSize)
	var ptys []*ptyx.Session
	for _, win := range sess.Windows {
		for _, id := range layout.Leaves(win.Layout) {
			if p := s.panes[session.PaneID(id)]; p != nil {
				p.MarkClosed()
				if p.PTY != nil {
					ptys = append(ptys, p.PTY)
				}
				delete(s.panes, p.ID)
				delete(s.owner, p.ID)
			}
		}
	}
	sess.Windows = make(map[int]*session.Window)
	s.mu.Unlock()

	for _, cl := range clients {
		_ = cl.write(protocol.Exit{Reason: reason})
		_ = cl.conn.Close()
	}
	for _, p := range ptys {
		_ = p.Close()
	}
}

func (s *Server) killSessionByName(name string) error {
	s.mu.Lock()
	sess, ok := s.sessions[name]
	if !ok {
		s.mu.Unlock()
		return fmt.Errorf("session %q not found", name)
	}
	delete(s.sessions, name)
	if s.lastUsed == name {
		s.lastUsed = ""
		for n := range s.sessions {
			s.lastUsed = n
			break
		}
	}
	remaining := len(s.sessions)
	closing := s.closing
	s.mu.Unlock()

	s.closeSession(sess, "session killed")
	if remaining == 0 && !closing {
		s.Shutdown()
	}
	return nil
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
func StartBackground(socketPath, configPath string) error {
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
	args := []string{"-S", socketPath}
	if configPath != "" {
		args = append(args, "-f", configPath)
	}
	args = append(args, "server", "-D")
	cmd := exec.Command(exe, args...)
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
func EnsureRunning(socketPath, configPath string) error {
	if Alive(socketPath) {
		return nil
	}
	if err := StartBackground(socketPath, configPath); err != nil {
		return err
	}
	return WaitReady(socketPath, 3*time.Second)
}
