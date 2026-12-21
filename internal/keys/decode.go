package keys

import (
	"unicode/utf8"
)

// Decode reads one key from b. n is the number of bytes consumed.
// incomplete is true when b starts a sequence that needs more bytes.
func Decode(b []byte) (k Key, n int, incomplete bool) {
	if len(b) == 0 {
		return Key{}, 0, true
	}
	if b[0] == 0x1b {
		return decodeEscape(b)
	}
	if b[0] < 0x20 || b[0] == 0x7f {
		if key, ok := FromCtrlByte(b[0]); ok {
			return key, 1, false
		}
		return Key{Name: string(rune(b[0]))}, 1, false
	}
	r, size := utf8.DecodeRune(b)
	if r == utf8.RuneError && size == 1 {
		if !utf8.FullRune(b) {
			return Key{}, 0, true
		}
		return Key{Name: string(r)}, 1, false
	}
	if r == ' ' {
		return Key{Name: "Space"}, size, false
	}
	return Key{Name: string(r)}, size, false
}

func decodeEscape(b []byte) (Key, int, bool) {
	if len(b) == 1 {
		return Key{}, 0, true
	}
	switch b[1] {
	case '[':
		return decodeCSI(b)
	case 'O':
		return decodeSS3(b)
	default:
		// Meta / Alt: ESC + next key.
		inner, n, incomplete := Decode(b[1:])
		if incomplete {
			return Key{}, 0, true
		}
		if inner.Name == "" {
			return Key{Name: "Escape"}, 1, false
		}
		return Key{Name: "M-" + inner.Name}, 1 + n, false
	}
}

func decodeCSI(b []byte) (Key, int, bool) {
	// b[0]=ESC, b[1]='['
	if len(b) < 3 {
		return Key{}, 0, true
	}
	i := 2
	for i < len(b) && (b[i] < 0x40 || b[i] > 0x7e) {
		i++
	}
	if i >= len(b) {
		return Key{}, 0, true
	}
	final := b[i]
	seq := string(b[:i+1])
	n := i + 1
	switch final {
	case 'A':
		return Key{Name: "Up"}, n, false
	case 'B':
		return Key{Name: "Down"}, n, false
	case 'C':
		return Key{Name: "Right"}, n, false
	case 'D':
		return Key{Name: "Left"}, n, false
	case 'H':
		return Key{Name: "Home"}, n, false
	case 'F':
		return Key{Name: "End"}, n, false
	case 'Z':
		return Key{Name: "Tab"}, n, false
	case '~':
		switch csiNumber(b[2:i]) {
		case 1, 7:
			return Key{Name: "Home"}, n, false
		case 2:
			return Key{Name: "Insert"}, n, false
		case 3:
			return Key{Name: "Delete"}, n, false
		case 4, 8:
			return Key{Name: "End"}, n, false
		case 5:
			return Key{Name: "PageUp"}, n, false
		case 6:
			return Key{Name: "PageDown"}, n, false
		case 15:
			return Key{Name: "F5"}, n, false
		case 17:
			return Key{Name: "F6"}, n, false
		case 18:
			return Key{Name: "F7"}, n, false
		case 19:
			return Key{Name: "F8"}, n, false
		case 20:
			return Key{Name: "F9"}, n, false
		case 21:
			return Key{Name: "F10"}, n, false
		case 23:
			return Key{Name: "F11"}, n, false
		case 24:
			return Key{Name: "F12"}, n, false
		}
	}
	_ = seq
	// Unknown CSI: treat as Escape plus the rest so the prefix machine
	// can cancel rather than stall.
	return Key{Name: "Escape"}, 1, false
}

func decodeSS3(b []byte) (Key, int, bool) {
	if len(b) < 3 {
		return Key{}, 0, true
	}
	switch b[2] {
	case 'A':
		return Key{Name: "Up"}, 3, false
	case 'B':
		return Key{Name: "Down"}, 3, false
	case 'C':
		return Key{Name: "Right"}, 3, false
	case 'D':
		return Key{Name: "Left"}, 3, false
	case 'H':
		return Key{Name: "Home"}, 3, false
	case 'F':
		return Key{Name: "End"}, 3, false
	case 'P':
		return Key{Name: "F1"}, 3, false
	case 'Q':
		return Key{Name: "F2"}, 3, false
	case 'R':
		return Key{Name: "F3"}, 3, false
	case 'S':
		return Key{Name: "F4"}, 3, false
	}
	return Key{Name: "Escape"}, 1, false
}

func csiNumber(p []byte) int {
	n := 0
	started := false
	for _, c := range p {
		if c >= '0' && c <= '9' {
			started = true
			n = n*10 + int(c-'0')
			continue
		}
		if started {
			break
		}
	}
	return n
}

// PrefixLen reports how many leading bytes of b match prefix. 0 means no
// match. incomplete is true when b is a prefix of the prefix sequence.
func PrefixLen(b []byte, prefix Key) (n int, incomplete bool) {
	want := prefix.Bytes()
	if len(want) == 0 {
		return 0, false
	}
	if len(b) < len(want) {
		for i := range b {
			if b[i] != want[i] {
				return 0, false
			}
		}
		return 0, true
	}
	for i := range want {
		if b[i] != want[i] {
			return 0, false
		}
	}
	return len(want), false
}
