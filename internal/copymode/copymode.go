// Package copymode is the vi copy-mode state machine.
//
// Copy mode is per client. Keys handled here are not prefix chords and are
// not written to the pane pty. q and Escape leave. Search (/ and ?) is not
// implemented in v1.
//
// A yank with no selection copies the current logical line, trailing spaces
// trimmed, and then leaves copy mode (tmux-style). A hard line break becomes
// a trailing newline. A soft-wrapped line does not.
//
// The viewport stays where it is when new lines arrive, unless it is already
// at the bottom, in which case it follows the live screen. History lines keep
// the width they were captured at; the viewport clips wider lines and pads
// shorter ones. v1 does not reflow.
package copymode

import (
	"fmt"
	"unicode"

	"github.com/IMetZach/daifuku"

	"github.com/IMetZach/mochimux/internal/vt"
)

// Sel is the selection mode.
type Sel int

const (
	SelNone Sel = iota
	SelChar
	SelLine
)

// Line is one logical row: a history line or a live screen row.
// ID is stable across scrolls that move the row between the screen and history.
type Line struct {
	Cells   []vt.Cell
	Wrapped bool
	ID      int64
}

// State is one client's copy-mode cursor. Width and Height are the pane.
type State struct {
	TopID    int64
	CX, CY   int
	Width    int
	Height   int
	AtBottom bool
	Sel      Sel
	AnchorID int64
	AnchorX  int
}

// Result is the effect of one copy-mode key.
type Result struct {
	Exit   bool
	Yanked bool
	Yank   string
}

// Frame is the pane-sized viewport, including the copy-mode indicator.
type Frame struct {
	Width, Height int
	Cells         []vt.Cell
	CursorX       int
	CursorY       int
}

// Enter starts copy mode at the bottom of the document, with the cursor on
// the live terminal cursor.
func Enter(lines []Line, width, height, screenCursorX, screenCursorY, screenRows int) State {
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}
	st := State{Width: width, Height: height, AtBottom: true}
	if len(lines) == 0 {
		return st
	}
	top := 0
	if len(lines) > height {
		top = len(lines) - height
	}
	st.TopID = lines[top].ID
	if screenRows < 1 {
		screenRows = len(lines)
	}
	screenStart := len(lines) - screenRows
	if screenStart < 0 {
		screenStart = 0
	}
	line := screenStart + screenCursorY
	if line < 0 {
		line = 0
	}
	if line >= len(lines) {
		line = len(lines) - 1
	}
	st.moveCursor(lines, line, screenCursorX)
	st.AtBottom = true
	// Stay showing the live bottom even if the cursor sat higher on the screen.
	st.setTop(lines, top)
	st.CY = line - top
	if st.CY < 0 {
		st.CY = 0
	}
	if st.CY >= height {
		st.CY = height - 1
	}
	return st
}

// Clamp keeps the viewport and cursor inside the current document.
// A viewport that was at the bottom stays at the bottom.
func Clamp(st *State, lines []Line) {
	if st == nil {
		return
	}
	if st.Width < 1 {
		st.Width = 1
	}
	if st.Height < 1 {
		st.Height = 1
	}
	if len(lines) == 0 {
		st.CX, st.CY = 0, 0
		st.AtBottom = true
		st.TopID = 0
		return
	}
	maxTop := 0
	if len(lines) > st.Height {
		maxTop = len(lines) - st.Height
	}
	top := 0
	if st.AtBottom {
		top = maxTop
	} else {
		top = topIndex(*st, lines)
		if top > maxTop {
			top = maxTop
		}
	}
	st.TopID = lines[top].ID
	st.AtBottom = top == maxTop
	if st.CY < 0 {
		st.CY = 0
	}
	if st.CY >= st.Height {
		st.CY = st.Height - 1
	}
	if top+st.CY >= len(lines) {
		st.CY = len(lines) - top - 1
		if st.CY < 0 {
			st.CY = 0
		}
	}
	if st.CX < 0 {
		st.CX = 0
	}
	if st.CX >= st.Width {
		st.CX = st.Width - 1
	}
	line := top + st.CY
	if line >= 0 && line < len(lines) {
		st.CX = snapCol(lines[line], st.CX, st.Width)
	}
}

// Handle applies one vi key. Unknown keys are ignored.
func Handle(st *State, lines []Line, width, height int, key string) Result {
	if st == nil {
		return Result{}
	}
	st.Width = width
	st.Height = height
	Clamp(st, lines)
	switch key {
	case "q", "Escape":
		return Result{Exit: true}
	case "y":
		if len(lines) == 0 {
			return Result{Exit: true}
		}
		text := yank(*st, lines)
		if text == "" {
			return Result{Exit: true}
		}
		return Result{Exit: true, Yanked: true, Yank: text}
	case "v":
		toggleSel(st, lines, SelChar)
	case "V":
		toggleSel(st, lines, SelLine)
	case "h", "j", "k", "l", "w", "b", "0", "$", "g", "G", "C-u", "C-d", "C-b", "C-f":
		motion(st, lines, key)
	}
	return Result{}
}

// Render draws the viewport. The top row carries a reverse-video indicator
// "copy <scrolled>/<historyLen>" on the right.
func Render(st State, lines []Line, width, height, histLen int) Frame {
	if width < 1 {
		width = 1
	}
	if height < 1 {
		height = 1
	}
	st.Width = width
	st.Height = height
	Clamp(&st, lines)
	cells := make([]vt.Cell, width*height)
	top := topIndex(st, lines)
	for y := 0; y < height; y++ {
		li := top + y
		var row []vt.Cell
		if li >= 0 && li < len(lines) {
			row = lines[li].Cells
		}
		for x := 0; x < width; x++ {
			cell := vt.Cell{Rune: ' ', Text: " ", Width: 1}
			if x < len(row) {
				cell = row[x]
				if cell.Width == 0 {
					// continuation
				} else if cell.Rune == 0 {
					cell.Rune = ' '
					if cell.Text == "" {
						cell.Text = " "
					}
					if cell.Width < 1 {
						cell.Width = 1
					}
				}
			}
			if cellSelected(st, lines, li, x) {
				cell.Style.Attr ^= daifuku.Reverse
			}
			cells[y*width+x] = cell
		}
	}
	ind := fmt.Sprintf("copy %d/%d", scrolled(st, lines), histLen)
	placeIndicator(cells, width, ind)
	cx, cy := st.CX, st.CY
	if cx < 0 {
		cx = 0
	}
	if cy < 0 {
		cy = 0
	}
	if cx >= width {
		cx = width - 1
	}
	if cy >= height {
		cy = height - 1
	}
	return Frame{Width: width, Height: height, Cells: cells, CursorX: cx, CursorY: cy}
}

func toggleSel(st *State, lines []Line, mode Sel) {
	if st.Sel == mode {
		st.Sel = SelNone
		return
	}
	st.Sel = mode
	line := currentLine(*st, lines)
	if line >= 0 && line < len(lines) {
		st.AnchorID = lines[line].ID
	}
	st.AnchorX = st.CX
}

func motion(st *State, lines []Line, key string) {
	if len(lines) == 0 {
		return
	}
	top := topIndex(*st, lines)
	line := top + st.CY
	if line >= len(lines) {
		line = len(lines) - 1
	}
	if line < 0 {
		line = 0
	}
	switch key {
	case "h":
		st.moveCursor(lines, line, prevCol(lines[line], st.CX, st.Width))
	case "l":
		st.moveCursor(lines, line, nextCol(lines[line], st.CX, st.Width))
	case "k":
		st.moveCursor(lines, line-1, st.CX)
	case "j":
		st.moveCursor(lines, line+1, st.CX)
	case "0":
		st.moveCursor(lines, line, 0)
	case "$":
		st.moveCursor(lines, line, endCol(lines[line], st.Width))
	case "w":
		nl, nc := wordForward(lines, line, st.CX, st.Width)
		st.moveCursor(lines, nl, nc)
	case "b":
		nl, nc := wordBackward(lines, line, st.CX, st.Width)
		st.moveCursor(lines, nl, nc)
	case "g":
		st.moveCursor(lines, 0, 0)
	case "G":
		st.AtBottom = true
		st.moveCursor(lines, len(lines)-1, 0)
	case "C-u":
		st.setTop(lines, top-half(st.Height))
	case "C-d":
		st.setTop(lines, top+half(st.Height))
	case "C-b":
		st.setTop(lines, top-page(st.Height))
	case "C-f":
		st.setTop(lines, top+page(st.Height))
	}
}

func half(height int) int {
	n := height / 2
	if n < 1 {
		return 1
	}
	return n
}

func page(height int) int {
	if height < 1 {
		return 1
	}
	return height
}

func (st *State) moveCursor(lines []Line, line, col int) {
	if len(lines) == 0 {
		return
	}
	if line < 0 {
		line = 0
	}
	if line >= len(lines) {
		line = len(lines) - 1
	}
	top := topIndex(*st, lines)
	if line < top {
		top = line
	}
	if st.Height < 1 {
		st.Height = 1
	}
	if line >= top+st.Height {
		top = line - st.Height + 1
	}
	st.setTop(lines, top)
	top = topIndex(*st, lines)
	st.CY = line - top
	if st.CY < 0 {
		st.CY = 0
	}
	if st.CY >= st.Height {
		st.CY = st.Height - 1
	}
	st.CX = snapCol(lines[line], col, st.Width)
}

func (st *State) setTop(lines []Line, top int) {
	if len(lines) == 0 {
		st.AtBottom = true
		return
	}
	if top < 0 {
		top = 0
	}
	maxTop := 0
	if len(lines) > st.Height {
		maxTop = len(lines) - st.Height
	}
	if top > maxTop {
		top = maxTop
	}
	st.TopID = lines[top].ID
	st.AtBottom = top == maxTop
	if top+st.CY >= len(lines) {
		st.CY = len(lines) - top - 1
		if st.CY < 0 {
			st.CY = 0
		}
	}
}

func topIndex(st State, lines []Line) int {
	if len(lines) == 0 {
		return 0
	}
	for i, ln := range lines {
		if ln.ID == st.TopID {
			return i
		}
	}
	if st.AtBottom && len(lines) > st.Height {
		return len(lines) - st.Height
	}
	for i, ln := range lines {
		if ln.ID >= st.TopID {
			return i
		}
	}
	if len(lines) > st.Height && st.Height > 0 {
		return len(lines) - st.Height
	}
	return 0
}

func currentLine(st State, lines []Line) int {
	if len(lines) == 0 {
		return -1
	}
	line := topIndex(st, lines) + st.CY
	if line < 0 {
		return 0
	}
	if line >= len(lines) {
		return len(lines) - 1
	}
	return line
}

func lineIndexOfID(lines []Line, id int64) int {
	for i, ln := range lines {
		if ln.ID == id {
			return i
		}
	}
	return -1
}

func snapCol(line Line, col, width int) int {
	if width < 1 {
		width = 1
	}
	if col < 0 {
		col = 0
	}
	if col >= width {
		col = width - 1
	}
	if col > 0 && col < len(line.Cells) && line.Cells[col].Width == 0 {
		col--
	}
	return col
}

func prevCol(line Line, col, width int) int {
	if col <= 0 {
		return 0
	}
	n := col - 1
	for n > 0 && n < len(line.Cells) && line.Cells[n].Width == 0 {
		n--
	}
	return snapCol(line, n, width)
}

func nextCol(line Line, col, width int) int {
	nLine, nCol, ok := stepForward([]Line{line}, 0, col, width)
	if !ok || nLine != 0 {
		return col
	}
	return nCol
}

func endCol(line Line, width int) int {
	limit := width
	if limit > len(line.Cells) {
		limit = len(line.Cells)
	}
	last := 0
	for x := 0; x < limit; x++ {
		c := line.Cells[x]
		if c.Width == 0 {
			continue
		}
		if c.Rune != 0 && c.Rune != ' ' {
			last = x
		}
	}
	return last
}

func stepForward(lines []Line, line, col, width int) (int, int, bool) {
	if len(lines) == 0 || line < 0 || line >= len(lines) {
		return 0, 0, false
	}
	if width < 1 {
		width = 1
	}
	cells := lines[line].Cells
	n := col + 1
	if col >= 0 && col < len(cells) && cells[col].Width > 1 {
		n = col + cells[col].Width
	}
	for n < width {
		if n < len(cells) && cells[n].Width == 0 {
			n++
			continue
		}
		return line, n, true
	}
	if line+1 < len(lines) {
		return line + 1, 0, true
	}
	return 0, 0, false
}

func stepBack(lines []Line, line, col, width int) (int, int, bool) {
	if len(lines) == 0 || line < 0 || line >= len(lines) {
		return 0, 0, false
	}
	if width < 1 {
		width = 1
	}
	if col > 0 {
		n := col - 1
		cells := lines[line].Cells
		for n > 0 && n < len(cells) && cells[n].Width == 0 {
			n--
		}
		return line, n, true
	}
	if line == 0 {
		return 0, 0, false
	}
	prev := line - 1
	n := width - 1
	cells := lines[prev].Cells
	for n > 0 && n < len(cells) && cells[n].Width == 0 {
		n--
	}
	return prev, n, true
}

func classAt(line Line, x, width int) int {
	if x < 0 || x >= width {
		return 0
	}
	if x >= len(line.Cells) {
		return 0
	}
	c := line.Cells[x]
	if c.Width == 0 {
		return 0
	}
	r := c.Rune
	if r == 0 || unicode.IsSpace(r) {
		return 0
	}
	if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
		return 1
	}
	return 2
}

func wordForward(lines []Line, line, col, width int) (int, int) {
	if len(lines) == 0 {
		return 0, 0
	}
	startCls := classAt(lines[line], col, width)
	nLine, nCol, ok := stepForward(lines, line, col, width)
	if !ok {
		return line, col
	}
	line, col = nLine, nCol
	if startCls != 0 {
		for classAt(lines[line], col, width) == startCls {
			nLine, nCol, ok = stepForward(lines, line, col, width)
			if !ok {
				return line, col
			}
			line, col = nLine, nCol
		}
	}
	for classAt(lines[line], col, width) == 0 {
		nLine, nCol, ok = stepForward(lines, line, col, width)
		if !ok {
			return line, col
		}
		// Don't walk off the start of a word we already reached via a blank.
		if classAt(lines[nLine], nCol, width) == 0 {
			line, col = nLine, nCol
			continue
		}
		return nLine, nCol
	}
	return line, col
}

func wordBackward(lines []Line, line, col, width int) (int, int) {
	if len(lines) == 0 {
		return 0, 0
	}
	nLine, nCol, ok := stepBack(lines, line, col, width)
	if !ok {
		return line, col
	}
	line, col = nLine, nCol
	for classAt(lines[line], col, width) == 0 {
		nLine, nCol, ok = stepBack(lines, line, col, width)
		if !ok {
			return line, col
		}
		line, col = nLine, nCol
	}
	cls := classAt(lines[line], col, width)
	for {
		nLine, nCol, ok = stepBack(lines, line, col, width)
		if !ok {
			return line, col
		}
		if classAt(lines[nLine], nCol, width) != cls {
			return line, col
		}
		line, col = nLine, nCol
	}
}

func yank(st State, lines []Line) string {
	if len(lines) == 0 {
		return ""
	}
	cur := currentLine(st, lines)
	if cur < 0 {
		return ""
	}
	switch st.Sel {
	case SelLine:
		a := lineIndexOfID(lines, st.AnchorID)
		if a < 0 {
			a = cur
		}
		b := cur
		if a > b {
			a, b = b, a
		}
		var buf []byte
		for i := a; i <= b; i++ {
			buf = append(buf, lineBytes(lines[i], 0, -1, true, true)...)
		}
		return string(buf)
	case SelChar:
		aLine := lineIndexOfID(lines, st.AnchorID)
		aCol := st.AnchorX
		if aLine < 0 {
			aLine = cur
		}
		bLine, bCol := cur, st.CX
		if aLine > bLine || (aLine == bLine && aCol > bCol) {
			aLine, bLine = bLine, aLine
			aCol, bCol = bCol, aCol
		}
		var buf []byte
		if aLine == bLine {
			buf = append(buf, lineBytes(lines[aLine], aCol, bCol, false, false)...)
			return string(buf)
		}
		buf = append(buf, lineBytes(lines[aLine], aCol, -1, false, true)...)
		for i := aLine + 1; i < bLine; i++ {
			buf = append(buf, lineBytes(lines[i], 0, -1, false, true)...)
		}
		buf = append(buf, lineBytes(lines[bLine], 0, bCol, false, false)...)
		return string(buf)
	default:
		return string(lineBytes(lines[cur], 0, -1, true, true))
	}
}

// lineBytes copies columns [from, to] inclusive. to < 0 means through the end.
// trimRight drops trailing spaces. withBreak appends a newline when the line
// is not a soft wrap.
func lineBytes(line Line, from, to int, trimRight, withBreak bool) []byte {
	if from < 0 {
		from = 0
	}
	end := len(line.Cells) - 1
	if to >= 0 && to < end {
		end = to
	}
	if trimRight {
		for end >= from && blankAt(line, end) {
			end--
		}
	}
	var buf []byte
	for x := from; x <= end && x < len(line.Cells); x++ {
		c := line.Cells[x]
		if c.Width == 0 {
			continue
		}
		if c.Rune == 0 {
			buf = append(buf, ' ')
			continue
		}
		if c.Text != "" {
			buf = append(buf, c.Text...)
		} else {
			buf = append(buf, string(c.Rune)...)
		}
	}
	if withBreak && !line.Wrapped {
		buf = append(buf, '\n')
	}
	return buf
}

func blankAt(line Line, x int) bool {
	if x < 0 || x >= len(line.Cells) {
		return true
	}
	c := line.Cells[x]
	if c.Width == 0 {
		return true
	}
	return c.Rune == 0 || c.Rune == ' '
}

func cellSelected(st State, lines []Line, line, col int) bool {
	if st.Sel == SelNone || line < 0 || line >= len(lines) {
		return false
	}
	cur := currentLine(st, lines)
	anchor := lineIndexOfID(lines, st.AnchorID)
	if anchor < 0 {
		anchor = cur
	}
	if st.Sel == SelLine {
		lo, hi := anchor, cur
		if lo > hi {
			lo, hi = hi, lo
		}
		return line >= lo && line <= hi
	}
	aL, aC := anchor, st.AnchorX
	bL, bC := cur, st.CX
	if aL > bL || (aL == bL && aC > bC) {
		aL, bL = bL, aL
		aC, bC = bC, aC
	}
	if line < aL || line > bL {
		return false
	}
	if line == aL && col < aC {
		return false
	}
	if line == bL && col > bC {
		return false
	}
	return true
}

func scrolled(st State, lines []Line) int {
	if len(lines) == 0 || st.Height < 1 {
		return 0
	}
	maxTop := 0
	if len(lines) > st.Height {
		maxTop = len(lines) - st.Height
	}
	d := maxTop - topIndex(st, lines)
	if d < 0 {
		return 0
	}
	return d
}

func placeIndicator(cells []vt.Cell, width int, text string) {
	if width <= 0 || len(cells) < width || text == "" {
		return
	}
	runes := []rune(text)
	if len(runes) > width {
		runes = runes[len(runes)-width:]
	}
	start := width - len(runes)
	if start > 0 && cells[start].Width == 0 {
		cells[start-1] = vt.Cell{Rune: ' ', Text: " ", Width: 1}
	}
	style := daifuku.Style{}.WithAttr(daifuku.Reverse)
	for i, r := range runes {
		cells[start+i] = vt.Cell{Rune: r, Text: string(r), Width: 1, Style: style}
	}
}
