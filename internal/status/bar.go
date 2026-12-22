package status

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/IMetZach/daifuku"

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
	NotificationCount int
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

// ComposeBar paints session ID, optional window list, date, time, hostname,
// and notifications across a full-width row. The returned slice has length
// Width. Every cell is occupied so the painter can color the whole row.
func ComposeBar(opts BarOpts) []Cell {
	width := opts.Width
	if width < 1 {
		return nil
	}
	row := make([]Cell, width)
	for i := range row {
		row[i] = Cell{Rune: ' '}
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

	countText := "[" + strconv.Itoa(count) + "]"
	right := fitRight(now, host, opts.NotifyText, countText, width, daifuku.StringWidth(left))

	leftW := daifuku.StringWidth(left)
	rightW := daifuku.StringWidth(right)
	if leftW+rightW > width {
		remain := width - rightW
		if remain < 0 {
			remain = 0
		}
		if leftW > remain {
			left = clipToWidth(left, remain)
			leftW = daifuku.StringWidth(left)
		}
	}

	writeCells(row, 0, left, func(c Cell) Cell {
		c.Session = true
		return c
	})
	rightStart := width - rightW
	if rightStart < leftW {
		rightStart = leftW
	}
	writeCells(row, rightStart, right, nil)
	notifyTail := " " + countText
	if opts.NotifyText != "" {
		notifyTail = " " + opts.NotifyText + notifyTail
	}
	notifyW := daifuku.StringWidth(notifyTail)
	if notifyW > 0 && notifyW <= width {
		markStart := width - notifyW
		if markStart < 0 {
			markStart = 0
		}
		for x := markStart; x < width; x++ {
			row[x].Notify = true
		}
	}

	if !opts.ShowWindows || len(opts.Windows) == 0 {
		return row
	}
	gap := 1
	start := leftW
	if start > 0 {
		start += gap
	}
	end := rightStart
	if end < width {
		end -= gap
	}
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

func clipToWidth(s string, width int) string {
	if width < 1 {
		return ""
	}
	return string(clipRunes([]rune(s), width))
}

func fitRight(now time.Time, host, notify, countText string, width, leftW int) string {
	budget := width
	if leftW > 0 && leftW < width {
		budget = width - leftW - 1
	}
	if budget < 1 {
		budget = width
	}
	candidates := []string{
		now.Format(config.DateLayout) + " " + now.Format(config.TimeLayout) + " " + host,
		now.Format(config.DateLayout) + " " + now.Format(config.TimeLayout),
		now.Format(config.TimeLayout),
	}
	for _, base := range candidates {
		right := base
		if notify != "" {
			right += " " + notify
		}
		right += " " + countText
		if daifuku.StringWidth(right) <= budget {
			return right
		}
	}
	right := countText
	if notify != "" {
		right = notify + " " + countText
	}
	if daifuku.StringWidth(right) <= budget {
		return right
	}
	if daifuku.StringWidth(countText) <= budget {
		return countText
	}
	return clipToWidth(countText, budget)
}

func writeCells(row []Cell, start int, text string, mark func(Cell) Cell) {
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
			return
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
}
