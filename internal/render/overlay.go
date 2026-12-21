package render

import (
	"github.com/IMetZach/daifuku"

	"github.com/IMetZach/mochimux/internal/protocol"
	"github.com/IMetZach/mochimux/internal/status"
)

// Fill paints every cell of g with spaces.
func Fill(g Grid) Grid {
	blank := protocol.Cell{Rune: ' ', Text: " ", Width: 1}
	for i := range g.Cells {
		g.Cells[i] = blank
	}
	g.CursorOn = false
	return g
}

// PutText writes s at x, y, clipping to the grid.
func PutText(g *Grid, x, y int, s string) {
	if g == nil || y < 0 || y >= g.Rows {
		return
	}
	col := x
	for _, r := range s {
		if col >= g.Cols {
			return
		}
		if col < 0 {
			col++
			continue
		}
		w := daifuku.StringWidth(string(r))
		if w < 1 {
			w = 1
		}
		if col+w > g.Cols {
			return
		}
		g.Cells[y*g.Cols+col] = protocol.Cell{Rune: r, Text: string(r), Width: w}
		if w == 2 && col+1 < g.Cols {
			g.Cells[y*g.Cols+col+1] = protocol.Cell{Width: 0}
		}
		col += w
	}
}

// OverlayLines fills the grid and writes lines from the top.
func OverlayLines(g Grid, lines []string) Grid {
	g = Fill(g)
	for i, line := range lines {
		if i >= g.Rows {
			break
		}
		PutText(&g, 0, i, line)
	}
	return g
}

// PaintStatusRow replaces the bottom row with text using align.
func PaintStatusRow(g Grid, text, align string) Grid {
	if g.Rows < 1 || g.Cols < 1 {
		return g
	}
	row := status.Place(text, g.Cols, align)
	y := g.Rows - 1
	for x := 0; x < g.Cols; x++ {
		r := row[x]
		if r == 0 {
			g.Cells[y*g.Cols+x] = protocol.Cell{Width: 0}
			continue
		}
		w := daifuku.StringWidth(string(r))
		if w < 1 {
			w = 1
		}
		g.Cells[y*g.Cols+x] = protocol.Cell{Rune: r, Text: string(r), Width: w}
	}
	g.CursorOn = false
	return g
}
