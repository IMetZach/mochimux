// Package paste stores the server-side paste-buffer stack and writes a
// buffer to a pane pty.
//
// The stack keeps the last MaxStack yanks. Index 0 is the most recent and
// is what paste-buffer writes. Buffers live for the life of the server and
// survive client detach. They are not written to disk.
//
// If the pane has bracketed paste enabled, the bytes are wrapped in
// CSI 200 ~ and CSI 201 ~ so the application can tell a paste from typing.
package paste

import (
	"fmt"
	"io"
	"strings"
	"sync"
	"unicode/utf8"
)

// MaxStack is the number of yanks retained.
const MaxStack = 10

const previewRunes = 40

// Stack is a bounded list of paste buffers, newest first.
type Stack struct {
	mu    sync.Mutex
	items []string
}

// Push records text as the newest buffer and drops the oldest past MaxStack.
// An empty string is not stored.
func (s *Stack) Push(text string) {
	if s == nil || text == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make([]string, 0, MaxStack)
	next = append(next, text)
	for _, item := range s.items {
		if len(next) >= MaxStack {
			break
		}
		next = append(next, item)
	}
	s.items = next
}

// Top returns the most recent buffer.
func (s *Stack) Top() (string, bool) {
	if s == nil {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.items) == 0 {
		return "", false
	}
	return s.items[0], true
}

// Len is the number of stored buffers.
func (s *Stack) Len() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.items)
}

// List renders index, byte size, and a one-line preview for each buffer.
func (s *Stack) List() string {
	if s == nil {
		return "(no paste buffers)"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.items) == 0 {
		return "(no paste buffers)"
	}
	var b strings.Builder
	for i, text := range s.items {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "%d  %d  %s", i, len(text), preview(text))
	}
	return b.String()
}

func preview(text string) string {
	text = strings.ReplaceAll(text, "\r", " ")
	text = strings.ReplaceAll(text, "\n", " ")
	text = strings.TrimSpace(text)
	if text == "" {
		return "(blank)"
	}
	if utf8.RuneCountInString(text) <= previewRunes {
		return text
	}
	runes := []rune(text)
	return string(runes[:previewRunes]) + "…"
}

// Write sends text to w. When bracketed is true the payload is wrapped in
// CSI 200 ~ / CSI 201 ~.
func Write(w io.Writer, text string, bracketed bool) error {
	if w == nil {
		return nil
	}
	if !bracketed {
		_, err := io.WriteString(w, text)
		return err
	}
	if _, err := io.WriteString(w, "\x1b[200~"); err != nil {
		return err
	}
	if _, err := io.WriteString(w, text); err != nil {
		return err
	}
	_, err := io.WriteString(w, "\x1b[201~")
	return err
}
