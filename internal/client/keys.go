package client

import (
	"unicode/utf8"

	"github.com/IMetZach/daifuku"

	"github.com/IMetZach/mochimux/internal/keys"
)

// KeyName converts a Daifuku key into the canonical config key name.
func KeyName(k daifuku.Key) string {
	name := daifukuKeyName(k)
	parsed, err := keys.Parse(name)
	if err != nil {
		return name
	}
	return parsed.String()
}

func daifukuKeyName(k daifuku.Key) string {
	base := ""
	switch k.Code {
	case daifuku.KeyEnter:
		base = "Enter"
	case daifuku.KeyBackspace:
		base = "BSpace"
	case daifuku.KeyTab:
		base = "Tab"
	case daifuku.KeyEscape:
		base = "Escape"
	case daifuku.KeyUp:
		base = "Up"
	case daifuku.KeyDown:
		base = "Down"
	case daifuku.KeyRight:
		base = "Right"
	case daifuku.KeyLeft:
		base = "Left"
	case daifuku.KeyHome:
		base = "Home"
	case daifuku.KeyEnd:
		base = "End"
	case daifuku.KeyInsert:
		base = "Insert"
	case daifuku.KeyDelete:
		base = "Delete"
	case daifuku.KeyPgUp:
		base = "PageUp"
	case daifuku.KeyPgDown:
		base = "PageDown"
	case daifuku.KeyF1:
		base = "F1"
	case daifuku.KeyF2:
		base = "F2"
	case daifuku.KeyF3:
		base = "F3"
	case daifuku.KeyF4:
		base = "F4"
	case daifuku.KeyF5:
		base = "F5"
	case daifuku.KeyF6:
		base = "F6"
	case daifuku.KeyF7:
		base = "F7"
	case daifuku.KeyF8:
		base = "F8"
	case daifuku.KeyF9:
		base = "F9"
	case daifuku.KeyF10:
		base = "F10"
	case daifuku.KeyF11:
		base = "F11"
	case daifuku.KeyF12:
		base = "F12"
	case daifuku.KeyRune:
		if k.Rune == ' ' {
			base = "Space"
		} else {
			base = string(k.Rune)
		}
	default:
		return ""
	}
	if k.Mod&daifuku.ModCtrl != 0 && k.Code == daifuku.KeyRune {
		r := k.Rune
		if r >= 'A' && r <= 'Z' {
			r = r - 'A' + 'a'
		}
		base = "C-" + string(r)
	}
	if k.Mod&daifuku.ModAlt != 0 {
		base = "M-" + base
	}
	return base
}

// KeyBytes encodes a Daifuku key back to the bytes a pane pty expects.
func KeyBytes(k daifuku.Key) []byte {
	if k.Mod&daifuku.ModAlt != 0 && k.Code == daifuku.KeyRune {
		var buf [utf8.UTFMax]byte
		n := utf8.EncodeRune(buf[:], k.Rune)
		out := make([]byte, 1+n)
		out[0] = 0x1b
		copy(out[1:], buf[:n])
		if k.Mod&daifuku.ModCtrl != 0 {
			if b, ok := ctrlByte(k.Rune); ok {
				return []byte{0x1b, b}
			}
		}
		return out
	}
	switch k.Code {
	case daifuku.KeyEnter:
		return []byte{'\r'}
	case daifuku.KeyBackspace:
		return []byte{0x7f}
	case daifuku.KeyTab:
		if k.Mod&daifuku.ModShift != 0 {
			return []byte("\x1b[Z")
		}
		return []byte{'\t'}
	case daifuku.KeyEscape:
		return []byte{0x1b}
	case daifuku.KeyUp:
		return csiMod('A', k.Mod)
	case daifuku.KeyDown:
		return csiMod('B', k.Mod)
	case daifuku.KeyRight:
		return csiMod('C', k.Mod)
	case daifuku.KeyLeft:
		return csiMod('D', k.Mod)
	case daifuku.KeyHome:
		return csiMod('H', k.Mod)
	case daifuku.KeyEnd:
		return csiMod('F', k.Mod)
	case daifuku.KeyInsert:
		return tilde(2, k.Mod)
	case daifuku.KeyDelete:
		return tilde(3, k.Mod)
	case daifuku.KeyPgUp:
		return tilde(5, k.Mod)
	case daifuku.KeyPgDown:
		return tilde(6, k.Mod)
	case daifuku.KeyF1:
		return []byte("\x1bOP")
	case daifuku.KeyF2:
		return []byte("\x1bOQ")
	case daifuku.KeyF3:
		return []byte("\x1bOR")
	case daifuku.KeyF4:
		return []byte("\x1bOS")
	case daifuku.KeyF5:
		return tilde(15, k.Mod)
	case daifuku.KeyF6:
		return tilde(17, k.Mod)
	case daifuku.KeyF7:
		return tilde(18, k.Mod)
	case daifuku.KeyF8:
		return tilde(19, k.Mod)
	case daifuku.KeyF9:
		return tilde(20, k.Mod)
	case daifuku.KeyF10:
		return tilde(21, k.Mod)
	case daifuku.KeyF11:
		return tilde(23, k.Mod)
	case daifuku.KeyF12:
		return tilde(24, k.Mod)
	case daifuku.KeyRune:
		if k.Mod&daifuku.ModCtrl != 0 {
			if b, ok := ctrlByte(k.Rune); ok {
				return []byte{b}
			}
		}
		var buf [utf8.UTFMax]byte
		n := utf8.EncodeRune(buf[:], k.Rune)
		return append([]byte(nil), buf[:n]...)
	default:
		return nil
	}
}

func ctrlByte(r rune) (byte, bool) {
	switch r {
	case ' ', '@':
		return 0x00, true
	case '\\':
		return 0x1c, true
	case ']':
		return 0x1d, true
	case '^':
		return 0x1e, true
	case '_':
		return 0x1f, true
	}
	if r >= 'a' && r <= 'z' {
		return byte(r - 'a' + 1), true
	}
	if r >= 'A' && r <= 'Z' {
		return byte(r - 'A' + 1), true
	}
	return 0, false
}

func csiMod(final byte, mod daifuku.Mod) []byte {
	if mod == 0 {
		return []byte{0x1b, '[', final}
	}
	return []byte{0x1b, '[', '1', ';', byte('0' + modParam(mod)), final}
}

func tilde(n int, mod daifuku.Mod) []byte {
	if mod == 0 {
		return []byte(fmtTilde(n, 0))
	}
	return []byte(fmtTilde(n, modParam(mod)))
}

func fmtTilde(n, mod int) string {
	if mod == 0 {
		return "\x1b[" + itoa(n) + "~"
	}
	return "\x1b[" + itoa(n) + ";" + itoa(mod) + "~"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func modParam(mod daifuku.Mod) int {
	v := 1
	if mod&daifuku.ModShift != 0 {
		v += 1
	}
	if mod&daifuku.ModAlt != 0 {
		v += 2
	}
	if mod&daifuku.ModCtrl != 0 {
		v += 4
	}
	return v
}
