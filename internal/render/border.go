package render

import (
	"github.com/IMetZach/mochimux/internal/layout"
)

// Single-line box drawing glyphs (U+2500 block).
const (
	glyphH  = '─' // U+2500
	glyphV  = '│' // U+2502
	glyphTL = '┌' // U+250C
	glyphTR = '┐' // U+2510
	glyphBL = '└' // U+2514
	glyphBR = '┘' // U+2518
	glyphML = '├' // U+251C
	glyphMR = '┤' // U+2524
	glyphTM = '┬' // U+252C
	glyphBM = '┴' // U+2534
	glyphX  = '┼' // U+253C
)

// BorderMask is a set of cells occupied by pane borders.
type BorderMask struct {
	W, H  int
	cells []bool
}

func newMask(w, h int) *BorderMask {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	return &BorderMask{W: w, H: h, cells: make([]bool, w*h)}
}

func (m *BorderMask) set(x, y int) {
	if m == nil || x < 0 || y < 0 || x >= m.W || y >= m.H {
		return
	}
	m.cells[y*m.W+x] = true
}

func (m *BorderMask) at(x, y int) bool {
	if m == nil || x < 0 || y < 0 || x >= m.W || y >= m.H {
		return false
	}
	return m.cells[y*m.W+x]
}

// MarkBorders fills mask from layout border rectangles. Content height is
// the window area above the status row; mask height should match.
func MarkBorders(mask *BorderMask, borders []layout.Rect) {
	for _, r := range borders {
		for y := r.Y; y < r.Y+r.H; y++ {
			for x := r.X; x < r.X+r.W; x++ {
				mask.set(x, y)
			}
		}
	}
}

// Glyph picks the single-line junction for a border cell from its neighbors.
func Glyph(mask *BorderMask, x, y int) rune {
	up := mask.at(x, y-1)
	down := mask.at(x, y+1)
	left := mask.at(x-1, y)
	right := mask.at(x+1, y)
	switch {
	case up && down && left && right:
		return glyphX
	case up && down && right:
		return glyphML
	case up && down && left:
		return glyphMR
	case left && right && down:
		return glyphTM
	case left && right && up:
		return glyphBM
	case down && right:
		return glyphTL
	case down && left:
		return glyphTR
	case up && right:
		return glyphBL
	case up && left:
		return glyphBR
	case left || right:
		return glyphH
	default:
		return glyphV
	}
}

// TouchesActive reports whether a border cell shares an edge with rect.
func TouchesActive(x, y int, r layout.Rect) bool {
	if r.W <= 0 || r.H <= 0 {
		return false
	}
	inY := y >= r.Y && y < r.Y+r.H
	inX := x >= r.X && x < r.X+r.W
	if inY && (x == r.X-1 || x == r.X+r.W) {
		return true
	}
	if inX && (y == r.Y-1 || y == r.Y+r.H) {
		return true
	}
	return false
}
