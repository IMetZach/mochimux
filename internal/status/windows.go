package status

import (
	"strings"

	"github.com/IMetZach/daifuku"

	"github.com/IMetZach/mochimux/internal/config"
)

// Cell is one status-row column after composing the format string and the
// window list. Rune 0 is a wide-glyph continuation. Active marks the
// current window so the painter can highlight it. Session and Notify mark
// the left session ID and the far-right notification cluster.
type Cell struct {
	Rune    rune
	Active  bool
	Session bool
	Notify  bool
}

// ComposeOpts describes one status row.
type ComposeOpts struct {
	Width         int
	Text          string
	Align         string
	LeftInset     int
	Windows       []Window
	ShowWindows   bool
	WindowFormat  string
	CurrentFormat string
	Context       Context
}

// Flags returns tmux-style window flags: * for the current window, - for
// the last window.
func Flags(w Window) string {
	switch {
	case w.Active:
		return "*"
	case w.Last:
		return "-"
	default:
		return ""
	}
}

// FormatWindow expands the inactive or current window format for w.
func FormatWindow(w Window, ctx Context, format, currentFormat string) string {
	if format == "" {
		format = config.DefaultStatusWindowFormat
	}
	if currentFormat == "" {
		currentFormat = config.DefaultStatusWindowCurrentFormat
	}
	use := format
	if w.Active {
		use = currentFormat
	}
	entry := ctx
	entry.WindowIndex = w.Index
	entry.WindowName = w.Name
	entry.WindowFlags = Flags(w)
	entry.Windows = nil
	return Expand(use, entry)
}

// ListString joins every window with a single space, without truncation.
func ListString(windows []Window, ctx Context) string {
	if len(windows) == 0 {
		return ""
	}
	parts := make([]string, 0, len(windows))
	for _, w := range windows {
		parts = append(parts, FormatWindow(w, ctx, ctx.WindowFormat, ctx.WindowCurrentFormat))
	}
	return strings.Join(parts, " ")
}

// Compose paints the right-aligned (or otherwise aligned) status text and,
// when enabled, a tmux-style window list into the remaining cells. LeftInset
// reserves the notification region. The returned slice has length Width.
func Compose(opts ComposeOpts) []Cell {
	width := opts.Width
	if width < 1 {
		return nil
	}
	placed := Place(opts.Text, width, opts.Align)
	row := make([]Cell, width)
	for i, r := range placed {
		row[i] = Cell{Rune: r}
	}
	if !opts.ShowWindows || len(opts.Windows) == 0 {
		return row
	}
	start, end := freeSpan(placed, opts.LeftInset, width)
	if end-start < 1 {
		return row
	}
	list := layoutWindows(opts.Windows, end-start, opts.Context, opts.WindowFormat, opts.CurrentFormat)
	col := start
	for _, c := range list {
		if col >= end {
			break
		}
		if c.Rune == 0 {
			row[col] = c
			col++
			continue
		}
		w := daifuku.StringWidth(string(c.Rune))
		if w < 1 {
			w = 1
		}
		if col+w > end {
			break
		}
		row[col] = c
		if w == 2 && col+1 < end {
			row[col+1] = Cell{Rune: 0, Active: c.Active}
		}
		col += w
	}
	return row
}

func freeSpan(row []rune, leftInset, width int) (int, int) {
	if leftInset < 0 {
		leftInset = 0
	}
	if leftInset > width {
		leftInset = width
	}
	bestStart, bestEnd := leftInset, leftInset
	run := -1
	flush := func(end int) {
		if run < 0 {
			return
		}
		if end-run > bestEnd-bestStart {
			bestStart, bestEnd = run, end
		}
		run = -1
	}
	for x := leftInset; x < width; x++ {
		if row[x] == ' ' {
			if run < 0 {
				run = x
			}
			continue
		}
		flush(x)
	}
	flush(width)
	if bestStart > leftInset && bestStart > 0 && row[bestStart-1] != ' ' && row[bestStart-1] != 0 {
		bestStart++
	}
	if bestEnd < width && bestEnd > 0 && row[bestEnd] != ' ' {
		bestEnd--
	}
	if bestEnd < bestStart {
		return bestStart, bestStart
	}
	return bestStart, bestEnd
}

type laidWindow struct {
	text   string
	active bool
}

func layoutWindows(windows []Window, width int, ctx Context, format, currentFormat string) []Cell {
	if width < 1 || len(windows) == 0 {
		return nil
	}
	entries := make([]laidWindow, len(windows))
	active := 0
	for i, w := range windows {
		entries[i] = laidWindow{
			text:   FormatWindow(w, ctx, format, currentFormat),
			active: w.Active,
		}
		if w.Active {
			active = i
		}
	}
	if entriesWidth(entries) <= width {
		return paintEntries(entries, width, false, false)
	}

	left, right := active, active
	markerCost := func(l, r int) int {
		n := 0
		if l > 0 {
			n += 2 // "< "
		}
		if r < len(entries)-1 {
			n += 2 // " >"
		}
		return n
	}
	for {
		grew := false
		if left > 0 {
			next := entriesWidth(entries[left-1:right+1]) + markerCost(left-1, right)
			if next <= width {
				left--
				grew = true
				continue
			}
		}
		if right < len(entries)-1 {
			next := entriesWidth(entries[left:right+2]) + markerCost(left, right+1)
			if next <= width {
				right++
				grew = true
			}
		}
		if !grew {
			break
		}
	}

	markLeft := left > 0
	markRight := right < len(entries)-1
	shown := entries[left : right+1]
	need := entriesWidth(shown) + markerCost(left, right)
	if need > width {
		// Active window alone does not fit: clip it and drop markers if needed.
		clipped := clipRunes([]rune(entries[active].text), width)
		return paintEntries([]laidWindow{{text: string(clipped), active: entries[active].active}}, width, false, false)
	}
	return paintEntries(shown, width, markLeft, markRight)
}

func entriesWidth(entries []laidWindow) int {
	w := 0
	for i, e := range entries {
		if i > 0 {
			w++
		}
		w += daifuku.StringWidth(e.text)
	}
	return w
}

func paintEntries(entries []laidWindow, width int, markLeft, markRight bool) []Cell {
	row := make([]Cell, 0, width)
	if markLeft {
		row = append(row, Cell{Rune: '<'})
	}
	for i, e := range entries {
		if i > 0 || markLeft {
			if len(row) > 0 {
				row = append(row, Cell{Rune: ' '})
			}
		}
		for _, r := range e.text {
			w := daifuku.StringWidth(string(r))
			if w <= 0 {
				continue
			}
			row = append(row, Cell{Rune: r, Active: e.active})
			if w == 2 {
				row = append(row, Cell{Rune: 0, Active: e.active})
			}
		}
	}
	if markRight {
		if len(row) > 0 {
			row = append(row, Cell{Rune: ' '})
		}
		row = append(row, Cell{Rune: '>'})
	}
	if len(row) > width {
		row = row[:width]
		if width > 0 && row[width-1].Rune == 0 {
			row[width-1] = Cell{Rune: ' '}
		}
	}
	return row
}
