package status

import (
	"github.com/IMetZach/daifuku"

	"github.com/IMetZach/mochimux/internal/config"
)

// Palette is the Tokyo Night colors used by the status bar.
type Palette struct {
	Name      string
	BarFG     daifuku.Color
	BarBG     daifuku.Color
	ActiveFG  daifuku.Color
	ActiveBG  daifuku.Color
	NotifyFG  daifuku.Color
	SessionFG daifuku.Color
}

func rgb(hex uint32) daifuku.Color {
	return daifuku.RGB(uint8(hex>>16), uint8(hex>>8), uint8(hex))
}

// LookupPalette returns the named Tokyo Night palette. Unknown names use
// tokyo-night. The theme name is never painted on the status bar.
func LookupPalette(name string) Palette {
	switch name {
	case "tokyo-night-storm":
		return Palette{
			Name:      "tokyo-night-storm",
			BarFG:     rgb(0xa9b1d6),
			BarBG:     rgb(0x1f2335),
			ActiveFG:  rgb(0x1f2335),
			ActiveBG:  rgb(0x7aa2f7),
			NotifyFG:  rgb(0xe0af68),
			SessionFG: rgb(0x7dcfff),
		}
	case "tokyo-night-light":
		return Palette{
			Name:      "tokyo-night-light",
			BarFG:     rgb(0x343b58),
			BarBG:     rgb(0xd5d6db),
			ActiveFG:  rgb(0xe6e7ed),
			ActiveBG:  rgb(0x2959aa),
			NotifyFG:  rgb(0x8f5e15),
			SessionFG: rgb(0x0f4b6e),
		}
	default:
		_ = config.DefaultTheme
		return Palette{
			Name:      "tokyo-night",
			BarFG:     rgb(0xa9b1d6),
			BarBG:     rgb(0x16161e),
			ActiveFG:  rgb(0x16161e),
			ActiveBG:  rgb(0x7aa2f7),
			NotifyFG:  rgb(0xe0af68),
			SessionFG: rgb(0x7dcfff),
		}
	}
}

// BarStyle is the full-width status background and default foreground.
func (p Palette) BarStyle() daifuku.Style {
	return daifuku.Style{}.WithFG(p.BarFG).WithBG(p.BarBG)
}

// ActiveStyle highlights the current window with a distinct background.
func (p Palette) ActiveStyle() daifuku.Style {
	return daifuku.Style{}.WithAttr(daifuku.Bold).WithFG(p.ActiveFG).WithBG(p.ActiveBG)
}

// SessionStyle paints the session ID at the left end.
func (p Palette) SessionStyle() daifuku.Style {
	return daifuku.Style{}.WithAttr(daifuku.Bold).WithFG(p.SessionFG).WithBG(p.BarBG)
}

// NotifyStyle paints notification text on the far right.
func (p Palette) NotifyStyle() daifuku.Style {
	return daifuku.Style{}.WithFG(p.NotifyFG).WithBG(p.BarBG)
}

// StyleFor maps a composed cell to a Daifuku style.
func (p Palette) StyleFor(c Cell) daifuku.Style {
	switch {
	case c.Active:
		return p.ActiveStyle()
	case c.Session:
		return p.SessionStyle()
	case c.Notify:
		return p.NotifyStyle()
	default:
		return p.BarStyle()
	}
}
