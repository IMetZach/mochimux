package render

import (
	"github.com/IMetZach/daifuku"

	"github.com/IMetZach/mochimux/internal/protocol"
	"github.com/IMetZach/mochimux/internal/vt"
)

func colorToProto(c daifuku.Color) protocol.Color {
	return protocol.Color{Kind: uint8(c.Kind), Index: c.Index, R: c.R, G: c.G, B: c.B}
}

func colorFromProto(c protocol.Color) daifuku.Color {
	return daifuku.Color{Kind: daifuku.ColorKind(c.Kind), Index: c.Index, R: c.R, G: c.G, B: c.B}
}

func styleToProto(st daifuku.Style) (attr uint16, ul uint8, fg, bg protocol.Color) {
	return uint16(st.Attr), uint8(st.Underline), colorToProto(st.FG), colorToProto(st.BG)
}

// StyleFromProto rebuilds a Daifuku style from a protocol cell.
func StyleFromProto(c protocol.Cell) daifuku.Style {
	return daifuku.Style{
		Attr:      daifuku.Attr(c.Attr),
		Underline: daifuku.UnderlineStyle(c.Underline),
		FG:        colorFromProto(c.FG),
		BG:        colorFromProto(c.BG),
	}
}

func cellFromVT(c vt.Cell) protocol.Cell {
	attr, ul, fg, bg := styleToProto(c.Style)
	r := c.Rune
	text := c.Text
	if c.Width == 0 {
		r = 0
		text = ""
	}
	if r == 0 && c.Width > 0 {
		r = ' '
		text = " "
	}
	return protocol.Cell{Text: text, Rune: r, Width: c.Width, Attr: attr, Underline: ul, FG: fg, BG: bg}
}

func blankProto() protocol.Cell {
	return protocol.Cell{Rune: ' ', Text: " ", Width: 1}
}

func cellsEqual(a, b protocol.Cell) bool {
	return a == b
}
