package status

import (
	"strings"

	"github.com/IMetZach/daifuku"

	"github.com/IMetZach/mochimux/internal/config"
	"github.com/IMetZach/mochimux/internal/layout"
)

const (
	sidebarPad     = 1
	sidebarDivider = 1
)

// WindowsOnStatus reports whether the window list shares the status bar.
func WindowsOnStatus(statusPosition, windowsPosition string) bool {
	if windowsPosition == "" {
		windowsPosition = statusPosition
	}
	return windowsPosition == statusPosition
}

// ShowWindowChrome reports whether a separate window list should be drawn.
func ShowWindowChrome(show bool, statusFormat string) bool {
	return show && !containsWindowListToken(statusFormat)
}

func containsWindowListToken(format string) bool {
	return strings.Contains(format, "#{window_list}")
}

// LongestWindowWidth is the display width of the longest formatted entry.
func LongestWindowWidth(windows []Window, ctx Context, format, currentFormat string) int {
	longest := 0
	for _, w := range windows {
		n := daifuku.StringWidth(FormatWindow(w, ctx, format, currentFormat))
		if n > longest {
			longest = n
		}
	}
	return longest
}

// SidebarWidth is the shrink-to-fit left/right list width, including
// padding and a divider, capped by maxWidth and clamped on a narrow
// terminal so at least one pane column remains.
func SidebarWidth(windows []Window, ctx Context, format, currentFormat string, maxWidth, cols int) int {
	if maxWidth < 1 {
		maxWidth = config.DefaultStatusWindowsMaxWidth
	}
	longest := LongestWindowWidth(windows, ctx, format, currentFormat)
	if longest < 1 {
		longest = 1
	}
	want := longest + 2*sidebarPad + sidebarDivider
	if want < 1+2*sidebarPad+sidebarDivider {
		want = 1 + 2*sidebarPad + sidebarDivider
	}
	if want > maxWidth {
		want = maxWidth
	}
	if cols < 1 {
		cols = 1
	}
	remain := cols - layout.MinSize
	if remain < 1 {
		remain = cols - 1
	}
	if remain < 1 {
		return 0
	}
	if want > remain {
		want = remain
	}
	if want < 1 {
		return 0
	}
	return want
}

// ComposeWindowBar paints a full-width Tokyo Night window-list row.
func ComposeWindowBar(width int, windows []Window, ctx Context, format, currentFormat string) []Cell {
	if width < 1 {
		return nil
	}
	row := make([]Cell, width)
	for i := range row {
		row[i] = Cell{Rune: ' '}
	}
	if len(windows) == 0 {
		return row
	}
	start := 0
	if width > 2 {
		start = 1
	}
	list := layoutWindows(windows, width-start, ctx, format, currentFormat)
	col := start
	for _, c := range list {
		if col >= width {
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
		if col+w > width {
			break
		}
		row[col] = c
		if w == 2 && col+1 < width {
			row[col+1] = Cell{Rune: 0, Active: c.Active}
		}
		col += w
	}
	return row
}

// Sidebar is a painted left/right window list. Divider is the pane-facing
// column. Cells has length Width*Height.
type Sidebar struct {
	Width, Height int
	Divider       int
	Cells         []Cell
}

// At returns the sidebar cell at x, y.
func (s Sidebar) At(x, y int) Cell {
	if x < 0 || y < 0 || x >= s.Width || y >= s.Height {
		return Cell{Rune: ' '}
	}
	return s.Cells[y*s.Width+x]
}

// SidebarOpts describes one left or right window list.
type SidebarOpts struct {
	Width         int
	Height        int
	Side          string
	Windows       []Window
	WindowFormat  string
	CurrentFormat string
	Context       Context
}

// ComposeSidebar paints one window per row, keeps the active window
// visible when the list must scroll, and draws a divider against the panes.
func ComposeSidebar(opts SidebarOpts) Sidebar {
	width, height := opts.Width, opts.Height
	if width < 1 || height < 1 {
		return Sidebar{}
	}
	out := Sidebar{Width: width, Height: height, Cells: make([]Cell, width*height)}
	for i := range out.Cells {
		out.Cells[i] = Cell{Rune: ' '}
	}
	divider := width - 1
	textStart := sidebarPad
	if opts.Side == "right" {
		divider = 0
		textStart = sidebarDivider + sidebarPad
	}
	if divider < 0 {
		divider = 0
	}
	if divider >= width {
		divider = width - 1
	}
	out.Divider = divider
	inner := width - sidebarDivider - 2*sidebarPad
	if inner < 1 {
		inner = width - sidebarDivider
		if inner < 1 {
			inner = 1
		}
		textStart = 0
		if opts.Side == "right" && width > 1 {
			textStart = 1
		}
	}
	if textStart < 0 {
		textStart = 0
	}

	active := 0
	for i, w := range opts.Windows {
		if w.Active {
			active = i
			break
		}
	}
	start, end := sidebarWindow(len(opts.Windows), height, active)
	for y := 0; y < height; y++ {
		idx := start + y
		if idx >= end || idx >= len(opts.Windows) {
			break
		}
		w := opts.Windows[idx]
		text := FormatWindow(w, opts.Context, opts.WindowFormat, opts.CurrentFormat)
		text = clipToWidth(text, inner)
		col := textStart
		for _, r := range text {
			rw := daifuku.StringWidth(string(r))
			if rw <= 0 {
				continue
			}
			if col+rw > width || col == divider {
				break
			}
			out.Cells[y*width+col] = Cell{Rune: r, Active: w.Active}
			if rw == 2 && col+1 < width && col+1 != divider {
				out.Cells[y*width+col+1] = Cell{Rune: 0, Active: w.Active}
			}
			col += rw
		}
		if w.Active {
			for x := 0; x < width; x++ {
				if x == divider {
					continue
				}
				out.Cells[y*width+x].Active = true
			}
		}
	}
	if width >= 1 {
		for y := 0; y < height; y++ {
			out.Cells[y*width+divider] = Cell{Rune: '│'}
		}
	}
	return out
}

func sidebarWindow(n, height, active int) (int, int) {
	if n <= 0 || height <= 0 {
		return 0, 0
	}
	if n <= height {
		return 0, n
	}
	if active < 0 {
		active = 0
	}
	if active >= n {
		active = n - 1
	}
	start := active - height/2
	if start < 0 {
		start = 0
	}
	if start+height > n {
		start = n - height
	}
	return start, start + height
}
