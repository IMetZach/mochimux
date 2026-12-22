// Package status expands the status-line format string. Drawing happens in
// the compositor; this package is unit-tested without a terminal.
//
// #{time} uses local time in layout 15:04 (see config.TimeLayout).
// Unknown #{...} tokens expand to empty. A trailing "#{ " with no closing
// brace is copied literally.
package status

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/IMetZach/daifuku"

	"github.com/IMetZach/mochimux/internal/config"
)

// Window is one entry in the status-row window list.
type Window struct {
	Index  int
	Name   string
	Active bool
	Last   bool
}

// Context is the data available to format expansion.
type Context struct {
	Time                time.Time
	NotificationCount   int
	SessionName         string
	WindowIndex         int
	WindowName          string
	WindowFlags         string
	PaneID              string
	Windows             []Window
	WindowFormat        string
	WindowCurrentFormat string
	Hostname            string
}

// Expand replaces #{token} fields in format. Time is formatted with
// config.TimeLayout when ctx.Time is non-zero; a zero Time uses time.Now.
func Expand(format string, ctx Context) string {
	if format == "" {
		format = config.DefaultStatusFormat
	}
	now := ctx.Time
	if now.IsZero() {
		now = time.Now()
	}
	var b strings.Builder
	for i := 0; i < len(format); {
		if i+1 < len(format) && format[i] == '#' && format[i+1] == '{' {
			end := strings.IndexByte(format[i+2:], '}')
			if end < 0 {
				b.WriteString(format[i:])
				break
			}
			token := format[i+2 : i+2+end]
			b.WriteString(lookup(token, ctx, now))
			i += 2 + end + 1
			continue
		}
		r, n := utf8.DecodeRuneInString(format[i:])
		b.WriteRune(r)
		i += n
	}
	return b.String()
}

func lookup(token string, ctx Context, now time.Time) string {
	switch token {
	case "time":
		return now.Format(config.TimeLayout)
	case "notification_count":
		return strconv.Itoa(ctx.NotificationCount)
	case "session_name":
		return ctx.SessionName
	case "window_index":
		return strconv.Itoa(ctx.WindowIndex)
	case "window_name":
		return ctx.WindowName
	case "window_flags":
		return ctx.WindowFlags
	case "window_list":
		return ListString(ctx.Windows, ctx)
	case "pane_id":
		return ctx.PaneID
	default:
		return ""
	}
}

// Place positions text on a row of the given width. align is "left",
// "center", or "right" (the v1 default). Right alignment leaves one cell of
// padding on the right when width allows, so the last glyph sits at
// width-2; otherwise it sits at width-1. The returned slice has length
// width and is padded with spaces.
func Place(text string, width int, align string) []rune {
	if width < 1 {
		return nil
	}
	row := make([]rune, width)
	for i := range row {
		row[i] = ' '
	}
	runes := []rune(text)
	// Measure with Daifuku column widths so CJK occupies two cells.
	textW := daifuku.StringWidth(text)
	if textW > width {
		runes = clipRunes(runes, width)
		textW = daifuku.StringWidth(string(runes))
	}
	start := 0
	switch align {
	case "left":
		start = 0
	case "center":
		start = (width - textW) / 2
		if start < 0 {
			start = 0
		}
	default: // right
		pad := 0
		if width-textW >= 1 {
			pad = 1
		}
		start = width - textW - pad
		if start < 0 {
			start = 0
		}
	}
	col := start
	for _, r := range runes {
		w := daifuku.StringWidth(string(r))
		if w <= 0 {
			continue
		}
		if col+w > width {
			break
		}
		row[col] = r
		if w == 2 && col+1 < width {
			row[col+1] = 0 // continuation marker for the painter
		}
		col += w
	}
	return row
}

func clipRunes(runes []rune, width int) []rune {
	col := 0
	for i, r := range runes {
		w := daifuku.StringWidth(string(r))
		if w <= 0 {
			w = 1
		}
		if col+w > width {
			return runes[:i]
		}
		col += w
	}
	return runes
}

// LastInk is the column of the last non-space cell, or -1.
func LastInk(row []rune) int {
	for i := len(row) - 1; i >= 0; i-- {
		if row[i] != ' ' && row[i] != 0 {
			return i
		}
	}
	return -1
}

// FirstInk is the column of the first non-space cell, or -1.
func FirstInk(row []rune) int {
	for i, r := range row {
		if r != ' ' && r != 0 {
			return i
		}
	}
	return -1
}
