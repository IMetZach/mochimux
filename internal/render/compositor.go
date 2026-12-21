// Package render composites pane emulators, single-line borders, and the
// status line with Daifuku planes. The server owns this compositor. One
// Daifuku Screen is opened off-tty (WithoutTTY) because Daifuku supports a
// single Screen per process and the server has no user terminal.
//
// Presenter strategy: the server flattens planes into a cell grid and sends
// FrameFull / FrameDiff / Cursor. Each client blits that grid with its own
// Daifuku profile. Raw pty bytes are not the attach path.
package render

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"strings"

	"github.com/IMetZach/daifuku"

	"github.com/IMetZach/mochimux/internal/config"
	"github.com/IMetZach/mochimux/internal/layout"
	"github.com/IMetZach/mochimux/internal/protocol"
	"github.com/IMetZach/mochimux/internal/status"
	"github.com/IMetZach/mochimux/internal/vt"
)

const (
	zPane   = 1
	zBorder = 2
	zStatus = 3
	zNotify = 4
)

// PaneView is one visible pane for a paint.
type PaneView struct {
	ID     uint32
	Rect   layout.Rect
	Term   *vt.Term
	Active bool
	// Override, when set, is the copy-mode viewport for this pane. It is
	// drawn with Daifuku instead of the live terminal grid. OverrideW is
	// the row stride. CopyCursor parks the hardware cursor on the copy
	// cursor rather than the pty cursor.
	Override   []vt.Cell
	OverrideW  int
	CopyCursor bool
	CopyX      int
	CopyY      int
}

// Request is one compositor frame at session size (client min, including
// the reserved status row).
type Request struct {
	Cols, Rows  int
	ContentRows int
	Panes       []PaneView
	Borders     []layout.Rect
	Active      layout.Rect
	Cfg         config.Render
	Status      status.Context
	Now         time.Time
	// NotifyText is the visible notification string. Empty leaves the
	// region idle. NotifyWidth is the region width in cells on the status
	// row; the plane never covers pane content.
	NotifyText  string
	NotifyWidth int
	// Windows is the current session's window list, drawn on the left of
	// the status row after any notification inset.
	Windows []status.Window
}

// Grid is a painted cell grid.
type Grid struct {
	Cols, Rows int
	Cells      []protocol.Cell
	CursorX    int
	CursorY    int
	CursorOn   bool
}

// At returns the cell at x, y.
func (g Grid) At(x, y int) protocol.Cell {
	if x < 0 || y < 0 || x >= g.Cols || y >= g.Rows {
		return blankProto()
	}
	return g.Cells[y*g.Cols+x]
}

// TextRow returns printable text for row y.
func (g Grid) TextRow(y int) string {
	if y < 0 || y >= g.Rows {
		return ""
	}
	r := make([]rune, 0, g.Cols)
	for x := 0; x < g.Cols; x++ {
		c := g.At(x, y)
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

// Compositor holds the process-wide off-tty Daifuku screen and plane tree.
type Compositor struct {
	mu sync.Mutex

	scr    *daifuku.Screen
	inR    *os.File
	inW    *os.File
	out    bytes.Buffer
	cols   int
	rows   int
	panes  map[uint32]*daifuku.Plane
	border *daifuku.Plane
	status *daifuku.Plane
	notify *daifuku.Plane
}

// New opens an off-tty compositor at 80×24.
func New() (*Compositor, error) {
	c := &Compositor{panes: make(map[uint32]*daifuku.Plane)}
	if err := c.ensureScreen(80, 24); err != nil {
		return nil, err
	}
	return c, nil
}

// Close releases the Daifuku screen.
func (c *Compositor) Close() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closeScreenLocked()
}

func (c *Compositor) closeScreenLocked() {
	for id, p := range c.panes {
		p.Close()
		delete(c.panes, id)
	}
	if c.border != nil {
		c.border.Close()
		c.border = nil
	}
	if c.status != nil {
		c.status.Close()
		c.status = nil
	}
	if c.notify != nil {
		c.notify.Close()
		c.notify = nil
	}
	if c.scr != nil {
		_ = c.scr.Close()
		c.scr = nil
	}
	if c.inW != nil {
		_ = c.inW.Close()
		c.inW = nil
	}
	if c.inR != nil {
		_ = c.inR.Close()
		c.inR = nil
	}
}

func (c *Compositor) ensureScreen(cols, rows int) error {
	if cols < 1 {
		cols = 1
	}
	if rows < 1 {
		rows = 1
	}
	if c.scr != nil && c.cols == cols && c.rows == rows {
		return nil
	}
	c.closeScreenLocked()
	pr, pw, err := os.Pipe()
	if err != nil {
		return err
	}
	c.out.Reset()
	scr, err := daifuku.Open(
		daifuku.WithoutTTY(),
		daifuku.WithSize(cols, rows),
		daifuku.WithInput(pr),
		daifuku.WithOutput(&c.out),
		daifuku.WithGraphics(daifuku.GraphicsNone),
		daifuku.WithQueryTimeout(0),
	)
	if err != nil {
		_ = pr.Close()
		_ = pw.Close()
		return fmt.Errorf("daifuku open: %w", err)
	}
	c.scr = scr
	c.inR, c.inW = pr, pw
	c.cols, c.rows = cols, rows
	c.border = scr.NewPlane(0, 0, cols, rows)
	c.status = scr.NewPlane(0, rows-1, cols, 1)
	// Notification plane is created now and left empty (Phase 05). It sits
	// on the status row so a later region can occupy the left side without
	// covering panes with a modal.
	c.notify = scr.NewPlane(0, rows-1, cols, 1)
	if c.border != nil {
		c.border.SetZ(zBorder)
		c.border.SetPassthrough()
	}
	if c.status != nil {
		c.status.SetZ(zStatus)
		c.status.SetBase(daifuku.Style{})
	}
	if c.notify != nil {
		c.notify.SetZ(zNotify)
		c.notify.SetPassthrough()
	}
	return nil
}

func (c *Compositor) syncPanes(views []PaneView) {
	live := make(map[uint32]PaneView, len(views))
	for _, v := range views {
		live[v.ID] = v
	}
	for id, p := range c.panes {
		if _, ok := live[id]; !ok {
			p.Close()
			delete(c.panes, id)
		}
	}
	for _, v := range views {
		w, h := v.Rect.W, v.Rect.H
		if w < 1 {
			w = 1
		}
		if h < 1 {
			h = 1
		}
		p := c.panes[v.ID]
		if p == nil {
			p = c.scr.NewPlane(v.Rect.X, v.Rect.Y, w, h)
			if p == nil {
				continue
			}
			p.SetZ(zPane)
			p.SetBase(daifuku.Style{})
			c.panes[v.ID] = p
			continue
		}
		p.Move(v.Rect.X, v.Rect.Y)
		pw, ph := p.Size()
		if pw != w || ph != h {
			p.Resize(w, h)
		}
	}
}

// Paint draws req with Daifuku and returns the flattened session grid.
func (c *Compositor) Paint(req Request) (Grid, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cfg := req.Cfg.Normalize()
	cols, rows := req.Cols, req.Rows
	if cols < 1 {
		cols = 1
	}
	if rows < 1 {
		rows = 1
	}
	if err := c.ensureScreen(cols, rows); err != nil {
		return Grid{}, err
	}
	c.syncPanes(req.Panes)

	root := c.scr.Root()
	root.Clear()
	root.SetBase(daifuku.Style{})

	for _, v := range req.Panes {
		p := c.panes[v.ID]
		if p == nil || (v.Term == nil && v.Override == nil) {
			continue
		}
		p.Clear()
		pw, ph := p.Size()
		ow := v.OverrideW
		if ow < 1 {
			ow = pw
		}
		for y := 0; y < ph; y++ {
			for x := 0; x < pw; x++ {
				var cell vt.Cell
				if v.Override != nil {
					idx := y*ow + x
					if idx >= 0 && idx < len(v.Override) {
						cell = v.Override[idx]
					}
				} else {
					cell = v.Term.Cell(x, y)
				}
				if cell.Width == 0 {
					continue
				}
				r := cell.Rune
				if r == 0 {
					r = ' '
				}
				p.SetCell(x, y, r, cell.Style)
			}
		}
	}

	if c.border != nil {
		c.border.Clear()
		if cfg.PaneBorder {
			contentH := req.ContentRows
			if contentH < 1 {
				contentH = rows - layout.StatusRows
			}
			if contentH < 1 {
				contentH = 1
			}
			mask := newMask(cols, contentH)
			MarkBorders(mask, req.Borders)
			base := daifuku.Style{}
			active := daifuku.Style{}.WithAttr(daifuku.Bold)
			for y := 0; y < contentH; y++ {
				for x := 0; x < cols; x++ {
					if !mask.at(x, y) {
						continue
					}
					st := base
					if TouchesActive(x, y, req.Active) {
						st = active
					}
					c.border.SetCell(x, y, Glyph(mask, x, y), st)
				}
			}
		}
	}

	now := req.Now
	if now.IsZero() {
		now = time.Now()
	}
	stCtx := req.Status
	stCtx.Time = now
	stCtx.Windows = req.Windows
	stCtx.WindowFormat = cfg.StatusWindowFormat
	stCtx.WindowCurrentFormat = cfg.StatusWindowCurrentFormat
	text := status.Expand(cfg.StatusFormat, stCtx)
	if c.status != nil {
		c.status.Clear()
		c.status.Move(0, rows-1)
		sw, _ := c.status.Size()
		if sw != cols {
			c.status.Resize(cols, 1)
		}
		inset := 0
		if req.NotifyText != "" && req.NotifyWidth > 0 {
			inset = req.NotifyWidth
			if inset > cols {
				inset = cols
			}
		}
		row := status.Compose(status.ComposeOpts{
			Width:         cols,
			Text:          text,
			Align:         cfg.StatusAlign,
			LeftInset:     inset,
			Windows:       req.Windows,
			ShowWindows:   showWindowList(cfg),
			WindowFormat:  cfg.StatusWindowFormat,
			CurrentFormat: cfg.StatusWindowCurrentFormat,
			Context:       stCtx,
		})
		paintStatusRow(c.status, row)
	}
	if c.notify != nil {
		c.notify.Clear()
		nw := req.NotifyWidth
		if nw < 1 || req.NotifyText == "" {
			c.notify.Move(0, rows-1)
			pw, _ := c.notify.Size()
			if pw != cols {
				c.notify.Resize(cols, 1)
			}
		} else {
			if nw > cols {
				nw = cols
			}
			c.notify.Move(0, rows-1)
			pw, ph := c.notify.Size()
			if pw != nw || ph != 1 {
				c.notify.Resize(nw, 1)
			}
			for x := 0; x < nw; x++ {
				c.notify.SetCell(x, 0, ' ', daifuku.Style{})
			}
			c.notify.SetString(0, 0, req.NotifyText, daifuku.Style{})
		}
	}

	// Flush composites planes. Output bytes are discarded; the grid is
	// read back from plane cells.
	_ = c.scr.Flush()
	grid := c.flattenLocked()

	// Park cursor at the active pane, or at the copy cursor when this
	// paint is a copy-mode viewport.
	grid.CursorOn = false
	for _, v := range req.Panes {
		if v.CopyCursor {
			grid.CursorX = v.Rect.X + v.CopyX
			grid.CursorY = v.Rect.Y + v.CopyY
			grid.CursorOn = true
			if grid.CursorX >= cols {
				grid.CursorX = cols - 1
			}
			if grid.CursorY >= req.ContentRows && req.ContentRows > 0 {
				grid.CursorY = req.ContentRows - 1
			}
			break
		}
		if !v.Active || v.Term == nil {
			continue
		}
		cx, cy, vis := v.Term.Cursor()
		grid.CursorX = v.Rect.X + cx
		grid.CursorY = v.Rect.Y + cy
		grid.CursorOn = vis
		if grid.CursorX >= cols {
			grid.CursorX = cols - 1
		}
		if grid.CursorY >= req.ContentRows && req.ContentRows > 0 {
			grid.CursorY = req.ContentRows - 1
		}
	}
	return grid, nil
}

func showWindowList(cfg config.Render) bool {
	return cfg.StatusWindows && !strings.Contains(cfg.StatusFormat, "#{window_list}")
}

func activeWindowStyle() daifuku.Style {
	return daifuku.Style{}.WithAttr(daifuku.Bold | daifuku.Reverse)
}

func paintStatusRow(p *daifuku.Plane, row []status.Cell) {
	x := 0
	for x < len(row) {
		c := row[x]
		if c.Rune == 0 {
			x++
			continue
		}
		st := daifuku.Style{}
		if c.Active {
			st = activeWindowStyle()
		}
		p.SetCell(x, 0, c.Rune, st)
		w := daifuku.StringWidth(string(c.Rune))
		if w < 1 {
			w = 1
		}
		x += w
	}
}

func statusCellsToProto(row []status.Cell, x int) protocol.Cell {
	r := row[x]
	if r.Rune == 0 {
		return protocol.Cell{Width: 0}
	}
	w := daifuku.StringWidth(string(r.Rune))
	if w < 1 {
		w = 1
	}
	cell := protocol.Cell{Rune: r.Rune, Text: string(r.Rune), Width: w}
	if r.Active {
		attr, ul, fg, bg := styleToProto(activeWindowStyle())
		cell.Attr, cell.Underline, cell.FG, cell.BG = attr, ul, fg, bg
	}
	return cell
}

func (c *Compositor) flattenLocked() Grid {
	g := Grid{Cols: c.cols, Rows: c.rows, Cells: make([]protocol.Cell, c.cols*c.rows)}
	for i := range g.Cells {
		g.Cells[i] = blankProto()
	}
	c.blitPlane(c.scr.Root(), 0, 0, &g)
	// Non-root planes in Z order: panes, border, status, notify.
	type layered struct {
		p  *daifuku.Plane
		z  int
		ox int
		oy int
	}
	var layers []layered
	for _, p := range c.panes {
		if p == nil {
			continue
		}
		ox, oy := p.Origin()
		layers = append(layers, layered{p: p, z: p.Z(), ox: ox, oy: oy})
	}
	if c.border != nil {
		ox, oy := c.border.Origin()
		layers = append(layers, layered{p: c.border, z: c.border.Z(), ox: ox, oy: oy})
	}
	if c.status != nil {
		ox, oy := c.status.Origin()
		layers = append(layers, layered{p: c.status, z: c.status.Z(), ox: ox, oy: oy})
	}
	if c.notify != nil {
		ox, oy := c.notify.Origin()
		layers = append(layers, layered{p: c.notify, z: c.notify.Z(), ox: ox, oy: oy})
	}
	// insertion sort by Z
	for i := 1; i < len(layers); i++ {
		j := i
		for j > 0 && layers[j].z < layers[j-1].z {
			layers[j], layers[j-1] = layers[j-1], layers[j]
			j--
		}
	}
	for _, ly := range layers {
		c.blitPlane(ly.p, ly.ox, ly.oy, &g)
	}
	return g
}

func (c *Compositor) blitPlane(p *daifuku.Plane, ox, oy int, g *Grid) {
	if p == nil {
		return
	}
	w, h := p.Size()
	passthrough := p.Passthrough()
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			cv, ok := p.Cell(x, y)
			if !ok {
				continue
			}
			if cv.Hole {
				continue
			}
			if !cv.Drawn && passthrough {
				continue
			}
			gx, gy := ox+x, oy+y
			if gx < 0 || gy < 0 || gx >= g.Cols || gy >= g.Rows {
				continue
			}
			cell := protocol.Cell{Width: cv.Width, Rune: cv.Rune, Text: cv.Text}
			if cell.Width == 0 {
				g.Cells[gy*g.Cols+gx] = protocol.Cell{Width: 0}
				continue
			}
			if cell.Rune == 0 {
				cell.Rune = ' '
				cell.Text = " "
			}
			if cell.Width == 0 {
				cell.Width = 1
			}
			attr, ul, fg, bg := styleToProto(cv.Style)
			cell.Attr, cell.Underline, cell.FG, cell.BG = attr, ul, fg, bg
			g.Cells[gy*g.Cols+gx] = cell
		}
	}
}

// StatusBar is the client-width status row drawn after letterboxing.
type StatusBar struct {
	Text          string
	Align         string
	NotifyText    string
	NotifyWidth   int
	Windows       []status.Window
	ShowWindows   bool
	WindowFormat  string
	CurrentFormat string
	Context       status.Context
}

// Letterbox copies session onto a client-sized grid. Extra cells are filled
// with a dotted blank. The status line is redrawn on the client's bottom
// row, right-aligned to the client width, so the clock stays in the corner.
func Letterbox(session Grid, clientCols, clientRows int, statusText, align string) Grid {
	return LetterboxRegion(session, clientCols, clientRows, statusText, align, "", 0)
}

// LetterboxRegion is Letterbox plus the notification region on the left of
// the client's bottom row. notifyWidth is the session region width so every
// client sees the same slice of text.
func LetterboxRegion(session Grid, clientCols, clientRows int, statusText, align, notifyText string, notifyWidth int) Grid {
	return LetterboxStatus(session, clientCols, clientRows, StatusBar{
		Text:        statusText,
		Align:       align,
		NotifyText:  notifyText,
		NotifyWidth: notifyWidth,
	})
}

// LetterboxStatus is LetterboxRegion plus the tmux-style window list,
// recomposed at the client width so a larger client can show more windows.
func LetterboxStatus(session Grid, clientCols, clientRows int, bar StatusBar) Grid {
	if clientCols < 1 {
		clientCols = 1
	}
	if clientRows < 1 {
		clientRows = 1
	}
	out := Grid{Cols: clientCols, Rows: clientRows, Cells: make([]protocol.Cell, clientCols*clientRows)}
	dot := protocol.Cell{Rune: '·', Text: "·", Width: 1, Attr: uint16(daifuku.Dim)}
	for i := range out.Cells {
		out.Cells[i] = dot
	}
	copyW, copyH := session.Cols, session.Rows
	if copyW > clientCols {
		copyW = clientCols
	}
	if copyH > clientRows {
		copyH = clientRows
	}
	for y := 0; y < copyH; y++ {
		for x := 0; x < copyW; x++ {
			out.Cells[y*clientCols+x] = session.At(x, y)
		}
	}
	inset := 0
	if bar.NotifyText != "" && bar.NotifyWidth > 0 {
		inset = bar.NotifyWidth
		if inset > clientCols {
			inset = clientCols
		}
	}
	row := status.Compose(status.ComposeOpts{
		Width:         clientCols,
		Text:          bar.Text,
		Align:         bar.Align,
		LeftInset:     inset,
		Windows:       bar.Windows,
		ShowWindows:   bar.ShowWindows,
		WindowFormat:  bar.WindowFormat,
		CurrentFormat: bar.CurrentFormat,
		Context:       bar.Context,
	})
	y := clientRows - 1
	for x := 0; x < clientCols; x++ {
		out.Cells[y*clientCols+x] = statusCellsToProto(row, x)
	}
	if bar.NotifyText != "" && bar.NotifyWidth > 0 {
		nw := bar.NotifyWidth
		if nw > clientCols {
			nw = clientCols
		}
		blank := protocol.Cell{Rune: ' ', Text: " ", Width: 1}
		for x := 0; x < nw; x++ {
			out.Cells[y*clientCols+x] = blank
		}
		PutText(&out, 0, y, bar.NotifyText)
	}
	out.CursorX, out.CursorY, out.CursorOn = session.CursorX, session.CursorY, session.CursorOn
	if out.CursorX >= clientCols {
		out.CursorX = clientCols - 1
	}
	if out.CursorY >= clientRows-1 {
		out.CursorY = clientRows - 2
		if out.CursorY < 0 {
			out.CursorY = 0
		}
	}
	return out
}

// Diff returns changed cells between prev and next. A size change yields nil
// so the caller sends a full frame.
func Diff(prev, next Grid) []protocol.DiffCell {
	if prev.Cols != next.Cols || prev.Rows != next.Rows || len(prev.Cells) != len(next.Cells) {
		return nil
	}
	var out []protocol.DiffCell
	for y := 0; y < next.Rows; y++ {
		for x := 0; x < next.Cols; x++ {
			a := prev.At(x, y)
			b := next.At(x, y)
			if !cellsEqual(a, b) {
				out = append(out, protocol.DiffCell{X: x, Y: y, Cell: b})
			}
		}
	}
	return out
}

// FullFrame converts a grid to a protocol message.
func FullFrame(g Grid) protocol.FrameFull {
	cells := make([]protocol.Cell, len(g.Cells))
	copy(cells, g.Cells)
	return protocol.FrameFull{Cols: g.Cols, Rows: g.Rows, Cells: cells}
}

// Discard is an io.Writer used when a caller wants a sink.
var Discard io.Writer = io.Discard
