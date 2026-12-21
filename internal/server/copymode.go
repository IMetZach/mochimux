package server

import (
	"github.com/IMetZach/mochimux/internal/copymode"
	"github.com/IMetZach/mochimux/internal/keys"
	"github.com/IMetZach/mochimux/internal/layout"
	"github.com/IMetZach/mochimux/internal/osc52"
	"github.com/IMetZach/mochimux/internal/paste"
	"github.com/IMetZach/mochimux/internal/protocol"
	"github.com/IMetZach/mochimux/internal/render"
	"github.com/IMetZach/mochimux/internal/session"
	"github.com/IMetZach/mochimux/internal/vt"
)

// copyView is one client's copy-mode cursor. Other attached clients may stay
// on the live screen. The pane pty keeps running either way.
type copyView struct {
	on   bool
	pane session.PaneID
	st   copymode.State
}

func (s *Server) clientInCopy(cl *peer) bool {
	if cl == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return cl.copy.on
}

func (s *Server) cmdCopyMode(cl *peer, args []string) dispatchOut {
	if _, err := parseArgs(args); err != nil {
		return failErr(err)
	}
	if cl == nil || !cl.attached {
		return fail("copy-mode requires an attached client")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.sessions[cl.sess]
	if sess == nil {
		return fail("no session")
	}
	win := sess.CurrentWindow()
	if win == nil {
		return fail("no window")
	}
	pane := s.panes[win.Active]
	if pane == nil || pane.Term == nil {
		return fail("no pane")
	}
	w, h := s.paneSizeLocked(sess, win, pane)
	lines, cx, cy, screenRows, _ := scrollbackLines(pane.Term)
	cl.copy.on = true
	cl.copy.pane = pane.ID
	cl.copy.st = copymode.Enter(lines, w, h, cx, cy, screenRows)
	return ok("copy")
}

func (s *Server) cmdPasteBuffer(cl *peer, args []string) dispatchOut {
	p, err := parseArgs(args)
	if err != nil {
		return failErr(err)
	}
	if s.buffers == nil {
		return fail("paste buffer is empty")
	}
	text, have := s.buffers.Top()
	if !have {
		return fail("paste buffer is empty")
	}
	s.mu.Lock()
	_, _, pane, err := s.resolveLocked(cl, p.target)
	if err != nil {
		s.mu.Unlock()
		return failErr(err)
	}
	if pane == nil || pane.PTY == nil || pane.Dead {
		s.mu.Unlock()
		return fail("no pane")
	}
	bracketed := pane.Term != nil && pane.Term.BracketedPaste()
	pty := pane.PTY
	s.mu.Unlock()
	if err := paste.Write(pty, text, bracketed); err != nil {
		return failErr(err)
	}
	return ok("")
}

func (s *Server) cmdListBuffers(cl *peer, args []string) dispatchOut {
	if _, err := parseArgs(args); err != nil {
		return failErr(err)
	}
	text := "(no paste buffers)"
	if s.buffers != nil {
		text = s.buffers.List()
	}
	if cl != nil && cl.attached {
		s.mu.Lock()
		cl.overlay = overlayBuffers
		cl.flash = ""
		s.mu.Unlock()
	}
	return ok(text)
}

func (s *Server) handleCopyKey(sess *liveSession, cl *peer, k keys.Key) error {
	s.mu.Lock()
	if cl == nil || !cl.copy.on {
		s.mu.Unlock()
		return nil
	}
	pane := s.panes[cl.copy.pane]
	win := sess.CurrentWindow()
	if pane == nil || pane.Term == nil || win == nil || !paneVisibleLocked(sess, win, cl.copy.pane) {
		cl.copy.on = false
		s.mu.Unlock()
		s.sendFrame(sess, cl, true)
		return nil
	}
	w, h := s.paneSizeLocked(sess, win, pane)
	lines, _, _, _, _ := scrollbackLines(pane.Term)
	res := copymode.Handle(&cl.copy.st, lines, w, h, k.Name)
	if res.Exit {
		cl.copy.on = false
	}
	yank, yanked := res.Yank, res.Yanked
	s.mu.Unlock()
	if yanked {
		if s.buffers != nil {
			s.buffers.Push(yank)
		}
		s.sendClipboard(cl, yank)
	}
	s.sendFrame(sess, cl, true)
	return nil
}

func (s *Server) feedCopyBytes(sess *liveSession, cl *peer, data []byte) error {
	buf := data
	for len(buf) > 0 {
		// A lone ESC is Escape. Arrow keys arrive as a CSI in the same read.
		if len(buf) == 1 && buf[0] == 0x1b {
			return s.handleCopyKey(sess, cl, keys.Key{Name: "Escape"})
		}
		k, n, incomplete := keys.Decode(buf)
		if incomplete {
			s.mu.Lock()
			cl.pending = append([]byte(nil), buf...)
			s.mu.Unlock()
			return nil
		}
		if n < 1 {
			n = 1
		}
		buf = buf[n:]
		if err := s.handleCopyKey(sess, cl, k); err != nil {
			return err
		}
		if cl.detached || !s.clientInCopy(cl) {
			return nil
		}
	}
	return nil
}

func (s *Server) applyCopyOverrideLocked(req *render.Request, cl *peer) {
	if req == nil || cl == nil || !cl.copy.on {
		return
	}
	idx := -1
	for i := range req.Panes {
		if session.PaneID(req.Panes[i].ID) == cl.copy.pane {
			idx = i
			break
		}
	}
	if idx < 0 {
		cl.copy.on = false
		return
	}
	pane := s.panes[cl.copy.pane]
	if pane == nil || pane.Term == nil {
		cl.copy.on = false
		return
	}
	w, h := req.Panes[idx].Rect.W, req.Panes[idx].Rect.H
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	lines, _, _, _, histLen := scrollbackLines(pane.Term)
	cl.copy.st.Width = w
	cl.copy.st.Height = h
	copymode.Clamp(&cl.copy.st, lines)
	fr := copymode.Render(cl.copy.st, lines, w, h, histLen)
	req.Panes[idx].Override = fr.Cells
	req.Panes[idx].OverrideW = w
	req.Panes[idx].CopyCursor = true
	req.Panes[idx].CopyX = fr.CursorX
	req.Panes[idx].CopyY = fr.CursorY
}

func (s *Server) paneSizeLocked(sess *liveSession, win *session.Window, pane *session.Pane) (int, int) {
	w, h := 1, 1
	if pane != nil {
		if pane.Cols > 0 {
			w = pane.Cols
		}
		if pane.Rows > 0 {
			h = pane.Rows
		}
	}
	if sess == nil || win == nil || pane == nil {
		return w, h
	}
	opt := session.LayoutOptions(s.opts)
	var g layout.Geom
	if win.Zoomed {
		g = layout.ZoomGeom(uint32(win.Active), sess.Cols, sess.Rows)
	} else if win.Layout != nil {
		g, _ = layout.Compute(win.Layout, sess.Cols, sess.Rows, opt)
	}
	if r, ok := g.Leaves[uint32(pane.ID)]; ok && r.W > 0 && r.H > 0 {
		return r.W, r.H
	}
	return w, h
}

func paneVisibleLocked(sess *liveSession, win *session.Window, id session.PaneID) bool {
	if sess == nil || win == nil {
		return false
	}
	if win.Zoomed {
		return win.Active == id
	}
	for _, leaf := range layout.Leaves(win.Layout) {
		if session.PaneID(leaf) == id {
			return true
		}
	}
	return false
}

func scrollbackLines(term *vt.Term) (lines []copymode.Line, curX, curY, screenRows, histLen int) {
	if term == nil {
		return nil, 0, 0, 0, 0
	}
	snap := term.SnapshotScrollback()
	histLen = len(snap.History.Lines)
	lines = make([]copymode.Line, 0, histLen+len(snap.Screen))
	for i, ln := range snap.History.Lines {
		lines = append(lines, copymode.Line{
			Cells:   ln.Cells,
			Wrapped: ln.Wrapped,
			ID:      snap.History.Dropped + int64(i),
		})
	}
	base := snap.History.Dropped + int64(histLen)
	for i, ln := range snap.Screen {
		lines = append(lines, copymode.Line{
			Cells:   ln.Cells,
			Wrapped: ln.Wrapped,
			ID:      base + int64(i),
		})
	}
	return lines, snap.CursorX, snap.CursorY, len(snap.Screen), histLen
}

func (s *Server) sendClipboard(cl *peer, text string) {
	if cl == nil || !osc52.Fits(text) {
		return
	}
	_ = cl.write(protocol.Clipboard{Text: text})
}

// fanoutClipboard forwards a pane application's OSC 52 to every client
// attached to the session. The text is not stored in the paste buffer.
func (s *Server) fanoutClipboard(sess *liveSession, texts []string) {
	if sess == nil {
		return
	}
	s.mu.Lock()
	if sess.closed {
		s.mu.Unlock()
		return
	}
	clients := clientList(sess)
	s.mu.Unlock()
	for _, text := range texts {
		if !osc52.Fits(text) {
			continue
		}
		msg := protocol.Clipboard{Text: text}
		for _, cl := range clients {
			_ = cl.write(msg)
		}
	}
}
