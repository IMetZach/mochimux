package server

import (
	"io"
	"net"
	"os"
	"strings"
	"time"

	"github.com/IMetZach/mochimux/internal/notify"
	"github.com/IMetZach/mochimux/internal/transport"
)

func (s *Server) now() time.Time {
	if s.cfg.Now != nil {
		return s.cfg.Now()
	}
	return time.Now()
}

func (s *Server) paneEnv() []string {
	env := os.Environ()
	out := make([]string, 0, len(env)+1)
	for _, e := range env {
		if strings.HasPrefix(e, "MOCHIMUX_NOTIFY_SOCKET=") {
			continue
		}
		out = append(out, e)
	}
	if s.notifyPath != "" {
		out = append(out, "MOCHIMUX_NOTIFY_SOCKET="+s.notifyPath)
	}
	return out
}

func (s *Server) notifyLoop() {
	if s.notifyLn == nil {
		return
	}
	for {
		conn, err := s.notifyLn.Accept()
		if err != nil {
			select {
			case <-s.stopCh:
				return
			default:
				if s.isClosing() {
					return
				}
				s.log.Printf("notify accept: %v", err)
				continue
			}
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.handleNotify(conn)
		}()
	}
}

func (s *Server) handleNotify(conn transport.Conn) {
	defer conn.Close()
	if c, ok := conn.(interface{ SetDeadline(time.Time) error }); ok {
		_ = c.SetDeadline(time.Now().Add(2 * time.Second))
	} else if c, ok := conn.(net.Conn); ok {
		_ = c.SetDeadline(time.Now().Add(2 * time.Second))
	}
	data, err := io.ReadAll(io.LimitReader(conn, notify.MaxPayload+1))
	if err != nil && len(data) == 0 {
		return
	}
	if len(data) > notify.MaxPayload {
		s.log.Printf("notify: rejected payload over %d bytes", notify.MaxPayload)
		return
	}
	msgs, err := notify.ParsePayload(data)
	if err != nil {
		s.log.Printf("notify: rejected payload: %v", err)
		return
	}
	s.enqueueNotifications(msgs)
}

func (s *Server) enqueueNotifications(msgs []notify.Message) {
	if len(msgs) == 0 {
		return
	}
	now := s.now()
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return
	}
	if s.notes == nil {
		max := notify.DefaultMaxQueue
		if s.conf != nil {
			max = s.conf.NotifyMaxQueue
		}
		s.notes = notify.NewQueue(max)
	}
	for _, msg := range msgs {
		s.notes.Push(notify.Notification{
			Title:     msg.Title,
			Body:      msg.Body,
			CreatedAt: now,
		})
	}
	if s.play.Active && !s.notes.Contains(s.play.ID) {
		s.play.Stop()
	}
	mode := "manual"
	if s.conf != nil && s.conf.NotifyMode != "" {
		mode = s.conf.NotifyMode
	}
	if mode == "auto" && !s.play.Active {
		s.startPlaybackLocked(now)
	}
	sessions := s.attachedSessionsLocked()
	s.mu.Unlock()
	s.broadcastNotify(sessions)
}

func (s *Server) notifyTickLoop() {
	t := time.NewTicker(notify.MarqueeStep)
	defer t.Stop()
	for {
		select {
		case <-s.stopCh:
			return
		case <-t.C:
			s.tickPlayback()
		}
	}
}

func (s *Server) tickPlayback() {
	now := s.now()
	s.mu.Lock()
	if s.closing || !s.play.Active {
		s.mu.Unlock()
		return
	}
	duration := 5 * time.Second
	if s.conf != nil {
		duration = s.conf.NotifyDuration
	}
	changed := false
	if s.play.Expired(now, duration) {
		s.notes.Remove(s.play.ID)
		s.play.Stop()
		mode := "manual"
		if s.conf != nil && s.conf.NotifyMode != "" {
			mode = s.conf.NotifyMode
		}
		// Auto continues through the queue. Manual play-notifications also
		// walks the queue until empty; once the user started playback, keep
		// going until the queue drains or clear-notifications.
		if s.notes.Len() > 0 && (mode == "auto" || s.manualPlaying) {
			s.startPlaybackLocked(now)
		} else {
			s.manualPlaying = false
		}
		changed = true
	} else {
		// Marquee / still-visible frame.
		changed = true
	}
	sessions := s.attachedSessionsLocked()
	s.mu.Unlock()
	if changed {
		s.broadcastNotify(sessions)
	}
}

func (s *Server) startPlaybackLocked(now time.Time) {
	if s.notes == nil {
		s.play.Stop()
		return
	}
	item, ok := s.notes.Peek()
	if !ok {
		s.play.Stop()
		s.manualPlaying = false
		return
	}
	s.play.Start(item.ID, now)
}

func (s *Server) notifyPaintLocked(sess *liveSession, now time.Time) (string, int) {
	width := 80
	if sess != nil && sess.ClientCols > 0 {
		width = sess.ClientCols
	}
	size := "medium"
	format := notify.DefaultFormat
	if s.conf != nil {
		if s.conf.NotifySize != "" {
			size = s.conf.NotifySize
		}
		if s.conf.NotifyFormat != "" {
			format = s.conf.NotifyFormat
		}
	}
	region := notify.RegionWidth(size, width)
	if !s.play.Active || s.notes == nil {
		return "", region
	}
	var item notify.Notification
	found := false
	for _, n := range s.notes.Items() {
		if n.ID == s.play.ID {
			item = n
			found = true
			break
		}
	}
	if !found {
		return "", region
	}
	text := notify.ExpandFormat(format, item.Title, item.Body)
	vis := notify.Window(text, region, s.play.Offset(now))
	return vis, region
}

func (s *Server) formatNotificationsLocked() string {
	format := notify.DefaultFormat
	if s.conf != nil && s.conf.NotifyFormat != "" {
		format = s.conf.NotifyFormat
	}
	if s.notes == nil {
		return notify.FormatList(nil, format)
	}
	return notify.FormatList(s.notes.Items(), format)
}

func (s *Server) attachedSessionsLocked() []*liveSession {
	sessions := make([]*liveSession, 0, len(s.sessions))
	for _, sess := range s.sessions {
		if !sess.closed && len(sess.clients) > 0 {
			sessions = append(sessions, sess)
		}
	}
	return sessions
}

func (s *Server) broadcastNotify(sessions []*liveSession) {
	for _, sess := range sessions {
		s.broadcastFrames(sess, false)
	}
}

func (s *Server) cmdPlayNotifications(cl *peer, args []string) dispatchOut {
	if _, err := parseArgs(args); err != nil {
		return failErr(err)
	}
	now := s.now()
	s.mu.Lock()
	if s.notes == nil || s.notes.Len() == 0 {
		s.mu.Unlock()
		return ok("")
	}
	mode := "manual"
	if s.conf != nil && s.conf.NotifyMode != "" {
		mode = s.conf.NotifyMode
	}
	if s.play.Active {
		// Auto mode: no-op while an item is already on screen.
		s.mu.Unlock()
		return ok("")
	}
	if mode == "manual" {
		s.manualPlaying = true
	}
	s.startPlaybackLocked(now)
	sessions := s.attachedSessionsLocked()
	s.mu.Unlock()
	s.broadcastNotify(sessions)
	_ = cl
	return ok("")
}

func (s *Server) cmdClearNotifications(cl *peer, args []string) dispatchOut {
	if _, err := parseArgs(args); err != nil {
		return failErr(err)
	}
	s.mu.Lock()
	if s.notes != nil {
		s.notes.Clear()
	}
	s.play.Stop()
	s.manualPlaying = false
	sessions := s.attachedSessionsLocked()
	s.mu.Unlock()
	s.broadcastNotify(sessions)
	_ = cl
	return ok("")
}

func (s *Server) cmdListNotifications(cl *peer, args []string) dispatchOut {
	if _, err := parseArgs(args); err != nil {
		return failErr(err)
	}
	s.mu.Lock()
	text := s.formatNotificationsLocked()
	if cl != nil && cl.attached {
		cl.overlay = overlayNotifications
	}
	s.mu.Unlock()
	return ok(text)
}
