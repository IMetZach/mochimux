package status

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/IMetZach/daifuku"
	"github.com/IMetZach/daifuku/ui"

	"github.com/IMetZach/mochimux/internal/config"
)

// BarOpts describes the full-width themed status bar.
type BarOpts struct {
	Width             int
	SessionID         string
	Copy              bool
	Windows           []Window
	ShowWindows       bool
	WindowFormat      string
	CurrentFormat     string
	Context           Context
	Time              time.Time
	Hostname          string
	NotifyText        string
	NotifyWidth       int
	NotificationCount int
	Theme             string
}

// BarLayout is the truncated ui.Bar content for one terminal width.
// Left is the session ID, Items are the window list, and Right is the
// status section (date, time, hostname, notifications).
type BarLayout struct {
	Left   string
	Items  []ui.BarItem
	Active int
	Right  string
}

// Hostname returns the local host name, or "localhost" when it is empty.
func Hostname() string {
	h, err := os.Hostname()
	if err != nil {
		return "localhost"
	}
	h = strings.TrimSpace(h)
	if h == "" {
		return "localhost"
	}
	return h
}

// LayoutBar fits session ID, window items, and the right-hand status
// section into Width. Narrow terminals keep the active window visible
// and drop or clip status pieces before they collide. A long hostname
// is clipped into leftover space so it does not hide the window list.
func LayoutBar(opts BarOpts) BarLayout {
	width := opts.Width
	if width < 1 {
		return BarLayout{}
	}

	now := opts.Time
	if now.IsZero() {
		now = opts.Context.Time
	}
	if now.IsZero() {
		now = time.Now()
	}
	host := opts.Hostname
	if host == "" {
		host = opts.Context.Hostname
	}
	if host == "" {
		host = Hostname()
	}
	count := opts.NotificationCount
	if count == 0 {
		count = opts.Context.NotificationCount
	}

	left := strings.TrimSpace(opts.SessionID)
	if left == "" {
		left = opts.Context.SessionName
	}
	if opts.Copy {
		if left != "" {
			left += " copy"
		} else {
			left = "copy"
		}
	}
	left = clipToWidth(left, width)

	notify := opts.NotifyText
	if opts.NotifyWidth > 0 && daifuku.StringWidth(notify) > opts.NotifyWidth {
		notify = clipToWidth(notify, opts.NotifyWidth)
	}

	leftW := segmentWidth(left, width)
	remain := width - leftW
	if remain < 0 {
		remain = 0
	}
	rightBudget := remain
	if opts.ShowWindows && len(opts.Windows) > 0 {
		keep := windowReserveWidth(opts, remain, now, notify, count)
		if keep > 0 && remain-keep >= 1 {
			rightBudget = remain - keep
		}
	}
	right := fitStatus(now, host, notify, "["+strconv.Itoa(count)+"]", rightBudget)
	rightW := daifuku.StringWidth(right)
	if leftW+rightW > width {
		remainRight := width - leftW
		if remainRight < 0 {
			remainRight = 0
		}
		right = clipToWidth(right, remainRight)
		rightW = daifuku.StringWidth(right)
	}

	out := BarLayout{Left: left, Right: right}
	if !opts.ShowWindows || len(opts.Windows) == 0 {
		return out
	}

	itemBudget := width - leftW
	if rightW > 0 {
		itemBudget -= rightW
	}
	if itemBudget < 1 {
		return out
	}
	items, active := layoutWindowItems(opts.Windows, itemBudget, opts.Context, opts.WindowFormat, opts.CurrentFormat)
	out.Items = items
	out.Active = active
	return out
}

// DrawBar paints layout onto plane with Daifuku's ui.Bar. ActiveSt uses
// the theme accent so the current window is highlighted. The bar is
// draw-only: callers must not Offer keys unless prefix or mouse mode
// has given the bar focus. Mouse stays opt-in via WithMouse.
func DrawBar(plane *daifuku.Plane, layout BarLayout, pal Palette) error {
	if plane == nil {
		return ui.ErrNilPlane
	}
	bar, err := ui.NewBar(plane, ui.BarOptions{
		Left:     layout.Left,
		Items:    layout.Items,
		Active:   layout.Active,
		Right:    layout.Right,
		Style:    pal.BarStyle(),
		ActiveSt: pal.ActiveStyle(),
		Disabled: pal.BarStyle(),
	})
	if err != nil {
		return err
	}
	bar.Draw()
	return nil
}

// ComposeBar paints the unified bar into a cell row. Letterbox uses this
// path because Daifuku allows a single Screen per process and the
// compositor already owns that screen. The cells match ui.Bar placement:
// left session, padded window items, right status section.
func ComposeBar(opts BarOpts) []Cell {
	width := opts.Width
	if width < 1 {
		return nil
	}
	layout := LayoutBar(opts)
	row := make([]Cell, width)
	for i := range row {
		row[i] = Cell{Rune: ' '}
	}
	x := 0
	if layout.Left != "" {
		x = writeCells(row, 0, clipToWidth(layout.Left, width), func(c Cell) Cell {
			c.Session = true
			return c
		})
		if x < width {
			x++
		}
	}
	for i, it := range layout.Items {
		label := " " + it.Label + " "
		mark := func(c Cell) Cell {
			if i == layout.Active && !it.Disabled {
				c.Active = true
			}
			return c
		}
		if x >= width {
			break
		}
		x = writeCells(row, x, clipToWidth(label, width-x), mark)
		if x < width {
			row[x] = Cell{Rune: ' '}
			x++
		}
	}
	if layout.Right != "" {
		right := clipToWidth(layout.Right, width)
		rw := daifuku.StringWidth(right)
		rx := width - rw
		if rx < 0 {
			rx = 0
		}
		writeCells(row, rx, right, nil)
	}
	return row
}

func segmentWidth(s string, width int) int {
	if s == "" {
		return 0
	}
	w := daifuku.StringWidth(clipToWidth(s, width))
	if w < width {
		w++
	}
	return w
}

func clipToWidth(s string, width int) string {
	if width < 1 {
		return ""
	}
	return string(clipRunes([]rune(s), width))
}

func fitStatus(now time.Time, host, notify, countText string, budget int) string {
	if budget < 1 {
		return ""
	}
	date := now.Format(config.DateLayout)
	clock := now.Format(config.TimeLayout)
	notifyPart := ""
	if notify != "" {
		notifyPart = " " + notify
	}
	countPart := " " + countText

	join := func(parts ...string) string {
		var b strings.Builder
		for _, p := range parts {
			if p == "" {
				continue
			}
			if b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(p)
		}
		return b.String() + notifyPart + countPart
	}

	full := join(date, clock, host)
	if daifuku.StringWidth(full) <= budget {
		return full
	}
	// Clip a long hostname before dropping it, so a GitHub runner name
	// still appears on an 80-column bar.
	if host != "" {
		base := join(date, clock)
		used := daifuku.StringWidth(base)
		room := budget - used
		if used > 0 {
			room--
		}
		if room > 0 {
			clipped := clipToWidth(host, room)
			if clipped != "" {
				withHost := join(date, clock, clipped)
				if daifuku.StringWidth(withHost) <= budget {
					return withHost
				}
			}
		}
	}
	for _, right := range []string{
		join(date, clock),
		join(clock),
		strings.TrimSpace(notify + countPart),
		countText,
	} {
		if daifuku.StringWidth(right) <= budget {
			return right
		}
	}
	return clipToWidth(countText, budget)
}

func layoutWindowItems(windows []Window, width int, ctx Context, format, currentFormat string) ([]ui.BarItem, int) {
	if width < 1 || len(windows) == 0 {
		return nil, 0
	}
	labels := make([]string, len(windows))
	activeWin := 0
	for i, w := range windows {
		labels[i] = FormatWindow(w, ctx, format, currentFormat)
		if w.Active {
			activeWin = i
		}
	}
	if itemsWidth(labels, false, false) <= width {
		return itemsFromLabels(labels, -1, -1), activeWin
	}

	left, right := activeWin, activeWin
	for {
		grew := false
		if left > 0 && itemsWidth(labels[left-1:right+1], true, right < len(labels)-1) <= width {
			left--
			grew = true
			continue
		}
		if right < len(labels)-1 && itemsWidth(labels[left:right+2], left > 0, true) <= width {
			right++
			grew = true
		}
		if !grew {
			break
		}
	}

	markLeft := left > 0
	markRight := right < len(labels)-1
	shown := labels[left : right+1]
	if itemsWidth(shown, markLeft, markRight) > width {
		clipped := clipToWidth(labels[activeWin], max(1, width-3))
		return []ui.BarItem{{Label: clipped}}, 0
	}
	items := itemsFromLabels(shown, markerIndex(markLeft), markerIndex(markRight))
	active := activeWin - left
	if markLeft {
		active++
	}
	return items, active
}

func markerIndex(on bool) int {
	if on {
		return 1
	}
	return -1
}

func itemsFromLabels(labels []string, leftMark, rightMark int) []ui.BarItem {
	items := make([]ui.BarItem, 0, len(labels)+2)
	if leftMark > 0 {
		items = append(items, ui.BarItem{Label: "<", Disabled: true})
	}
	for _, label := range labels {
		items = append(items, ui.BarItem{Label: label})
	}
	if rightMark > 0 {
		items = append(items, ui.BarItem{Label: ">", Disabled: true})
	}
	return items
}

// windowReserveWidth is the space kept for the window list before the
// status section is fitted. A long hostname is clipped into whatever
// remains, so extra windows stay visible on an 80-column bar.
func windowReserveWidth(opts BarOpts, remain int, now time.Time, notify string, count int) int {
	active := activeItemWidth(opts.Windows, opts.Context, opts.WindowFormat, opts.CurrentFormat)
	full := fullWindowListWidth(opts.Windows, opts.Context, opts.WindowFormat, opts.CurrentFormat)
	minStatus := daifuku.StringWidth(fitStatus(now, "", notify, "["+strconv.Itoa(count)+"]", remain))
	keep := active
	if full > 0 && full <= remain && (minStatus < 1 || full+minStatus <= remain) {
		keep = full
	}
	if keep > remain {
		keep = remain
	}
	return keep
}

func fullWindowListWidth(windows []Window, ctx Context, format, currentFormat string) int {
	if len(windows) == 0 {
		return 0
	}
	labels := make([]string, len(windows))
	for i, w := range windows {
		labels[i] = FormatWindow(w, ctx, format, currentFormat)
	}
	return itemsWidth(labels, false, false)
}

func activeItemWidth(windows []Window, ctx Context, format, currentFormat string) int {
	label := ""
	for _, w := range windows {
		if w.Active {
			label = FormatWindow(w, ctx, format, currentFormat)
			break
		}
	}
	if label == "" && len(windows) > 0 {
		label = FormatWindow(windows[0], ctx, format, currentFormat)
	}
	if label == "" {
		return 0
	}
	// ui.Bar draws " "+label+" " plus a trailing gap.
	return daifuku.StringWidth(" "+label+" ") + 1
}

func itemsWidth(labels []string, markLeft, markRight bool) int {
	n := 0
	add := func(label string) {
		if n > 0 {
			// gap already counted after the previous item
		}
		n += daifuku.StringWidth(" "+label+" ") + 1
	}
	if markLeft {
		add("<")
	}
	for _, label := range labels {
		add(label)
	}
	if markRight {
		add(">")
	}
	return n
}

func writeCells(row []Cell, start int, text string, mark func(Cell) Cell) int {
	col := start
	for _, r := range text {
		w := daifuku.StringWidth(string(r))
		if w <= 0 {
			continue
		}
		if col < 0 {
			col += w
			continue
		}
		if col+w > len(row) {
			return col
		}
		cell := Cell{Rune: r}
		if mark != nil {
			cell = mark(cell)
		}
		row[col] = cell
		if w == 2 && col+1 < len(row) {
			cont := Cell{Rune: 0}
			if mark != nil {
				cont = mark(cont)
			}
			row[col+1] = cont
		}
		col += w
	}
	return col
}
