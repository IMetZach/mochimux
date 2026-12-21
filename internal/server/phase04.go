package server

import (
	"os"
	"strings"

	"github.com/IMetZach/mochimux/internal/config"
)

func (s *Server) cmdCommandPrompt(cl *peer, args []string) dispatchOut {
	if _, err := parseArgs(args); err != nil {
		return failErr(err)
	}
	if cl == nil || !cl.attached {
		return fail("command-prompt requires an attached client")
	}
	s.mu.Lock()
	cl.overlay = overlayPrompt
	cl.prompt = ""
	s.mu.Unlock()
	return ok("")
}

func (s *Server) cmdListKeys(cl *peer, args []string) dispatchOut {
	if _, err := parseArgs(args); err != nil {
		return failErr(err)
	}
	text := s.formatListKeys()
	if cl != nil && cl.attached {
		s.mu.Lock()
		cl.overlay = overlayListKeys
		s.mu.Unlock()
	}
	return ok(text)
}

func (s *Server) cmdSourceFile(cl *peer, args []string) dispatchOut {
	p, err := parseArgs(args)
	if err != nil {
		return failErr(err)
	}
	path := ""
	if len(p.rest) > 0 {
		path = resolveSourcePath(p.rest[0])
	}
	s.mu.Lock()
	if path == "" && s.conf != nil {
		path = s.conf.Path
	}
	s.mu.Unlock()
	if path == "" {
		return fail("source-file requires a path")
	}
	loaded, err := config.Load(path)
	if err != nil {
		s.note("source-file: " + err.Error())
		return failErr(err)
	}
	s.applyConfig(loaded)
	s.note("source-file: loaded " + path)
	return ok(path)
}

func (s *Server) cmdShowMessages(cl *peer, args []string) dispatchOut {
	if _, err := parseArgs(args); err != nil {
		return failErr(err)
	}
	text := s.formatMessages()
	if cl != nil && cl.attached {
		s.mu.Lock()
		cl.overlay = overlayMessages
		s.mu.Unlock()
	}
	return ok(text)
}

func (s *Server) cmdClockMode(cl *peer, args []string) dispatchOut {
	if _, err := parseArgs(args); err != nil {
		return failErr(err)
	}
	if cl == nil || !cl.attached {
		return fail("clock-mode requires an attached client")
	}
	s.mu.Lock()
	cl.overlay = overlayClock
	s.mu.Unlock()
	return ok("")
}

func resolveSourcePath(path string) string {
	if path == "" {
		return path
	}
	if strings.HasPrefix(path, "~") {
		if home, err := os.UserHomeDir(); err == nil {
			if path == "~" {
				return home
			}
			if strings.HasPrefix(path, "~/") {
				return home + path[1:]
			}
		}
	}
	return path
}
