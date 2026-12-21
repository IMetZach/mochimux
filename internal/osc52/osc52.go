// Package osc52 encodes and decodes OSC 52 clipboard sequences.
//
// MochiMux v1 copies through OSC 52 only. It never runs xclip, wl-copy,
// pbcopy, or tmux set-clipboard helpers. The client writes the sequence to
// the outer tty. Raw text longer than MaxRaw is rejected so a yank or a pane
// application cannot flood the terminal; the paste buffer is kept separately.
package osc52

import (
	"encoding/base64"
	"strings"
)

// MaxRaw is the largest clipboard payload, in bytes of decoded text.
const MaxRaw = 100 << 10

// Fits reports whether text is non-empty and within the payload cap.
func Fits(text string) bool {
	return text != "" && len(text) <= MaxRaw
}

// Encode returns the BEL-terminated OSC 52 sequence for the clipboard
// selection "c". ok is false when text is empty or over MaxRaw.
func Encode(text string) (frame []byte, ok bool) {
	if !Fits(text) {
		return nil, false
	}
	b64 := base64.StdEncoding.EncodeToString([]byte(text))
	out := make([]byte, 0, 8+len(b64))
	out = append(out, 0x1b, ']', '5', '2', ';', 'c', ';')
	out = append(out, b64...)
	out = append(out, 0x07)
	return out, true
}

// DecodeParams decodes the parameter string that follows "52;" in an OSC
// payload, for example "c;aGk=" or ";aGk=". A query ("?") and an empty
// payload are ignored. Both padded and unpadded base64 are accepted.
// ok is false when the decoded text is empty, invalid, or over MaxRaw.
func DecodeParams(params string) (text string, ok bool) {
	params = strings.TrimSpace(params)
	if params == "" || params == "?" {
		return "", false
	}
	payload := params
	if i := strings.LastIndexByte(params, ';'); i >= 0 {
		payload = params[i+1:]
	}
	payload = strings.TrimSpace(payload)
	if payload == "" || payload == "?" {
		return "", false
	}
	raw, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(payload)
		if err != nil {
			return "", false
		}
	}
	if len(raw) == 0 || len(raw) > MaxRaw {
		return "", false
	}
	return string(raw), true
}
