package client

import (
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/IMetZach/daifuku"

	"github.com/IMetZach/mochimux/internal/protocol"
	"github.com/IMetZach/mochimux/internal/render"
)

// Display is the client-side presenter. Phase 03 blits server cell grids.
// The client does not create pane planes or compute splits.
type Display interface {
	WriteOutput(p []byte) error
	ApplyFull(protocol.FrameFull) error
	ApplyDiff(protocol.FrameDiff) error
	ApplyCursor(protocol.Cursor) error
	Resize(cols, rows int) error
	Close() error
}

// WriterDisplay reconstructs the cell grid and writes visible text. Tests
// that attach without a real tty use this so pane output remains searchable.
type WriterDisplay struct {
	W io.Writer

	mu    sync.Mutex
	cols  int
	rows  int
	cells []protocol.Cell
}

// WriteOutput implements Display. Raw pty bytes are a debug channel.
func (d *WriterDisplay) WriteOutput(p []byte) error {
	if d.W == nil {
		return nil
	}
	_, err := d.W.Write(p)
	return err
}

func (d *WriterDisplay) ensure(cols, rows int) {
	if cols < 1 {
		cols = 1
	}
	if rows < 1 {
		rows = 1
	}
	if d.cols == cols && d.rows == rows && len(d.cells) == cols*rows {
		return
	}
	d.cols, d.rows = cols, rows
	d.cells = make([]protocol.Cell, cols*rows)
	for i := range d.cells {
		d.cells[i] = protocol.Cell{Rune: ' ', Text: " ", Width: 1}
	}
}

// ApplyFull implements Display.
func (d *WriterDisplay) ApplyFull(fr protocol.FrameFull) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ensure(fr.Cols, fr.Rows)
	n := fr.Cols * fr.Rows
	if len(fr.Cells) < n {
		n = len(fr.Cells)
	}
	copy(d.cells, fr.Cells[:n])
	return d.dumpLocked()
}

// ApplyDiff implements Display.
func (d *WriterDisplay) ApplyDiff(fr protocol.FrameDiff) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ensure(fr.Cols, fr.Rows)
	for _, ch := range fr.Cells {
		if ch.X < 0 || ch.Y < 0 || ch.X >= d.cols || ch.Y >= d.rows {
			continue
		}
		d.cells[ch.Y*d.cols+ch.X] = ch.Cell
	}
	return d.dumpLocked()
}

// ApplyCursor implements Display.
func (d *WriterDisplay) ApplyCursor(protocol.Cursor) error { return nil }

// Resize implements Display.
func (d *WriterDisplay) Resize(cols, rows int) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ensure(cols, rows)
	return nil
}

// Close implements Display.
func (d *WriterDisplay) Close() error { return nil }

// Text returns the reconstructed grid as lines, for tests.
func (d *WriterDisplay) Text() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.textLocked()
}

func (d *WriterDisplay) dumpLocked() error {
	if d.W == nil {
		return nil
	}
	_, err := io.WriteString(d.W, d.textLocked())
	return err
}

func (d *WriterDisplay) textLocked() string {
	var b strings.Builder
	for y := 0; y < d.rows; y++ {
		for x := 0; x < d.cols; x++ {
			c := d.cells[y*d.cols+x]
			if c.Width == 0 {
				continue
			}
			if c.Rune == 0 {
				b.WriteByte(' ')
				continue
			}
			b.WriteRune(c.Rune)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// DaifukuDisplay blits server frames onto a Daifuku screen opened on the
// client tty. It does not own layout.
type DaifukuDisplay struct {
	scr *daifuku.Screen
}

// NewDaifukuDisplay wraps an already-open screen.
func NewDaifukuDisplay(scr *daifuku.Screen) *DaifukuDisplay {
	return &DaifukuDisplay{scr: scr}
}

// WriteOutput implements Display.
func (d *DaifukuDisplay) WriteOutput([]byte) error { return nil }

func (d *DaifukuDisplay) blitCell(x, y int, c protocol.Cell) {
	if d.scr == nil || c.Width == 0 {
		return
	}
	r := c.Rune
	if r == 0 {
		r = ' '
	}
	d.scr.SetCell(x, y, r, render.StyleFromProto(c))
}

// ApplyFull implements Display.
func (d *DaifukuDisplay) ApplyFull(fr protocol.FrameFull) error {
	if d.scr == nil {
		return fmt.Errorf("display closed")
	}
	d.scr.Clear()
	w, h := d.scr.Size()
	cols, rows := fr.Cols, fr.Rows
	if cols > w {
		cols = w
	}
	if rows > h {
		rows = h
	}
	for y := 0; y < rows; y++ {
		for x := 0; x < cols; x++ {
			i := y*fr.Cols + x
			if i >= len(fr.Cells) {
				break
			}
			d.blitCell(x, y, fr.Cells[i])
		}
	}
	return d.scr.Flush()
}

// ApplyDiff implements Display.
func (d *DaifukuDisplay) ApplyDiff(fr protocol.FrameDiff) error {
	if d.scr == nil {
		return fmt.Errorf("display closed")
	}
	for _, ch := range fr.Cells {
		d.blitCell(ch.X, ch.Y, ch.Cell)
	}
	return d.scr.Flush()
}

// ApplyCursor implements Display.
func (d *DaifukuDisplay) ApplyCursor(cur protocol.Cursor) error {
	if d.scr == nil {
		return nil
	}
	if cur.Visible {
		d.scr.SetCursor(cur.X, cur.Y)
	} else {
		d.scr.HideCursor()
	}
	return d.scr.Flush()
}

// Resize implements Display. Daifuku applies ResizeEvent itself.
func (d *DaifukuDisplay) Resize(int, int) error { return nil }

// Close implements Display.
func (d *DaifukuDisplay) Close() error {
	if d.scr == nil {
		return nil
	}
	err := d.scr.Close()
	d.scr = nil
	return err
}
