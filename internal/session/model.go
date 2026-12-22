package session

import (
	"sort"
	"sync"

	"github.com/IMetZach/mochimux/internal/layout"
	"github.com/IMetZach/mochimux/internal/ptyx"
	"github.com/IMetZach/mochimux/internal/vt"
)

const replayLimit = 64 << 10

// Options are the in-memory scope defaults from config.example.toml.
// Full TOML loading is Phase 04.
type Options struct {
	DefaultCommand  string
	DefaultShell    string
	AutomaticRename bool
	RemainOnExit    bool
	PaneBorder      bool
	PaneBorderStyle string
}

// DefaultOptions returns the example-config defaults.
func DefaultOptions() Options {
	return Options{
		AutomaticRename: true,
		RemainOnExit:    false,
		PaneBorder:      true,
		PaneBorderStyle: "single",
	}
}

// Pane is one pty-backed leaf.
type Pane struct {
	ID    PaneID
	PTY   *ptyx.Session
	Cols  int
	Rows  int
	Title string
	Dead  bool
	Term  *vt.Term

	mu     sync.Mutex
	replay []byte
	closed bool
}

// AppendReplay stores recent output for reattach and window switches.
func (p *Pane) AppendReplay(chunk []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.replay = append(p.replay, chunk...)
	if len(p.replay) > replayLimit {
		p.replay = append([]byte(nil), p.replay[len(p.replay)-replayLimit:]...)
	}
}

// Replay returns a copy of the retained output.
func (p *Pane) Replay() []byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]byte(nil), p.replay...)
}

// MarkClosed records that the pane is being torn down.
func (p *Pane) MarkClosed() {
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
}

// Closed reports whether the pane is being torn down.
func (p *Pane) Closed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.closed
}

// Window is one indexed layout in a session. Indices are stable: killing a
// window does not renumber the others (no renumber-windows in v1).
type Window struct {
	Index      int
	Name       string
	ManualName bool
	Layout     *layout.Node
	Active     PaneID
	Zoomed     bool
}

// Session is a named collection of windows with a shared current window.
// Input from any attached client goes to the current window's active pane.
type Session struct {
	Name       string
	Windows    map[int]*Window
	Current    int
	LastWindow int
	HasLast    bool

	// ClientCols/Rows are the minimum attached client terminal size,
	// including the reserved status row. Zero means no size has been set.
	ClientCols int
	ClientRows int
	// Cols/Rows are the window content size after chrome reservation.
	Cols int
	Rows int
}

// NewSession constructs an empty session. Content size starts at 80×23
// (80×24 client with a reserved status row).
func NewSession(name string) *Session {
	cols, rows := layout.ContentSize(80, 24)
	return &Session{
		Name:       name,
		Windows:    make(map[int]*Window),
		ClientCols: 80,
		ClientRows: 24,
		Cols:       cols,
		Rows:       rows,
	}
}

// WindowIndices returns window indices in ascending order.
func (s *Session) WindowIndices() []int {
	out := make([]int, 0, len(s.Windows))
	for i := range s.Windows {
		out = append(out, i)
	}
	sort.Ints(out)
	return out
}

// CurrentWindow returns the selected window, or nil.
func (s *Session) CurrentWindow() *Window {
	if s == nil {
		return nil
	}
	return s.Windows[s.Current]
}

// NextIndex is one past the highest used window index.
func (s *Session) NextIndex() int {
	max := -1
	for i := range s.Windows {
		if i > max {
			max = i
		}
	}
	return max + 1
}

// SelectWindow changes the current window and remembers the previous one.
func (s *Session) SelectWindow(index int) bool {
	if _, ok := s.Windows[index]; !ok {
		return false
	}
	if s.Current != index {
		s.LastWindow = s.Current
		s.HasLast = true
		s.Current = index
	}
	return true
}

// PaneCount is the number of panes across all windows.
func (s *Session) PaneCount() int {
	n := 0
	for _, w := range s.Windows {
		n += len(layout.Leaves(w.Layout))
	}
	return n
}

// LayoutOptions returns geometry options for these session defaults.
func LayoutOptions(opts Options) layout.Options {
	o := layout.DefaultOptions()
	o.Borders = opts.PaneBorder && opts.PaneBorderStyle != "none"
	return o
}
