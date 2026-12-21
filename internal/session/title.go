package session

import (
	"bytes"
)

// ParseOSCTitle extracts the last OSC 0 or OSC 2 title from a pty chunk.
// Sequences end with BEL or ST (ESC \).
func ParseOSCTitle(data []byte) (string, bool) {
	title := ""
	found := false
	for i := 0; i < len(data); i++ {
		if data[i] != 0x1b || i+1 >= len(data) || data[i+1] != ']' {
			continue
		}
		j := i + 2
		if j >= len(data) {
			break
		}
		if data[j] != '0' && data[j] != '2' {
			continue
		}
		j++
		if j >= len(data) || data[j] != ';' {
			continue
		}
		j++
		start := j
		end := -1
		for j < len(data) {
			if data[j] == 0x07 {
				end = j
				break
			}
			if data[j] == 0x1b && j+1 < len(data) && data[j+1] == '\\' {
				end = j
				break
			}
			j++
		}
		if end < 0 {
			break
		}
		title = string(bytes.TrimSpace(data[start:end]))
		found = title != ""
		i = end
	}
	return title, found
}
