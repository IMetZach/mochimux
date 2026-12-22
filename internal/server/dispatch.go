package server

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/IMetZach/mochimux/internal/layout"
	"github.com/IMetZach/mochimux/internal/protocol"
	"github.com/IMetZach/mochimux/internal/session"
)

// Command is a named server operation with parsed flags. Phase 04 maps keys
// to these names; the CLI invokes the same dispatcher over the socket.
type Command = protocol.Command

type dispatchOut struct {
	result   protocol.CommandResult
	list     *protocol.SessionList
	shutdown bool
}

func ok(text string) dispatchOut {
	return dispatchOut{result: protocol.CommandResult{OK: true, Text: text}}
}

func fail(err string) dispatchOut {
	return dispatchOut{result: protocol.CommandResult{OK: false, Error: err}}
}

func failErr(err error) dispatchOut {
	return fail(err.Error())
}

// Run executes cmd for client. Unknown commands return an error to that
// client only. This is the Phase 02 dispatcher entry point.
func (s *Server) Run(client *peer, cmd Command) error {
	out := s.dispatch(client, cmd)
	if !out.result.OK {
		return fmt.Errorf("%s", out.result.Error)
	}
	return nil
}

func (s *Server) dispatch(cl *peer, cmd protocol.Command) dispatchOut {
	switch cmd.Name {
	case "detach-client":
		if cl == nil || !cl.attached {
			return fail("not attached")
		}
		return ok("")
	case "list-sessions", "ls":
		list := s.sessionList()
		return dispatchOut{
			result: protocol.CommandResult{OK: true, Text: formatSessionList(list)},
			list:   &list,
		}
	case "kill-server":
		return dispatchOut{result: protocol.CommandResult{OK: true, Text: "server shutting down"}, shutdown: true}
	case "has-session":
		s.mu.Lock()
		n := len(s.sessions)
		name := s.lastUsed
		s.mu.Unlock()
		if n == 0 {
			return fail("no sessions")
		}
		return ok(name)
	case "new-session":
		return s.cmdNewSession(cmd.Args)
	case "attach-session":
		return s.cmdAttachSession(cl, cmd.Args)
	case "kill-session":
		return s.cmdKillSession(cl, cmd.Args)
	case "rename-session":
		return s.cmdRenameSession(cl, cmd.Args)
	case "choose-tree":
		return s.cmdChooseTree(cl, cmd.Args)
	case "new-window":
		return s.cmdNewWindow(cl, cmd.Args)
	case "next-window":
		return s.cmdStepWindow(cl, cmd.Args, 1)
	case "previous-window":
		return s.cmdStepWindow(cl, cmd.Args, -1)
	case "last-window":
		return s.cmdLastWindow(cl, cmd.Args)
	case "kill-window":
		return s.cmdKillWindow(cl, cmd.Args)
	case "rename-window":
		return s.cmdRenameWindow(cl, cmd.Args)
	case "choose-window":
		return s.cmdChooseWindow(cl, cmd.Args)
	case "split-window":
		return s.cmdSplitWindow(cl, cmd.Args)
	case "kill-pane":
		return s.cmdKillPane(cl, cmd.Args)
	case "break-pane":
		return s.cmdBreakPane(cl, cmd.Args)
	case "join-pane":
		return s.cmdJoinPane(cl, cmd.Args)
	case "resize-pane":
		return s.cmdResizePane(cl, cmd.Args)
	case "select-pane":
		return s.cmdSelectPane(cl, cmd.Args)
	case "display-panes":
		return s.cmdDisplayPanes(cl, cmd.Args)
	case "list-layout":
		return s.cmdListLayout(cl, cmd.Args)
	case "command-prompt":
		return s.cmdCommandPrompt(cl, cmd.Args)
	case "list-keys":
		return s.cmdListKeys(cl, cmd.Args)
	case "source-file":
		return s.cmdSourceFile(cl, cmd.Args)
	case "show-messages":
		return s.cmdShowMessages(cl, cmd.Args)
	case "clock-mode":
		return s.cmdClockMode(cl, cmd.Args)
	case "copy-mode":
		return s.cmdCopyMode(cl, cmd.Args)
	case "paste-buffer":
		return s.cmdPasteBuffer(cl, cmd.Args)
	case "list-buffers":
		return s.cmdListBuffers(cl, cmd.Args)
	case "play-notifications":
		return s.cmdPlayNotifications(cl, cmd.Args)
	case "clear-notifications":
		return s.cmdClearNotifications(cl, cmd.Args)
	case "list-notifications":
		return s.cmdListNotifications(cl, cmd.Args)
	default:
		return fail(fmt.Sprintf("unknown command %q", cmd.Name))
	}
}

type parsedArgs struct {
	target string
	rest   []string
	h, v   bool
	Z      bool
	L      bool
	R      bool
	U      bool
	D      bool
	src    string
	name   string
}

func parseArgs(args []string) (parsedArgs, error) {
	var p parsedArgs
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch a {
		case "-t":
			if i+1 >= len(args) {
				return p, fmt.Errorf("-t requires a target")
			}
			i++
			p.target = args[i]
		case "-s":
			if i+1 >= len(args) {
				return p, fmt.Errorf("-s requires a value")
			}
			i++
			p.src = args[i]
			p.name = args[i]
		case "-n":
			if i+1 >= len(args) {
				return p, fmt.Errorf("-n requires a name")
			}
			i++
			p.name = args[i]
		case "-h":
			p.h = true
		case "-v":
			p.v = true
		case "-Z":
			p.Z = true
		case "-L":
			p.L = true
		case "-R":
			p.R = true
		case "-U":
			p.U = true
		case "-D":
			p.D = true
		case "-d":
			// CLI-only detach flag; ignored by the server.
		default:
			if strings.HasPrefix(a, "-") {
				return p, fmt.Errorf("unknown flag %s", a)
			}
			p.rest = append(p.rest, a)
		}
	}
	return p, nil
}

func (s *Server) resolve(cl *peer, target string) (*liveSession, *session.Window, *session.Pane, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.resolveLocked(cl, target)
}

func (s *Server) resolveLocked(cl *peer, target string) (*liveSession, *session.Window, *session.Pane, error) {
	t, err := session.ParseTarget(target)
	if err != nil {
		return nil, nil, nil, err
	}
	name := ""
	if cl != nil && cl.attached {
		name = cl.sess
	}
	if name == "" {
		name = s.lastUsed
	}
	if t.HasSession {
		name = t.Session
	}
	if t.HasPaneID {
		own, ok := s.owner[t.PaneID]
		if !ok {
			return nil, nil, nil, fmt.Errorf("pane %s not found", session.FormatPaneID(t.PaneID))
		}
		name = own.session
		sess := s.sessions[name]
		if sess == nil {
			return nil, nil, nil, fmt.Errorf("session %q not found", name)
		}
		win := sess.Windows[own.window]
		pane := s.panes[t.PaneID]
		return sess, win, pane, nil
	}
	if name == "" {
		return nil, nil, nil, fmt.Errorf("no sessions")
	}
	sess := s.sessions[name]
	if sess == nil {
		return nil, nil, nil, fmt.Errorf("session %q not found", name)
	}
	win := sess.CurrentWindow()
	if t.HasWindow {
		win = sess.Windows[t.Window]
		if win == nil {
			return nil, nil, nil, fmt.Errorf("window %d not found", t.Window)
		}
	}
	if win == nil {
		return sess, nil, nil, fmt.Errorf("no current window")
	}
	paneID := win.Active
	if t.Cycle != 0 {
		paneID = session.PaneID(layout.Cycle(layout.Leaves(win.Layout), uint32(win.Active), t.Cycle))
	}
	if t.HasPane {
		leaves := layout.Leaves(win.Layout)
		idx, err := strconv.Atoi(t.Pane)
		if err != nil || idx < 0 || idx >= len(leaves) {
			return nil, nil, nil, fmt.Errorf("pane %s not found", t.Pane)
		}
		paneID = session.PaneID(leaves[idx])
	}
	return sess, win, s.panes[paneID], nil
}

func (s *Server) cmdNewSession(args []string) dispatchOut {
	p, err := parseArgs(args)
	if err != nil {
		return failErr(err)
	}
	name := p.name
	if name == "" && len(p.rest) > 0 {
		name = p.rest[0]
	}
	sess, err := s.createSession(name)
	if err != nil {
		return failErr(err)
	}
	return ok(sess.Name)
}

func (s *Server) cmdAttachSession(cl *peer, args []string) dispatchOut {
	p, err := parseArgs(args)
	if err != nil {
		return failErr(err)
	}
	target := p.target
	if target == "" && len(p.rest) > 0 {
		target = p.rest[0]
	}
	sess, _, _, err := s.resolve(cl, target)
	if err != nil {
		return failErr(err)
	}
	return ok(sess.Name)
}

func (s *Server) cmdKillSession(cl *peer, args []string) dispatchOut {
	p, err := parseArgs(args)
	if err != nil {
		return failErr(err)
	}
	sess, _, _, err := s.resolve(cl, p.target)
	if err != nil {
		return failErr(err)
	}
	if err := s.killSessionByName(sess.Name); err != nil {
		return failErr(err)
	}
	return ok("")
}

func (s *Server) cmdRenameSession(cl *peer, args []string) dispatchOut {
	p, err := parseArgs(args)
	if err != nil {
		return failErr(err)
	}
	newName := p.name
	if newName == "" && len(p.rest) > 0 {
		newName = p.rest[0]
	}
	if newName == "" {
		return fail("rename-session requires a new name")
	}
	s.mu.Lock()
	sess, _, _, err := s.resolveLocked(cl, p.target)
	if err != nil {
		s.mu.Unlock()
		return failErr(err)
	}
	if _, exists := s.sessions[newName]; exists {
		s.mu.Unlock()
		return fail(fmt.Sprintf("session %q already exists", newName))
	}
	old := sess.Name
	delete(s.sessions, old)
	sess.Name = newName
	s.sessions[newName] = sess
	if s.lastUsed == old {
		s.lastUsed = newName
	}
	for id, own := range s.owner {
		if own.session == old {
			own.session = newName
			s.owner[id] = own
		}
	}
	for client := range sess.clients {
		client.sess = newName
	}
	s.mu.Unlock()
	s.broadcastLayout(sess)
	return ok(newName)
}

func (s *Server) cmdChooseTree(cl *peer, args []string) dispatchOut {
	p, err := parseArgs(args)
	if err != nil {
		return failErr(err)
	}
	if p.target != "" || len(p.rest) > 0 {
		target := p.target
		if target == "" {
			target = p.rest[0]
		}
		sess, win, _, err := s.resolve(cl, target)
		if err != nil {
			return failErr(err)
		}
		if cl != nil && cl.attached {
			s.mu.Lock()
			if cur := s.sessions[cl.sess]; cur != nil && win != nil && sess.Name == cur.Name {
				cur.SelectWindow(win.Index)
				s.relayoutLocked(cur)
			}
			s.mu.Unlock()
			if sess := s.lookup(cl); sess != nil {
				s.broadcastLayout(sess)
				s.broadcastReplay(sess)
			}
		}
		return ok(sess.Name)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var b strings.Builder
	names := s.sessionNamesLocked()
	for _, name := range names {
		sess := s.sessions[name]
		fmt.Fprintf(&b, "%s\n", name)
		for _, idx := range sess.WindowIndices() {
			win := sess.Windows[idx]
			mark := " "
			if idx == sess.Current {
				mark = "*"
			}
			fmt.Fprintf(&b, "  %s%d:%s (%d panes)\n", mark, idx, win.Name, len(layout.Leaves(win.Layout)))
		}
	}
	return ok(strings.TrimRight(b.String(), "\n"))
}

func (s *Server) cmdNewWindow(cl *peer, args []string) dispatchOut {
	p, err := parseArgs(args)
	if err != nil {
		return failErr(err)
	}
	s.mu.Lock()
	sess, _, _, err := s.resolveLocked(cl, p.target)
	if err != nil {
		s.mu.Unlock()
		return failErr(err)
	}
	idx := sess.NextIndex()
	pane, err := s.spawnPane(sess.Name, idx, sess.Cols, sess.Rows)
	if err != nil {
		s.mu.Unlock()
		return failErr(err)
	}
	name := pane.Title
	manual := false
	if p.name != "" {
		name = p.name
		manual = true
	}
	win := &session.Window{
		Index:      idx,
		Name:       name,
		ManualName: manual,
		Layout:     layout.Leaf(uint32(pane.ID)),
		Active:     pane.ID,
	}
	sess.Windows[idx] = win
	s.owner[pane.ID] = paneOwner{session: sess.Name, window: idx}
	sess.SelectWindow(idx)
	s.relayoutLocked(sess)
	id := session.FormatPaneID(pane.ID)
	s.mu.Unlock()
	s.broadcastLayout(sess)
	s.broadcastReplay(sess)
	return ok(fmt.Sprintf("%d %s", idx, id))
}

func (s *Server) cmdStepWindow(cl *peer, args []string, delta int) dispatchOut {
	p, err := parseArgs(args)
	if err != nil {
		return failErr(err)
	}
	s.mu.Lock()
	sess, _, _, err := s.resolveLocked(cl, p.target)
	if err != nil {
		s.mu.Unlock()
		return failErr(err)
	}
	idxs := sess.WindowIndices()
	if len(idxs) == 0 {
		s.mu.Unlock()
		return fail("no windows")
	}
	pos := 0
	for i, idx := range idxs {
		if idx == sess.Current {
			pos = i
			break
		}
	}
	pos = (pos + delta) % len(idxs)
	if pos < 0 {
		pos += len(idxs)
	}
	sess.SelectWindow(idxs[pos])
	s.relayoutLocked(sess)
	cur := sess.Current
	s.mu.Unlock()
	s.broadcastLayout(sess)
	s.broadcastReplay(sess)
	return ok(strconv.Itoa(cur))
}

func (s *Server) cmdLastWindow(cl *peer, args []string) dispatchOut {
	p, err := parseArgs(args)
	if err != nil {
		return failErr(err)
	}
	s.mu.Lock()
	sess, _, _, err := s.resolveLocked(cl, p.target)
	if err != nil {
		s.mu.Unlock()
		return failErr(err)
	}
	if !sess.HasLast {
		s.mu.Unlock()
		return fail("no last window")
	}
	if _, ok := sess.Windows[sess.LastWindow]; !ok {
		s.mu.Unlock()
		return fail("last window is gone")
	}
	sess.SelectWindow(sess.LastWindow)
	s.relayoutLocked(sess)
	cur := sess.Current
	s.mu.Unlock()
	s.broadcastLayout(sess)
	s.broadcastReplay(sess)
	return ok(strconv.Itoa(cur))
}

func (s *Server) cmdKillWindow(cl *peer, args []string) dispatchOut {
	p, err := parseArgs(args)
	if err != nil {
		return failErr(err)
	}
	s.mu.Lock()
	_, win, _, err := s.resolveLocked(cl, p.target)
	if err != nil {
		s.mu.Unlock()
		return failErr(err)
	}
	ids := append([]uint32(nil), layout.Leaves(win.Layout)...)
	s.mu.Unlock()
	for _, id := range ids {
		s.destroyPane(session.PaneID(id), "window killed")
	}
	return ok("")
}

func (s *Server) cmdRenameWindow(cl *peer, args []string) dispatchOut {
	p, err := parseArgs(args)
	if err != nil {
		return failErr(err)
	}
	name := p.name
	if name == "" {
		name = strings.Join(p.rest, " ")
	}
	s.mu.Lock()
	sess, win, _, err := s.resolveLocked(cl, p.target)
	if err != nil {
		s.mu.Unlock()
		return failErr(err)
	}
	if name == "" {
		win.ManualName = false
		s.autoRenameLocked(win)
	} else {
		win.Name = name
		win.ManualName = true
	}
	got := win.Name
	s.recomputeSizeLocked(sess)
	s.relayoutLocked(sess)
	s.mu.Unlock()
	s.broadcastLayout(sess)
	return ok(got)
}

func (s *Server) cmdChooseWindow(cl *peer, args []string) dispatchOut {
	p, err := parseArgs(args)
	if err != nil {
		return failErr(err)
	}
	if len(p.rest) > 0 || p.target != "" {
		target := p.target
		if len(p.rest) > 0 {
			if _, err := strconv.Atoi(p.rest[0]); err == nil {
				target = ":" + p.rest[0]
			} else if target == "" {
				target = p.rest[0]
			}
		}
		s.mu.Lock()
		sess, win, _, err := s.resolveLocked(cl, target)
		if err != nil {
			s.mu.Unlock()
			return failErr(err)
		}
		sess.SelectWindow(win.Index)
		s.relayoutLocked(sess)
		s.mu.Unlock()
		s.broadcastLayout(sess)
		s.broadcastReplay(sess)
		return ok(strconv.Itoa(win.Index))
	}
	s.mu.Lock()
	sess, _, _, err := s.resolveLocked(cl, "")
	if err != nil {
		s.mu.Unlock()
		return failErr(err)
	}
	var b strings.Builder
	for _, idx := range sess.WindowIndices() {
		win := sess.Windows[idx]
		mark := " "
		if idx == sess.Current {
			mark = "*"
		}
		fmt.Fprintf(&b, "%s%d:%s\n", mark, idx, win.Name)
	}
	s.mu.Unlock()
	return ok(strings.TrimRight(b.String(), "\n"))
}

func (s *Server) cmdSplitWindow(cl *peer, args []string) dispatchOut {
	p, err := parseArgs(args)
	if err != nil {
		return failErr(err)
	}
	dir := layout.SplitVertical
	if p.h {
		dir = layout.SplitHorizontal
	}
	if p.h && p.v {
		return fail("split-window: specify only one of -h or -v")
	}
	s.mu.Lock()
	sess, win, pane, err := s.resolveLocked(cl, p.target)
	if err != nil {
		s.mu.Unlock()
		return failErr(err)
	}
	if win.Zoomed {
		win.Zoomed = false
	}
	opt := session.LayoutOptions(s.opts)
	g, err := layout.Compute(win.Layout, sess.Cols, sess.Rows, opt)
	if err != nil {
		s.mu.Unlock()
		return failErr(err)
	}
	rect, okRect := g.Leaves[uint32(pane.ID)]
	if !okRect || !layout.CanSplit(rect, dir, opt) {
		s.mu.Unlock()
		return fail("not enough space for split")
	}
	newPane, err := s.spawnPane(sess.Name, win.Index, rect.W, rect.H)
	if err != nil {
		s.mu.Unlock()
		return failErr(err)
	}
	win.Layout, err = layout.Split(win.Layout, uint32(pane.ID), uint32(newPane.ID), dir)
	if err != nil {
		s.mu.Unlock()
		newPane.MarkClosed()
		_ = newPane.PTY.Close()
		delete(s.panes, newPane.ID)
		return failErr(err)
	}
	s.owner[newPane.ID] = paneOwner{session: sess.Name, window: win.Index}
	win.Active = newPane.ID
	s.relayoutLocked(sess)
	id := session.FormatPaneID(newPane.ID)
	s.mu.Unlock()
	s.broadcastLayout(sess)
	s.broadcastReplay(sess)
	return ok(id)
}

func (s *Server) cmdKillPane(cl *peer, args []string) dispatchOut {
	p, err := parseArgs(args)
	if err != nil {
		return failErr(err)
	}
	_, _, pane, err := s.resolve(cl, p.target)
	if err != nil {
		return failErr(err)
	}
	if pane == nil {
		return fail("no pane")
	}
	s.destroyPane(pane.ID, "pane killed")
	return ok("")
}

func (s *Server) cmdBreakPane(cl *peer, args []string) dispatchOut {
	p, err := parseArgs(args)
	if err != nil {
		return failErr(err)
	}
	s.mu.Lock()
	sess, win, pane, err := s.resolveLocked(cl, p.target)
	if err != nil {
		s.mu.Unlock()
		return failErr(err)
	}
	leaves := layout.Leaves(win.Layout)
	if len(leaves) < 2 {
		s.mu.Unlock()
		return fail("break-pane: window has only one pane")
	}
	win.Layout = layout.Remove(win.Layout, uint32(pane.ID))
	win.Zoomed = false
	if win.Active == pane.ID {
		left := layout.Leaves(win.Layout)
		if len(left) > 0 {
			win.Active = session.PaneID(left[0])
		}
	}
	idx := sess.NextIndex()
	nw := &session.Window{
		Index:  idx,
		Name:   pane.Title,
		Layout: layout.Leaf(uint32(pane.ID)),
		Active: pane.ID,
	}
	sess.Windows[idx] = nw
	// The live process keeps the environment it was born with. A moved
	// pane is not respawned, so MOCHIMUX_WINDOW and the other IDs stay put.
	s.owner[pane.ID] = paneOwner{session: sess.Name, window: idx}
	sess.SelectWindow(idx)
	s.relayoutLocked(sess)
	s.mu.Unlock()
	s.broadcastLayout(sess)
	s.broadcastReplay(sess)
	return ok(strconv.Itoa(idx))
}

func (s *Server) cmdJoinPane(cl *peer, args []string) dispatchOut {
	p, err := parseArgs(args)
	if err != nil {
		return failErr(err)
	}
	if p.src == "" {
		return fail("join-pane requires -s %N")
	}
	srcID, err := session.ParsePaneID(p.src)
	if err != nil {
		return failErr(err)
	}
	s.mu.Lock()
	sess, win, dst, err := s.resolveLocked(cl, p.target)
	if err != nil {
		s.mu.Unlock()
		return failErr(err)
	}
	src := s.panes[srcID]
	own, okOwn := s.owner[srcID]
	if src == nil || !okOwn {
		s.mu.Unlock()
		return fail(fmt.Sprintf("pane %s not found", p.src))
	}
	if dst != nil && src.ID == dst.ID {
		s.mu.Unlock()
		return fail("join-pane: source and target are the same pane")
	}
	if own.session == sess.Name && own.window == win.Index {
		s.mu.Unlock()
		return fail("join-pane: pane is already in this window")
	}
	srcSess := s.sessions[own.session]
	if srcSess == nil {
		s.mu.Unlock()
		return fail("source session gone")
	}
	srcWin := srcSess.Windows[own.window]
	if srcWin == nil {
		s.mu.Unlock()
		return fail("source window gone")
	}
	if win.Zoomed {
		win.Zoomed = false
	}
	opt := session.LayoutOptions(s.opts)
	g, err := layout.Compute(win.Layout, sess.Cols, sess.Rows, opt)
	if err != nil {
		s.mu.Unlock()
		return failErr(err)
	}
	rect := g.Leaves[uint32(win.Active)]
	if !layout.CanSplit(rect, layout.SplitHorizontal, opt) {
		s.mu.Unlock()
		return fail("not enough space for split")
	}
	srcWin.Layout = layout.Remove(srcWin.Layout, uint32(src.ID))
	srcWin.Zoomed = false
	if srcWin.Layout == nil {
		delete(srcSess.Windows, srcWin.Index)
		if srcSess.Current == srcWin.Index {
			idxs := srcSess.WindowIndices()
			if len(idxs) > 0 {
				srcSess.Current = idxs[0]
			}
		}
	} else if srcWin.Active == src.ID {
		left := layout.Leaves(srcWin.Layout)
		if len(left) > 0 {
			srcWin.Active = session.PaneID(left[0])
		}
	}
	srcSessionEmpty := len(srcSess.Windows) == 0
	win.Layout, err = layout.Split(win.Layout, uint32(win.Active), uint32(src.ID), layout.SplitHorizontal)
	if err != nil {
		s.mu.Unlock()
		return failErr(err)
	}
	// join-pane moves the live process. Its environment is not refreshed.
	s.owner[src.ID] = paneOwner{session: sess.Name, window: win.Index}
	win.Active = src.ID
	if srcSessionEmpty {
		delete(s.sessions, srcSess.Name)
		if s.lastUsed == srcSess.Name {
			s.lastUsed = sess.Name
		}
	} else {
		s.relayoutLocked(srcSess)
	}
	s.relayoutLocked(sess)
	remaining := len(s.sessions)
	closing := s.closing
	s.mu.Unlock()

	if srcSessionEmpty {
		s.closeSession(srcSess, "session emptied")
		if remaining == 0 && !closing {
			s.Shutdown()
		}
	} else if srcSess != sess {
		s.broadcastLayout(srcSess)
	}
	s.broadcastLayout(sess)
	s.broadcastReplay(sess)
	return ok(session.FormatPaneID(src.ID))
}

func (s *Server) cmdResizePane(cl *peer, args []string) dispatchOut {
	p, err := parseArgs(args)
	if err != nil {
		return failErr(err)
	}
	if !p.Z {
		return fail("resize-pane: only -Z is implemented in this phase")
	}
	s.mu.Lock()
	sess, win, _, err := s.resolveLocked(cl, p.target)
	if err != nil {
		s.mu.Unlock()
		return failErr(err)
	}
	win.Zoomed = !win.Zoomed
	s.relayoutLocked(sess)
	zoomed := win.Zoomed
	s.mu.Unlock()
	s.broadcastLayout(sess)
	if zoomed {
		return ok("zoomed")
	}
	return ok("unzoomed")
}

func (s *Server) cmdSelectPane(cl *peer, args []string) dispatchOut {
	p, err := parseArgs(args)
	if err != nil {
		return failErr(err)
	}
	s.mu.Lock()
	sess, win, pane, err := s.resolveLocked(cl, p.target)
	if err != nil {
		s.mu.Unlock()
		return failErr(err)
	}
	if p.target != "" {
		if sess.Current != win.Index {
			sess.SelectWindow(win.Index)
		}
		win.Active = pane.ID
		s.relayoutLocked(sess)
		id := session.FormatPaneID(win.Active)
		s.mu.Unlock()
		s.broadcastLayout(sess)
		s.broadcastReplay(sess)
		return ok(id)
	}
	var dir layout.Direction
	switch {
	case p.L:
		dir = layout.DirLeft
	case p.R:
		dir = layout.DirRight
	case p.U:
		dir = layout.DirUp
	case p.D:
		dir = layout.DirDown
	default:
		s.mu.Unlock()
		return fail("select-pane requires -L, -R, -U, -D, or -t")
	}
	opt := session.LayoutOptions(s.opts)
	g, err := layout.Compute(win.Layout, sess.Cols, sess.Rows, opt)
	if err != nil {
		s.mu.Unlock()
		return failErr(err)
	}
	next, found := layout.Neighbor(g.Leaves, uint32(win.Active), dir)
	if found {
		win.Active = session.PaneID(next)
		s.autoRenameLocked(win)
		s.relayoutLocked(sess)
	}
	id := session.FormatPaneID(win.Active)
	s.mu.Unlock()
	s.broadcastLayout(sess)
	s.broadcastReplay(sess)
	return ok(id)
}

func (s *Server) cmdDisplayPanes(cl *peer, args []string) dispatchOut {
	p, err := parseArgs(args)
	if err != nil {
		return failErr(err)
	}
	s.mu.Lock()
	_, win, _, err := s.resolveLocked(cl, p.target)
	if err != nil {
		s.mu.Unlock()
		return failErr(err)
	}
	var b strings.Builder
	for i, id := range layout.Leaves(win.Layout) {
		pane := s.panes[session.PaneID(id)]
		title := ""
		if pane != nil {
			title = pane.Title
		}
		mark := " "
		if session.PaneID(id) == win.Active {
			mark = "*"
		}
		fmt.Fprintf(&b, "%s%d %s %s\n", mark, i, session.FormatPaneID(session.PaneID(id)), title)
	}
	s.mu.Unlock()
	return ok(strings.TrimRight(b.String(), "\n"))
}

func (s *Server) cmdListLayout(cl *peer, args []string) dispatchOut {
	p, err := parseArgs(args)
	if err != nil {
		return failErr(err)
	}
	s.mu.Lock()
	sess, win, _, err := s.resolveLocked(cl, p.target)
	if err != nil {
		s.mu.Unlock()
		return failErr(err)
	}
	msg := s.layoutMessageLocked(sess)
	var b strings.Builder
	fmt.Fprintf(&b, "session %s client %dx%d content %dx%d window %d zoom=%v active %s\n",
		msg.Session, msg.ClientCols, msg.ClientRows, msg.Cols, msg.Rows, msg.WindowIndex, msg.Zoomed, msg.ActivePane)
	b.WriteString(layout.Dump(win.Layout, 0))
	for _, pane := range msg.Panes {
		fmt.Fprintf(&b, "%s %d,%d %dx%d\n", pane.ID, pane.X, pane.Y, pane.W, pane.H)
	}
	s.mu.Unlock()
	return ok(strings.TrimRight(b.String(), "\n"))
}

func (s *Server) lookup(cl *peer) *liveSession {
	if cl == nil || !cl.attached {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessions[cl.sess]
}

func (s *Server) sessionList() protocol.SessionList {
	s.mu.Lock()
	defer s.mu.Unlock()
	var list protocol.SessionList
	for _, name := range s.sessionNamesLocked() {
		sess := s.sessions[name]
		list.Sessions = append(list.Sessions, protocol.SessionInfo{
			Name:     name,
			Windows:  len(sess.Windows),
			Panes:    sess.PaneCount(),
			Attached: len(sess.clients),
		})
	}
	return list
}

func (s *Server) sessionNamesLocked() []string {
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
	return names
}

func formatSessionList(list protocol.SessionList) string {
	if len(list.Sessions) == 0 {
		return ""
	}
	var b strings.Builder
	for i, sess := range list.Sessions {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "%s: %d windows, %d panes", sess.Name, sess.Windows, sess.Panes)
	}
	return b.String()
}
