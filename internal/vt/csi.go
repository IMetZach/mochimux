package vt

import (
	"strconv"
	"strings"

	"github.com/IMetZach/daifuku"

	"github.com/IMetZach/mochimux/internal/osc52"
)

func (t *Term) dispatchCSI(body []byte, final byte) {
	priv := byte(0)
	if len(body) > 0 && (body[0] == '?' || body[0] == '>' || body[0] == '!') {
		priv = body[0]
		body = body[1:]
	}
	params := parseParams(body)
	b := t.buf()

	if priv == '?' {
		t.dispatchPrivate(params, final)
		return
	}

	switch final {
	case 'A':
		n := param(params, 0, 1)
		b.cy -= n
		t.clampCursor()
	case 'B':
		n := param(params, 0, 1)
		b.cy += n
		t.clampCursor()
	case 'C':
		n := param(params, 0, 1)
		if b.cx >= b.cols {
			b.cx = b.cols - 1
		}
		b.cx += n
		t.clampCursor()
	case 'D':
		n := param(params, 0, 1)
		b.cx -= n
		t.clampCursor()
	case 'E':
		n := param(params, 0, 1)
		b.cy += n
		b.cx = 0
		t.clampCursor()
	case 'F':
		n := param(params, 0, 1)
		b.cy -= n
		b.cx = 0
		t.clampCursor()
	case 'G', '`':
		b.cx = param(params, 0, 1) - 1
		t.clampCursor()
	case 'd':
		b.cy = param(params, 0, 1) - 1
		t.clampCursor()
	case 'H', 'f':
		row := param(params, 0, 1) - 1
		col := param(params, 1, 1) - 1
		if t.origin {
			row += t.scrollTop
		}
		b.cy, b.cx = row, col
		t.clampCursor()
	case 'J':
		t.eraseDisplay(param(params, 0, 0))
	case 'K':
		t.eraseLine(param(params, 0, 0))
	case 'm':
		t.applySGR(params)
	case 'r':
		top := param(params, 0, 1) - 1
		bot := param(params, 1, b.rows) - 1
		if top < 0 {
			top = 0
		}
		if bot >= b.rows {
			bot = b.rows - 1
		}
		if top < bot {
			t.scrollTop, t.scrollBot = top, bot
			b.cx, b.cy = 0, 0
			if t.origin {
				b.cy = t.scrollTop
			}
		}
	case 's':
		t.saveCursor()
	case 'u':
		t.restoreCursor()
	case 'S':
		t.scrollUp(param(params, 0, 1))
	case 'T':
		t.scrollDown(param(params, 0, 1))
	case 'L':
		t.insertLines(param(params, 0, 1))
	case 'M':
		t.deleteLines(param(params, 0, 1))
	case 'P':
		t.deleteChars(param(params, 0, 1))
	case '@':
		t.insertChars(param(params, 0, 1))
	case 'X':
		t.eraseChars(param(params, 0, 1))
	case 'h':
		// ANSI modes ignored
	case 'l':
	case 'n', 'c':
		// device status / attributes: no reply path in this emulator
	}
}

func (t *Term) dispatchPrivate(params []int, final byte) {
	set := final == 'h'
	if final != 'h' && final != 'l' {
		return
	}
	for _, p := range params {
		switch p {
		case 25:
			t.cursorOn = set
		case 7:
			t.wrap = set
		case 6:
			t.origin = set
		case 47, 1047, 1049:
			t.setAlt(set)
		case 2004:
			t.bracketed = set
		}
	}
}

func (t *Term) setAlt(on bool) {
	if on == t.useAlt {
		return
	}
	if on {
		t.saveCursor()
		t.useAlt = true
		t.alt.clear(daifuku.Style{})
		t.alt.cx, t.alt.cy = 0, 0
		t.scrollTop = 0
		t.scrollBot = t.alt.rows - 1
		return
	}
	t.useAlt = false
	t.restoreCursor()
	t.scrollTop = 0
	t.scrollBot = t.primary.rows - 1
}

func (t *Term) dispatchOSC(body []byte) {
	s := string(body)
	// iTerm2 images: OSC 1337 ; ...
	if strings.HasPrefix(s, "1337;") {
		return
	}
	num, rest, ok := strings.Cut(s, ";")
	if !ok {
		return
	}
	switch num {
	case "0", "2":
		t.title = strings.TrimSpace(rest)
		t.titleDirty = true
	case "52":
		// Honor pane OSC 52 with the same cap used for yanks. The text is
		// queued for the server to forward; it is not stored in the paste buffer.
		if text, ok := osc52.DecodeParams(rest); ok {
			t.pendingClip = append(t.pendingClip, text)
		}
	}
}

func (t *Term) eraseDisplay(mode int) {
	b := t.buf()
	switch mode {
	case 0:
		t.eraseLine(0)
		for y := b.cy + 1; y < b.rows; y++ {
			t.eraseRow(y, 0, b.cols)
		}
	case 1:
		for y := 0; y < b.cy; y++ {
			t.eraseRow(y, 0, b.cols)
		}
		t.eraseLine(1)
	default:
		b.clear(t.style)
		for y := range b.wrapped {
			b.wrapped[y] = false
		}
	}
}

func (t *Term) eraseLine(mode int) {
	b := t.buf()
	x := b.cx
	if x >= b.cols {
		x = b.cols - 1
	}
	switch mode {
	case 0:
		t.eraseRow(b.cy, x, b.cols)
	case 1:
		t.eraseRow(b.cy, 0, x+1)
	default:
		t.eraseRow(b.cy, 0, b.cols)
	}
}

func (t *Term) eraseRow(y, x0, x1 int) {
	b := t.buf()
	blank := blankCell(t.style)
	if x0 < 0 {
		x0 = 0
	}
	if x1 > b.cols {
		x1 = b.cols
	}
	for x := x0; x < x1; x++ {
		t.clearWideAt(x, y)
		b.set(x, y, blank)
	}
}

func (t *Term) insertLines(n int) {
	b := t.buf()
	if b.cy < t.scrollTop || b.cy > t.scrollBot {
		return
	}
	if n < 1 {
		n = 1
	}
	blank := blankCell(t.style)
	for y := t.scrollBot; y >= b.cy; y-- {
		src := y - n
		for x := 0; x < b.cols; x++ {
			if src >= b.cy {
				b.set(x, y, b.at(x, src))
			} else {
				b.set(x, y, blank)
			}
		}
		if y >= 0 && y < len(b.wrapped) {
			if src >= b.cy && src < len(b.wrapped) {
				b.wrapped[y] = b.wrapped[src]
			} else {
				b.wrapped[y] = false
			}
		}
	}
}

func (t *Term) deleteLines(n int) {
	b := t.buf()
	if b.cy < t.scrollTop || b.cy > t.scrollBot {
		return
	}
	if n < 1 {
		n = 1
	}
	blank := blankCell(t.style)
	for y := b.cy; y <= t.scrollBot; y++ {
		src := y + n
		for x := 0; x < b.cols; x++ {
			if src <= t.scrollBot {
				b.set(x, y, b.at(x, src))
			} else {
				b.set(x, y, blank)
			}
		}
		if y >= 0 && y < len(b.wrapped) {
			if src <= t.scrollBot && src < len(b.wrapped) {
				b.wrapped[y] = b.wrapped[src]
			} else {
				b.wrapped[y] = false
			}
		}
	}
}

func (t *Term) deleteChars(n int) {
	b := t.buf()
	if n < 1 {
		n = 1
	}
	y := b.cy
	x0 := b.cx
	if x0 >= b.cols {
		x0 = b.cols - 1
	}
	for x := x0; x < b.cols; x++ {
		src := x + n
		if src < b.cols {
			b.set(x, y, b.at(src, y))
		} else {
			b.set(x, y, blankCell(t.style))
		}
	}
}

func (t *Term) insertChars(n int) {
	b := t.buf()
	if n < 1 {
		n = 1
	}
	y := b.cy
	x0 := b.cx
	if x0 >= b.cols {
		x0 = b.cols - 1
	}
	for x := b.cols - 1; x >= x0; x-- {
		src := x - n
		if src >= x0 {
			b.set(x, y, b.at(src, y))
		} else {
			b.set(x, y, blankCell(t.style))
		}
	}
}

func (t *Term) eraseChars(n int) {
	b := t.buf()
	if n < 1 {
		n = 1
	}
	x0 := b.cx
	if x0 >= b.cols {
		x0 = b.cols - 1
	}
	t.eraseRow(b.cy, x0, x0+n)
}

func (t *Term) applySGR(params []int) {
	if len(params) == 0 {
		params = []int{0}
	}
	for i := 0; i < len(params); i++ {
		p := params[i]
		switch {
		case p == 0:
			t.style = daifuku.Style{}
		case p == 1:
			t.style = t.style.WithAttr(daifuku.Bold)
		case p == 2:
			t.style = t.style.WithAttr(daifuku.Dim)
		case p == 3:
			t.style = t.style.WithAttr(daifuku.Italic)
		case p == 4:
			t.style = t.style.WithUnderline(daifuku.UnderlineSingle)
		case p == 7:
			t.style = t.style.WithAttr(daifuku.Reverse)
		case p == 22:
			t.style.Attr &^= daifuku.Bold | daifuku.Dim
		case p == 23:
			t.style.Attr &^= daifuku.Italic
		case p == 24:
			t.style.Attr &^= daifuku.Underline
		case p == 27:
			t.style.Attr &^= daifuku.Reverse
		case p == 39:
			t.style = t.style.WithFG(daifuku.Color{})
		case p == 49:
			t.style = t.style.WithBG(daifuku.Color{})
		case p >= 30 && p <= 37:
			t.style = t.style.WithFG(daifuku.Indexed(uint8(p - 30)))
		case p >= 90 && p <= 97:
			t.style = t.style.WithFG(daifuku.Indexed(uint8(p - 90 + 8)))
		case p >= 40 && p <= 47:
			t.style = t.style.WithBG(daifuku.Indexed(uint8(p - 40)))
		case p >= 100 && p <= 107:
			t.style = t.style.WithBG(daifuku.Indexed(uint8(p - 100 + 8)))
		case p == 38 || p == 48:
			col, n := parseExtColor(params[i+1:])
			if n > 0 {
				if p == 38 {
					t.style = t.style.WithFG(col)
				} else {
					t.style = t.style.WithBG(col)
				}
				i += n
			}
		}
	}
}

func parseExtColor(rest []int) (daifuku.Color, int) {
	if len(rest) == 0 {
		return daifuku.Color{}, 0
	}
	switch rest[0] {
	case 5:
		if len(rest) < 2 {
			return daifuku.Color{}, 0
		}
		n := rest[1]
		if n < 0 {
			n = 0
		}
		if n > 255 {
			n = 255
		}
		return daifuku.Indexed(uint8(n)), 2
	case 2:
		if len(rest) < 4 {
			return daifuku.Color{}, 0
		}
		return daifuku.RGB(clamp8(rest[1]), clamp8(rest[2]), clamp8(rest[3])), 4
	default:
		return daifuku.Color{}, 0
	}
}

func clamp8(n int) uint8 {
	if n < 0 {
		return 0
	}
	if n > 255 {
		return 255
	}
	return uint8(n)
}

func parseParams(body []byte) []int {
	if len(body) == 0 {
		return nil
	}
	parts := strings.Split(string(body), ";")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		if p == "" {
			out = append(out, 0)
			continue
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			out = append(out, 0)
			continue
		}
		out = append(out, n)
	}
	return out
}

func param(params []int, i, def int) int {
	if i >= len(params) || params[i] == 0 {
		return def
	}
	return params[i]
}
