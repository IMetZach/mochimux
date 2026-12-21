package paste

import (
	"bytes"
	"strings"
	"testing"
)

func TestWriteFakePty(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	if err := Write(&buf, "hello", false); err != nil {
		t.Fatal(err)
	}
	if buf.String() != "hello" {
		t.Fatalf("plain paste = %q", buf.String())
	}
	buf.Reset()
	if err := Write(&buf, "hello", true); err != nil {
		t.Fatal(err)
	}
	if buf.String() != "\x1b[200~hello\x1b[201~" {
		t.Fatalf("bracketed paste = %q", buf.String())
	}
}

func TestStackKeepsLastTen(t *testing.T) {
	t.Parallel()
	var s Stack
	for i := 0; i < 12; i++ {
		s.Push(strings.Repeat("x", i+1))
	}
	if s.Len() != MaxStack {
		t.Fatalf("len = %d", s.Len())
	}
	top, ok := s.Top()
	if !ok || top != strings.Repeat("x", 12) {
		t.Fatalf("top = %q", top)
	}
	list := s.List()
	if !strings.Contains(list, "0  12") {
		t.Fatalf("list = %q", list)
	}
	if strings.Contains(list, "  2  xx") || strings.Contains(list, "  1  x\n") || strings.HasSuffix(list, "  1  x") {
		t.Fatalf("oldest should have been dropped: %q", list)
	}
	if !strings.Contains(list, "9  3  xxx") {
		t.Fatalf("tenth buffer missing: %q", list)
	}
}

func TestEmptyList(t *testing.T) {
	t.Parallel()
	var s Stack
	if s.List() != "(no paste buffers)" {
		t.Fatalf("list = %q", s.List())
	}
	if _, ok := s.Top(); ok {
		t.Fatal("empty stack should have no top")
	}
}
