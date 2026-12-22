package server

import (
	"fmt"
	"strings"
	"time"

	"github.com/IMetZach/mochimux/internal/config"
	"github.com/IMetZach/mochimux/internal/keys"
	"github.com/IMetZach/mochimux/internal/protocol"
)

type overlayKind int

const (
	overlayNone overlayKind = iota
	overlayPrompt
	overlayListKeys
	overlayMessages
	overlayClock
	overlayNotifications
	overlayBuffers
)

func (s *Server) initClientInput(cl *peer) {
	s.mu.Lock()
	prefix := keys.Key{Name: "C-a"}
	binds := keys.Table{}
	if s.conf != nil {
		prefix = s.conf.PrefixKey
		binds = keys.Table(s.conf.Bindings)
	}
	s.mu.Unlock()
	cl.machine = keys.NewMachine(prefix, cloneBinds(binds))
}

func cloneBinds(in keys.Table) keys.Table {
	out := make(keys.Table, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (s *Server) refreshClientTables() {
	s.mu.Lock()
	prefix := keys.Key{Name: "C-a"}
	binds := keys.Table{}
	if s.conf != nil {
		prefix = s.conf.PrefixKey
		binds = keys.Table(s.conf.Bindings)
	}
	clients := make([]*peer, 0)
	for _, sess := range s.sessions {
		for cl := range sess.clients {
			clients = append(clients, cl)
		}
	}
	s.mu.Unlock()
	for _, cl := range clients {
		if cl.machine == nil {
			cl.machine = keys.NewMachine(prefix, cloneBinds(binds))
			continue
		}
		cl.machine.Prefix = prefix
		cl.machine.Binds = cloneBinds(binds)
		cl.machine.Reset()
	}
}

func (s *Server) syncMachine(cl *peer) {
	if cl == nil {
		return
	}
	s.mu.Lock()
	prefix := keys.Key{Name: "C-a"}
	binds := keys.Table{}
	if s.conf != nil {
		prefix = s.conf.PrefixKey
		binds = keys.Table(s.conf.Bindings)
	}
	s.mu.Unlock()
	if cl.machine == nil {
		cl.machine = keys.NewMachine(prefix, cloneBinds(binds))
		return
	}
	cl.machine.Prefix = prefix
	cl.machine.Binds = cloneBinds(binds)
}

func (s *Server) handleClientKey(sess *liveSession, cl *peer, name string) error {
	s.syncMachine(cl)
	k, err := keys.Parse(name)
	if err != nil {
		k = keys.Key{Name: name}
	}
	return s.handleDecodedKey(sess, cl, k)
}

func (s *Server) handleClientInput(sess *liveSession, cl *peer, data []byte) error {
	s.syncMachine(cl)
	now := time.Now()
	s.mu.Lock()
	overlay := cl.overlay
	pending := append(append([]byte(nil), cl.pending...), data...)
	cl.pending = nil
	s.mu.Unlock()

	if overlay != overlayNone {
		return s.feedDecodedBytes(sess, cl, pending, now)
	}
	if s.clientInCopy(cl) {
		return s.feedCopyBytes(sess, cl, pending)
	}
	if cl.machine.Mode() == keys.ModePrefixWait {
		return s.feedDecodedBytes(sess, cl, pending, now)
	}

	results, pane, leftover := cl.machine.FeedBytes(pending, now)
	s.mu.Lock()
	cl.pending = leftover
	s.mu.Unlock()
	if len(pane) > 0 {
		if err := s.writeActive(sess, pane); err != nil {
			return err
		}
	}
	for _, res := range results {
		if err := s.applyKeyResult(sess, cl, res); err != nil {
			return err
		}
		if cl.detached {
			return nil
		}
	}
	return nil
}

func (s *Server) feedDecodedBytes(sess *liveSession, cl *peer, data []byte, now time.Time) error {
	buf := data
	for len(buf) > 0 {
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
		if err := s.handleDecodedKey(sess, cl, k); err != nil {
			return err
		}
		if cl.detached {
			return nil
		}
	}
	return nil
}

func (s *Server) handleDecodedKey(sess *liveSession, cl *peer, k keys.Key) error {
	if cl.machine == nil {
		s.initClientInput(cl)
	}
	s.mu.Lock()
	overlay := cl.overlay
	flash := cl.flash
	s.mu.Unlock()
	if flash != "" {
		s.mu.Lock()
		cl.flash = ""
		s.mu.Unlock()
	}

	switch overlay {
	case overlayListKeys, overlayMessages, overlayClock, overlayNotifications, overlayBuffers:
		s.mu.Lock()
		cl.overlay = overlayNone
		s.mu.Unlock()
		s.sendFrame(sess, cl, true)
		return nil
	case overlayPrompt:
		return s.handlePromptKey(sess, cl, k)
	}

	if s.clientInCopy(cl) {
		return s.handleCopyKey(sess, cl, k)
	}

	res := cl.machine.Feed(k, time.Now())
	return s.applyKeyResult(sess, cl, res)
}

func (s *Server) applyKeyResult(sess *liveSession, cl *peer, res keys.Result) error {
	switch res.Action {
	case keys.ActionPane:
		if res.Key.Name != "" {
			return s.writeActive(sess, res.Key.Bytes())
		}
		return nil
	case keys.ActionLiteralPrefix:
		s.mu.Lock()
		prefix := keys.Key{Name: "C-a"}
		if s.conf != nil {
			prefix = s.conf.PrefixKey
		}
		s.mu.Unlock()
		return s.writeActive(sess, prefix.Bytes())
	case keys.ActionCommand:
		return s.runClientCommand(sess, cl, res.Command)
	default:
		return nil
	}
}

func (s *Server) runClientCommand(sess *liveSession, cl *peer, cmdline string) error {
	name, args := config.ParseCommand(cmdline)
	if name == "" {
		return nil
	}
	out := s.dispatch(cl, protocol.Command{Name: name, Args: args})
	if !out.result.OK {
		s.note(fmt.Sprintf("%s: %s", cmdline, out.result.Error))
		s.mu.Lock()
		cl.flash = out.result.Error
		s.mu.Unlock()
		s.sendFrame(sess, cl, true)
		return nil
	}
	if name == "detach-client" {
		_ = cl.write(protocol.Detach{Reason: "client request"})
		cl.detached = true
		return nil
	}
	if out.shutdown {
		s.Shutdown()
		cl.detached = true
		return nil
	}
	if cl.overlay != overlayNone || name == "copy-mode" || name == "paste-buffer" || name == "list-buffers" {
		s.sendFrame(sess, cl, true)
	}
	return nil
}

func (s *Server) handlePromptKey(sess *liveSession, cl *peer, k keys.Key) error {
	switch k.Name {
	case "Escape":
		s.mu.Lock()
		cl.overlay = overlayNone
		cl.prompt = ""
		s.mu.Unlock()
		s.sendFrame(sess, cl, true)
		return nil
	case "Enter":
		s.mu.Lock()
		line := strings.TrimSpace(cl.prompt)
		cl.overlay = overlayNone
		cl.prompt = ""
		s.mu.Unlock()
		s.sendFrame(sess, cl, true)
		if line == "" {
			return nil
		}
		return s.runClientCommand(sess, cl, line)
	case "BSpace":
		s.mu.Lock()
		r := []rune(cl.prompt)
		if len(r) > 0 {
			cl.prompt = string(r[:len(r)-1])
		}
		s.mu.Unlock()
		s.sendFrame(sess, cl, true)
		return nil
	default:
		if len([]rune(k.Name)) == 1 || k.Name == "Space" {
			ch := k.Name
			if ch == "Space" {
				ch = " "
			}
			s.mu.Lock()
			cl.prompt += ch
			s.mu.Unlock()
			s.sendFrame(sess, cl, true)
		}
		return nil
	}
}

func (s *Server) note(msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.messages = append(s.messages, time.Now().Format("15:04:05")+" "+msg)
	if len(s.messages) > 100 {
		s.messages = append([]string(nil), s.messages[len(s.messages)-100:]...)
	}
}

func (s *Server) formatListKeys() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.formatListKeysLocked()
}

func (s *Server) formatListKeysLocked() string {
	prefix := "C-a"
	binds := map[string]string{}
	if s.conf != nil {
		prefix = s.conf.Prefix
		binds = s.conf.Bindings
	}
	var b strings.Builder
	fmt.Fprintf(&b, "prefix %s\n", prefix)
	fmt.Fprintf(&b, "%s %s  send-prefix\n", prefix, prefix)
	// Stable-ish listing: inventory order, then any extras.
	seen := map[string]bool{}
	for _, cmd := range config.Inventory {
		key, ok := "", false
		for k, c := range binds {
			if c == cmd.Name {
				key, ok = k, true
				break
			}
		}
		if !ok {
			continue
		}
		fmt.Fprintf(&b, "%s %s  %s\n", prefix, key, cmd.Name)
		seen[cmd.Name] = true
	}
	for k, cmd := range binds {
		if seen[cmd] {
			continue
		}
		fmt.Fprintf(&b, "%s %s  %s\n", prefix, k, cmd)
	}
	b.WriteString("copy-mode (vi): h j k l w b 0 $ g G C-u C-d C-b C-f v V y q Escape\n")
	b.WriteString("press any key to dismiss\n")
	return strings.TrimRight(b.String(), "\n")
}

func (s *Server) formatMessages() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.messages) == 0 {
		return "(no messages)"
	}
	return strings.Join(s.messages, "\n")
}

func (s *Server) applyConfig(f *config.File) {
	s.mu.Lock()
	s.conf = f
	s.render = f.Render().Normalize()
	s.opts.DefaultCommand = f.DefaultCommand
	s.opts.DefaultShell = f.DefaultShell
	s.opts.AutomaticRename = f.AutomaticRename
	s.opts.RemainOnExit = f.RemainOnExit
	s.opts.PaneBorder = f.PaneBorder
	s.opts.PaneBorderStyle = f.PaneBorderStyle
	if !s.render.BordersEnabled() {
		s.opts.PaneBorder = false
	}
	limit := f.HistoryLimit
	if limit < 1 {
		limit = config.DefaultHistoryLimit
	}
	for _, p := range s.panes {
		if p != nil && p.Term != nil {
			p.Term.SetHistoryLimit(limit)
		}
	}
	if s.notes != nil {
		s.notes.SetMax(f.NotifyMaxQueue)
		if s.play.Active && !s.notes.Contains(s.play.ID) {
			s.play.Stop()
			if f.NotifyMode == "auto" {
				s.startPlaybackLocked(s.now())
			}
		}
	}
	sessions := make([]*liveSession, 0, len(s.sessions))
	for _, sess := range s.sessions {
		s.recomputeSizeLocked(sess)
		s.relayoutLocked(sess)
		sessions = append(sessions, sess)
	}
	s.mu.Unlock()
	s.refreshClientTables()
	for _, sess := range sessions {
		s.broadcastLayout(sess)
	}
}
