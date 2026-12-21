// Package vt is a small in-tree xterm emulator for one pane. It understands
// enough of VT100/xterm to run a shell and full-screen programs: UTF-8,
// wide characters (Daifuku Unicode width), cursor motion, SGR, the alternate
// screen, and OSC 0/2 titles. Sixel, Kitty graphics, and iTerm2 images are
// stripped and never forwarded.
package vt

import (
	"sync"
	"unicode/utf8"

	"github.com/IMetZach/daifuku"
)

// maxOSCBytes bounds an OSC payload. OSC 52 of a 100 KiB clipboard is about
// 137 KiB of base64, so the cap sits above that. A longer sequence is
// discarded until its terminator.
const maxOSCBytes = 256 << 10

// Cell is one column of the live screen.
type Cell struct {
	Rune  rune
	Text  string
	Width int
	Style daifuku.Style
}

func blankCell(st daifuku.Style) Cell {
	return Cell{Rune: ' ', Text: " ", Width: 1, Style: st}
}

type buffer struct {
	cols, rows int
	cells      []Cell
	wrapped    []bool
	cx, cy     int
	savedX     int
	savedY     int
	savedStyle daifuku.Style
}

func newBuffer(cols, rows int) *buffer {
	if cols < 1 {
		cols = 1
	}
	if rows < 1 {
		rows = 1
	}
	b := &buffer{cols: cols, rows: rows, cells: make([]Cell, cols*rows), wrapped: make([]bool, rows)}
	b.clear(daifuku.Style{})
	return b
}

func (b *buffer) idx(x, y int) int { return y*b.cols + x }

func (b *buffer) at(x, y int) Cell {
	if x < 0 || y < 0 || x >= b.cols || y >= b.rows {
		return blankCell(daifuku.Style{})
	}
	return b.cells[b.idx(x, y)]
}

func (b *buffer) set(x, y int, c Cell) {
	if x < 0 || y < 0 || x >= b.cols || y >= b.rows {
		return
	}
	b.cells[b.idx(x, y)] = c
}

func (b *buffer) clear(st daifuku.Style) {
	blank := blankCell(st)
	for i := range b.cells {
		b.cells[i] = blank
	}
	for i := range b.wrapped {
		b.wrapped[i] = false
	}
}

func (b *buffer) resize(cols, rows int, st daifuku.Style) {
	if cols < 1 {
		cols = 1
	}
	if rows < 1 {
		rows = 1
	}
	nb := newBuffer(cols, rows)
	nb.clear(st)
	copyW, copyH := cols, rows
	if b.cols < copyW {
		copyW = b.cols
	}
	if b.rows < copyH {
		copyH = b.rows
	}
	for y := 0; y < copyH; y++ {
		for x := 0; x < copyW; x++ {
			nb.set(x, y, b.at(x, y))
		}
		if y < len(b.wrapped) {
			nb.wrapped[y] = b.wrapped[y]
		}
	}
	b.cols, b.rows, b.cells, b.wrapped = nb.cols, nb.rows, nb.cells, nb.wrapped
	if b.cx >= cols {
		b.cx = cols - 1
	}
	if b.cy >= rows {
		b.cy = rows - 1
	}
	if b.cx < 0 {
		b.cx = 0
	}
	if b.cy < 0 {
		b.cy = 0
	}
}

// Term is one pane's virtual terminal.
type Term struct {
	mu sync.Mutex

	primary *buffer
	alt     *buffer
	useAlt  bool

	style      daifuku.Style
	cursorOn   bool
	wrap       bool
	origin     bool
	scrollTop  int
	scrollBot  int
	title      string
	titleDirty bool

	pending []byte
	state   parseState
	csi     []byte
	osc     []byte
	oscEsc  bool
	oscDrop bool
	str     []byte
	strEsc  bool

	history     History
	bracketed   bool
	pendingClip []string
}

type parseState int

const (
	stGround parseState = iota
	stEsc
	stCSI
	stOSC
	stString // DCS/APC/PM/SOS, consumed until ST
)

// New returns a blank terminal of the given size.
func New(cols, rows int) *Term {
	t := &Term{
		primary:   newBuffer(cols, rows),
		alt:       newBuffer(cols, rows),
		cursorOn:  true,
		wrap:      true,
		scrollBot: rows - 1,
		history:   History{Limit: DefaultHistoryLimit},
	}
	if t.scrollBot < 0 {
		t.scrollBot = 0
	}
	return t
}

func (t *Term) buf() *buffer {
	if t.useAlt {
		return t.alt
	}
	return t.primary
}

// Size is the live grid.
func (t *Term) Size() (cols, rows int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	b := t.buf()
	return b.cols, b.rows
}

// Resize changes both primary and alternate screens.
func (t *Term) Resize(cols, rows int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.primary.resize(cols, rows, daifuku.Style{})
	t.alt.resize(cols, rows, daifuku.Style{})
	t.scrollTop = 0
	t.scrollBot = t.buf().rows - 1
}

// Feed consumes pty output. Incomplete UTF-8 and escape sequences are held
// until the next call.
func (t *Term) Feed(p []byte) {
	if len(p) == 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	data := p
	if len(t.pending) > 0 {
		data = append(append([]byte(nil), t.pending...), p...)
		t.pending = t.pending[:0]
	}
	i := 0
	for i < len(data) {
		switch t.state {
		case stGround:
			n := t.feedGround(data[i:])
			if n <= 0 {
				t.pending = append(t.pending[:0], data[i:]...)
				return
			}
			i += n
		case stEsc:
			n := t.feedEsc(data[i:])
			if n <= 0 {
				t.pending = append(t.pending[:0], data[i:]...)
				return
			}
			i += n
		case stCSI:
			n := t.feedCSI(data[i:])
			if n <= 0 {
				t.pending = append(t.pending[:0], data[i:]...)
				return
			}
			i += n
		case stOSC:
			n := t.feedOSC(data[i:])
			if n <= 0 {
				t.pending = append(t.pending[:0], data[i:]...)
				return
			}
			i += n
		case stString:
			n := t.feedString(data[i:])
			if n <= 0 {
				t.pending = append(t.pending[:0], data[i:]...)
				return
			}
			i += n
		}
	}
}

func (t *Term) feedGround(data []byte) int {
	b := data[0]
	switch b {
	case 0x1b:
		t.state = stEsc
		return 1
	case '\n', 0x0b, 0x0c:
		t.lineFeed()
		return 1
	case '\r':
		t.buf().cx = 0
		return 1
	case '\b':
		if t.buf().cx > 0 {
			t.buf().cx--
		}
		return 1
	case '\t':
		t.tab()
		return 1
	case 0x07, 0x00, 0x0e, 0x0f:
		return 1
	}
	if b < 0x20 {
		return 1
	}
	if !utf8.FullRune(data) {
		return 0
	}
	r, n := utf8.DecodeRune(data)
	if r == utf8.RuneError && n == 1 {
		return 1
	}
	t.putRune(r)
	return n
}

func (t *Term) feedEsc(data []byte) int {
	if len(data) == 0 {
		return 0
	}
	c := data[0]
	switch c {
	case '[':
		t.state = stCSI
		t.csi = t.csi[:0]
		return 1
	case ']':
		t.state = stOSC
		t.osc = t.osc[:0]
		t.oscEsc = false
		t.oscDrop = false
		return 1
	case 'P', '_', '^', 'X':
		// DCS (sixel), APC (Kitty), PM, SOS: strip until ST.
		t.state = stString
		t.str = t.str[:0]
		t.strEsc = false
		return 1
	case '7':
		t.saveCursor()
		t.state = stGround
		return 1
	case '8':
		t.restoreCursor()
		t.state = stGround
		return 1
	case 'D':
		t.lineFeed()
		t.state = stGround
		return 1
	case 'E':
		t.buf().cx = 0
		t.lineFeed()
		t.state = stGround
		return 1
	case 'M':
		t.reverseIndex()
		t.state = stGround
		return 1
	case 'c':
		t.reset()
		t.state = stGround
		return 1
	default:
		t.state = stGround
		return 1
	}
}

func (t *Term) feedCSI(data []byte) int {
	for i, c := range data {
		if c >= 0x40 && c <= 0x7e {
			t.csi = append(t.csi, data[:i]...)
			t.dispatchCSI(t.csi, c)
			t.state = stGround
			t.csi = t.csi[:0]
			return i + 1
		}
		if len(t.csi)+i > 64 {
			t.state = stGround
			t.csi = t.csi[:0]
			return i + 1
		}
	}
	t.csi = append(t.csi, data...)
	return len(data)
}

func (t *Term) feedOSC(data []byte) int {
	for i, c := range data {
		if t.oscEsc {
			t.oscEsc = false
			if c == '\\' {
				if !t.oscDrop {
					t.dispatchOSC(t.osc)
				}
				t.state = stGround
				t.osc = t.osc[:0]
				t.oscDrop = false
				return i + 1
			}
			if !t.oscDrop {
				t.osc = append(t.osc, 0x1b, c)
			}
			continue
		}
		if c == 0x07 {
			if !t.oscDrop {
				t.dispatchOSC(t.osc)
			}
			t.state = stGround
			t.osc = t.osc[:0]
			t.oscDrop = false
			return i + 1
		}
		if c == 0x1b {
			t.oscEsc = true
			continue
		}
		if t.oscDrop {
			continue
		}
		t.osc = append(t.osc, c)
		if len(t.osc) > maxOSCBytes {
			t.oscDrop = true
			t.osc = t.osc[:0]
		}
	}
	return len(data)
}

func (t *Term) feedString(data []byte) int {
	for i, c := range data {
		if t.strEsc {
			t.strEsc = false
			if c == '\\' {
				t.state = stGround
				t.str = t.str[:0]
				return i + 1
			}
			continue
		}
		if c == 0x07 {
			t.state = stGround
			t.str = t.str[:0]
			return i + 1
		}
		if c == 0x1b {
			t.strEsc = true
			continue
		}
		if len(t.str) < 1<<20 {
			t.str = append(t.str, c)
		}
	}
	return len(data)
}

func (t *Term) putRune(r rune) {
	w := daifuku.StringWidth(string(r))
	if w <= 0 {
		// Combining mark: attach to the previous cell when possible.
		b := t.buf()
		x := b.cx - 1
		if x >= 0 {
			c := b.at(x, b.cy)
			if c.Width == 0 && x > 0 {
				x--
				c = b.at(x, b.cy)
			}
			if c.Width > 0 {
				c.Text += string(r)
				b.set(x, b.cy, c)
			}
		}
		return
	}
	b := t.buf()
	if b.cx+w > b.cols {
		if t.wrap {
			t.markWrapped(b)
			b.cx = 0
			t.lineFeedLocked()
		} else {
			b.cx = b.cols - w
			if b.cx < 0 {
				return
			}
		}
	}
	t.clearWideAt(b.cx, b.cy)
	if w == 2 {
		t.clearWideAt(b.cx+1, b.cy)
	}
	cell := Cell{Rune: r, Text: string(r), Width: w, Style: t.style}
	b.set(b.cx, b.cy, cell)
	if w == 2 && b.cx+1 < b.cols {
		b.set(b.cx+1, b.cy, Cell{Width: 0, Style: t.style})
	}
	b.cx += w
	if b.cx >= b.cols {
		if t.wrap {
			b.cx = b.cols // pending wrap; next graphic wraps
		} else {
			b.cx = b.cols - 1
		}
	}
}

func (t *Term) clearWideAt(x, y int) {
	b := t.buf()
	if x < 0 || y < 0 || x >= b.cols || y >= b.rows {
		return
	}
	c := b.at(x, y)
	if c.Width == 0 && x > 0 {
		b.set(x-1, y, blankCell(t.style))
		b.set(x, y, blankCell(t.style))
		return
	}
	if c.Width == 2 && x+1 < b.cols {
		b.set(x+1, y, blankCell(t.style))
	}
}

func (t *Term) tab() {
	b := t.buf()
	next := ((b.cx / 8) + 1) * 8
	if next >= b.cols {
		next = b.cols - 1
	}
	b.cx = next
}

func (t *Term) lineFeed() {
	b := t.buf()
	if b.cx >= b.cols {
		b.cx = b.cols - 1
	}
	t.lineFeedLocked()
}

func (t *Term) lineFeedLocked() {
	b := t.buf()
	if b.cy == t.scrollBot {
		t.scrollUp(1)
		return
	}
	if b.cy < b.rows-1 {
		b.cy++
	}
}

func (t *Term) reverseIndex() {
	b := t.buf()
	if b.cy == t.scrollTop {
		t.scrollDown(1)
		return
	}
	if b.cy > 0 {
		b.cy--
	}
}

func (t *Term) scrollUp(n int) {
	b := t.buf()
	top, bot := t.scrollTop, t.scrollBot
	if bot >= b.rows {
		bot = b.rows - 1
	}
	if top < 0 {
		top = 0
	}
	if n < 1 {
		n = 1
	}
	region := bot - top + 1
	if region < 1 {
		return
	}
	if n > region {
		n = region
	}
	// Only the primary screen, and only when the scroll region includes the
	// top row, moves a line off the screen and into history.
	if !t.useAlt && top == 0 {
		for i := 0; i < n; i++ {
			t.pushHistory(b, i)
		}
	}
	blank := blankCell(t.style)
	for y := top; y <= bot; y++ {
		src := y + n
		for x := 0; x < b.cols; x++ {
			if src <= bot {
				b.set(x, y, b.at(x, src))
			} else {
				b.set(x, y, blank)
			}
		}
		t.shiftWrapped(b, y, src, bot)
	}
}

func (t *Term) markWrapped(b *buffer) {
	if b.cy >= 0 && b.cy < len(b.wrapped) {
		b.wrapped[b.cy] = true
	}
}

func (t *Term) shiftWrapped(b *buffer, y, src, bot int) {
	if y < 0 || y >= len(b.wrapped) {
		return
	}
	if src <= bot && src >= 0 && src < len(b.wrapped) {
		b.wrapped[y] = b.wrapped[src]
		return
	}
	b.wrapped[y] = false
}

func (t *Term) scrollDown(n int) {
	b := t.buf()
	top, bot := t.scrollTop, t.scrollBot
	if bot >= b.rows {
		bot = b.rows - 1
	}
	if n < 1 {
		n = 1
	}
	blank := blankCell(t.style)
	for y := bot; y >= top; y-- {
		src := y - n
		for x := 0; x < b.cols; x++ {
			if src >= top {
				b.set(x, y, b.at(x, src))
			} else {
				b.set(x, y, blank)
			}
		}
		if y >= 0 && y < len(b.wrapped) {
			if src >= top && src < len(b.wrapped) {
				b.wrapped[y] = b.wrapped[src]
			} else {
				b.wrapped[y] = false
			}
		}
	}
}

func (t *Term) saveCursor() {
	b := t.buf()
	b.savedX, b.savedY = b.cx, b.cy
	b.savedStyle = t.style
}

func (t *Term) restoreCursor() {
	b := t.buf()
	b.cx, b.cy = b.savedX, b.savedY
	t.style = b.savedStyle
	t.clampCursor()
}

func (t *Term) clampCursor() {
	b := t.buf()
	if b.cx < 0 {
		b.cx = 0
	}
	if b.cy < 0 {
		b.cy = 0
	}
	if b.cx >= b.cols {
		b.cx = b.cols - 1
	}
	if b.cy >= b.rows {
		b.cy = b.rows - 1
	}
}

func (t *Term) reset() {
	cols, rows := t.primary.cols, t.primary.rows
	t.primary = newBuffer(cols, rows)
	t.alt = newBuffer(cols, rows)
	t.useAlt = false
	t.style = daifuku.Style{}
	t.cursorOn = true
	t.wrap = true
	t.origin = false
	t.scrollTop = 0
	t.scrollBot = rows - 1
}

// Cell returns the live cell at x, y.
func (t *Term) Cell(x, y int) Cell {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.buf().at(x, y)
}

// Cursor is the pane-local cursor and whether it is visible.
func (t *Term) Cursor() (x, y int, visible bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	b := t.buf()
	x, y = b.cx, b.cy
	if x >= b.cols {
		x = b.cols - 1
	}
	return x, y, t.cursorOn
}

// Title is the last OSC 0/2 title, or "".
func (t *Term) Title() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.title
}

// Snapshot copies the live grid row-major.
func (t *Term) Snapshot() (cols, rows int, cells []Cell) {
	t.mu.Lock()
	defer t.mu.Unlock()
	b := t.buf()
	out := make([]Cell, len(b.cells))
	copy(out, b.cells)
	return b.cols, b.rows, out
}

// TextRow returns the printable contents of row y, skipping continuations.
func (t *Term) TextRow(y int) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	b := t.buf()
	if y < 0 || y >= b.rows {
		return ""
	}
	var r []rune
	for x := 0; x < b.cols; x++ {
		c := b.at(x, y)
		if c.Width == 0 {
			continue
		}
		if c.Rune == 0 {
			r = append(r, ' ')
			continue
		}
		r = append(r, c.Rune)
	}
	return string(r)
}
