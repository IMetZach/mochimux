// Package keys parses tmux-style key names, decodes terminal bytes, and
// runs the per-client prefix state machine.
package keys

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Key is one decoded keypress. Names match the config syntax: "C-a",
// "Left", "%", "F1".
type Key struct {
	Name string
}

// Parse converts a config key name into a Key. Accepted forms include
// "C-a", "M-a", "F1", "Left", and a single printable character.
func Parse(name string) (Key, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Key{}, fmt.Errorf("empty key")
	}
	if canon, ok := named[strings.ToLower(name)]; ok {
		return Key{Name: canon}, nil
	}
	upper := strings.ToUpper(name)
	if strings.HasPrefix(upper, "C-") {
		rest := name[2:]
		if rest == "" {
			return Key{}, fmt.Errorf("invalid key %q", name)
		}
		r, n := utf8.DecodeRuneInString(rest)
		if n != len(rest) || r == utf8.RuneError {
			return Key{}, fmt.Errorf("invalid key %q", name)
		}
		if r >= 'A' && r <= 'Z' {
			r = unicode.ToLower(r)
		}
		if !unicode.IsPrint(r) && r != ' ' {
			return Key{}, fmt.Errorf("invalid key %q", name)
		}
		return Key{Name: "C-" + string(r)}, nil
	}
	if strings.HasPrefix(upper, "M-") {
		rest := name[2:]
		if rest == "" {
			return Key{}, fmt.Errorf("invalid key %q", name)
		}
		inner, err := Parse(rest)
		if err != nil {
			return Key{}, fmt.Errorf("invalid key %q", name)
		}
		return Key{Name: "M-" + inner.Name}, nil
	}
	if strings.HasPrefix(upper, "F") && len(name) > 1 {
		n, err := strconv.Atoi(name[1:])
		if err != nil || n < 1 || n > 12 {
			return Key{}, fmt.Errorf("invalid key %q", name)
		}
		return Key{Name: "F" + strconv.Itoa(n)}, nil
	}
	r, n := utf8.DecodeRuneInString(name)
	if n != len(name) || r == utf8.RuneError || r == 0 {
		return Key{}, fmt.Errorf("invalid key %q", name)
	}
	return Key{Name: string(r)}, nil
}

// String returns the canonical key name.
func (k Key) String() string { return k.Name }

// Equal reports whether two keys are the same after canonicalization.
func (k Key) Equal(other Key) bool { return k.Name == other.Name }

// IsEscape reports whether k is the Escape key.
func (k Key) IsEscape() bool { return k.Name == "Escape" }

// Bytes returns the terminal bytes that produce k, used for send-prefix
// and for writing decoded keys through to a pane.
func (k Key) Bytes() []byte {
	if k.Name == "" {
		return nil
	}
	if strings.HasPrefix(k.Name, "C-") && utf8.RuneCountInString(k.Name) == 3 {
		r, _ := utf8.DecodeRuneInString(k.Name[2:])
		if b, ok := ctrlByte(r); ok {
			return []byte{b}
		}
	}
	if strings.HasPrefix(k.Name, "M-") {
		inner := Key{Name: k.Name[2:]}
		b := inner.Bytes()
		if len(b) == 0 {
			return nil
		}
		return append([]byte{0x1b}, b...)
	}
	if seq, ok := namedBytes[k.Name]; ok {
		return append([]byte(nil), seq...)
	}
	return []byte(k.Name)
}

var named = map[string]string{
	"escape":    "Escape",
	"esc":       "Escape",
	"enter":     "Enter",
	"return":    "Enter",
	"tab":       "Tab",
	"space":     "Space",
	"bspace":    "BSpace",
	"backspace": "BSpace",
	"up":        "Up",
	"down":      "Down",
	"left":      "Left",
	"right":     "Right",
	"home":      "Home",
	"end":       "End",
	"pageup":    "PageUp",
	"ppage":     "PageUp",
	"pagedown":  "PageDown",
	"npage":     "PageDown",
	"insert":    "Insert",
	"ic":        "Insert",
	"delete":    "Delete",
	"dc":        "Delete",
}

var namedBytes = map[string][]byte{
	"Escape":   {0x1b},
	"Enter":    {'\r'},
	"Tab":      {'\t'},
	"Space":    {' '},
	"BSpace":   {0x7f},
	"Up":       []byte("\x1b[A"),
	"Down":     []byte("\x1b[B"),
	"Right":    []byte("\x1b[C"),
	"Left":     []byte("\x1b[D"),
	"Home":     []byte("\x1b[H"),
	"End":      []byte("\x1b[F"),
	"Insert":   []byte("\x1b[2~"),
	"Delete":   []byte("\x1b[3~"),
	"PageUp":   []byte("\x1b[5~"),
	"PageDown": []byte("\x1b[6~"),
	"F1":       []byte("\x1bOP"),
	"F2":       []byte("\x1bOQ"),
	"F3":       []byte("\x1bOR"),
	"F4":       []byte("\x1bOS"),
	"F5":       []byte("\x1b[15~"),
	"F6":       []byte("\x1b[17~"),
	"F7":       []byte("\x1b[18~"),
	"F8":       []byte("\x1b[19~"),
	"F9":       []byte("\x1b[20~"),
	"F10":      []byte("\x1b[21~"),
	"F11":      []byte("\x1b[23~"),
	"F12":      []byte("\x1b[24~"),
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

// FromCtrlByte converts a C0 control byte to a C- key, if it is one.
func FromCtrlByte(b byte) (Key, bool) {
	switch b {
	case 0x00:
		return Key{Name: "C- "}, true
	case 0x1b:
		return Key{Name: "Escape"}, true
	case 0x1c:
		return Key{Name: "C-\\"}, true
	case 0x1d:
		return Key{Name: "C-]"}, true
	case 0x1e:
		return Key{Name: "C-^"}, true
	case 0x1f:
		return Key{Name: "C-_"}, true
	case '\t':
		return Key{Name: "Tab"}, true
	case '\r', '\n':
		return Key{Name: "Enter"}, true
	case 0x7f:
		return Key{Name: "BSpace"}, true
	}
	if b >= 1 && b <= 26 {
		return Key{Name: "C-" + string(rune('a'+b-1))}, true
	}
	return Key{}, false
}
