package vt

import "strings"

// DefaultHistoryLimit is the per-pane scrollback cap.
const DefaultHistoryLimit = 1000

// HistoryLine is one row that scrolled off the primary screen.
// Cells keep the styles needed to repaint. Wrapped is true when the row
// ended in a soft wrap rather than a hard newline.
//
// v1 does not reflow history on resize. A line keeps the width it had when
// it was captured. Copy mode clips a wider line to the pane and pads a
// shorter one.
type HistoryLine struct {
	Cells   []Cell
	Wrapped bool
}

// Text is the row with trailing spaces removed, for tests and previews.
func (l HistoryLine) Text() string {
	return strings.TrimRight(lineText(l.Cells), " ")
}

// History is the scrollback for one terminal. Lines leave the front when
// the length passes Limit. Dropped counts lines discarded from the front so
// a copy-mode cursor can keep a stable id (Dropped + index).
type History struct {
	Limit   int
	Lines   []HistoryLine
	Dropped int64
}

// HistorySnapshot is a copy of the scrollback plus the live screen.
type HistorySnapshot struct {
	History History
	Screen  []HistoryLine
	CursorX int
	CursorY int
}

func (h *History) append(line HistoryLine) {
	if h.Limit < 1 {
		return
	}
	h.Lines = append(h.Lines, line)
	extra := len(h.Lines) - h.Limit
	if extra > 0 {
		h.Lines = append([]HistoryLine(nil), h.Lines[extra:]...)
		h.Dropped += int64(extra)
	}
}

func (h *History) setLimit(n int) {
	if n < 1 {
		n = 1
	}
	h.Limit = n
	if len(h.Lines) > n {
		extra := len(h.Lines) - n
		h.Lines = append([]HistoryLine(nil), h.Lines[extra:]...)
		h.Dropped += int64(extra)
	}
}

func (h History) clone() History {
	out := History{Limit: h.Limit, Dropped: h.Dropped, Lines: make([]HistoryLine, len(h.Lines))}
	for i, ln := range h.Lines {
		out.Lines[i] = cloneHistoryLine(ln)
	}
	return out
}

func cloneHistoryLine(ln HistoryLine) HistoryLine {
	cells := make([]Cell, len(ln.Cells))
	copy(cells, ln.Cells)
	return HistoryLine{Cells: cells, Wrapped: ln.Wrapped}
}

func lineText(cells []Cell) string {
	var b strings.Builder
	for _, c := range cells {
		if c.Width == 0 {
			continue
		}
		if c.Rune == 0 {
			b.WriteByte(' ')
			continue
		}
		if c.Text != "" {
			b.WriteString(c.Text)
			continue
		}
		b.WriteRune(c.Rune)
	}
	return b.String()
}

// SetHistoryLimit changes the cap and drops the oldest lines immediately
// when the new limit is smaller.
func (t *Term) SetHistoryLimit(n int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.history.setLimit(n)
}

// HistoryLen is the number of stored scrollback lines.
func (t *Term) HistoryLen() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.history.Lines)
}

// HistoryLineAt returns a copy of history line i.
func (t *Term) HistoryLineAt(i int) (HistoryLine, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if i < 0 || i >= len(t.history.Lines) {
		return HistoryLine{}, false
	}
	return cloneHistoryLine(t.history.Lines[i]), true
}

// SnapshotScrollback copies history and the live screen under one lock.
// The live screen is whichever buffer is showing, including the alternate
// screen. History only contains primary-screen lines that scrolled off the top.
func (t *Term) SnapshotScrollback() HistorySnapshot {
	t.mu.Lock()
	defer t.mu.Unlock()
	b := t.buf()
	screen := make([]HistoryLine, b.rows)
	for y := 0; y < b.rows; y++ {
		screen[y] = captureRow(b, y)
	}
	cx, cy := b.cx, b.cy
	if cx >= b.cols {
		cx = b.cols - 1
	}
	if cx < 0 {
		cx = 0
	}
	return HistorySnapshot{
		History: t.history.clone(),
		Screen:  screen,
		CursorX: cx,
		CursorY: cy,
	}
}

// BracketedPaste reports whether the pane asked for bracketed paste (mode 2004).
func (t *Term) BracketedPaste() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.bracketed
}

// TakeClipboard returns OSC 52 text the pane application emitted since the
// last call. Payloads over the OSC 52 cap are not queued.
func (t *Term) TakeClipboard() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := t.pendingClip
	t.pendingClip = nil
	return out
}

func (t *Term) pushHistory(b *buffer, y int) {
	if t.useAlt || t.history.Limit < 1 {
		return
	}
	t.history.append(captureRow(b, y))
}

func captureRow(b *buffer, y int) HistoryLine {
	cells := make([]Cell, b.cols)
	for x := 0; x < b.cols; x++ {
		cells[x] = b.at(x, y)
	}
	wrapped := false
	if y >= 0 && y < len(b.wrapped) {
		wrapped = b.wrapped[y]
	}
	return HistoryLine{Cells: cells, Wrapped: wrapped}
}
