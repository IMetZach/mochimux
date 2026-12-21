package keys

import "time"

// Mode is the per-client prefix machine state.
type Mode int

const (
	// ModeNormal sends keys to the active pane, except the prefix.
	ModeNormal Mode = iota
	// ModePrefixWait consumes the next key as a binding lookup.
	ModePrefixWait
)

// DefaultTimeout is how long PrefixWait lasts with no key. tmux waits
// indefinitely; a short timeout matches the Phase 04 state diagram.
const DefaultTimeout = time.Second

// Action is what the server should do with one key.
type Action int

const (
	// ActionPane writes the key (or its bytes) to the active pane.
	ActionPane Action = iota
	// ActionNone drops the key (prefix consumed, unbound, cancelled).
	ActionNone
	// ActionCommand runs Command.
	ActionCommand
	// ActionLiteralPrefix writes the prefix bytes to the pane (C-a C-a).
	ActionLiteralPrefix
)

// Result is the outcome of feeding one key.
type Result struct {
	Action  Action
	Command string
	Key     Key
}

// Table maps a canonical key name to a command string.
type Table map[string]string

// Machine is one client's prefix state. The server owns one per client.
type Machine struct {
	Prefix  Key
	Binds   Table
	Timeout time.Duration

	mode    Mode
	armedAt time.Time
}

// NewMachine returns a machine in Normal mode.
func NewMachine(prefix Key, binds Table) *Machine {
	if prefix.Name == "" {
		prefix = Key{Name: "C-a"}
	}
	if binds == nil {
		binds = Table{}
	}
	return &Machine{Prefix: prefix, Binds: binds, Timeout: DefaultTimeout}
}

// Mode reports the current state.
func (m *Machine) Mode() Mode {
	if m == nil {
		return ModeNormal
	}
	return m.mode
}

// Reset returns the machine to Normal.
func (m *Machine) Reset() {
	if m == nil {
		return
	}
	m.mode = ModeNormal
	m.armedAt = time.Time{}
}

// Expire returns to Normal if PrefixWait has timed out. now is the clock.
func (m *Machine) Expire(now time.Time) bool {
	if m == nil || m.mode != ModePrefixWait {
		return false
	}
	if m.Timeout <= 0 || m.armedAt.IsZero() {
		return false
	}
	if now.Sub(m.armedAt) < m.Timeout {
		return false
	}
	m.Reset()
	return true
}

// Feed applies one key at time now.
func (m *Machine) Feed(k Key, now time.Time) Result {
	if m == nil {
		return Result{Action: ActionPane, Key: k}
	}
	m.Expire(now)
	if m.mode == ModePrefixWait {
		m.Reset()
		if k.IsEscape() {
			return Result{Action: ActionNone, Key: k}
		}
		if k.Equal(m.Prefix) {
			return Result{Action: ActionLiteralPrefix, Key: k}
		}
		if cmd, ok := m.Binds[k.Name]; ok && cmd != "" {
			return Result{Action: ActionCommand, Command: cmd, Key: k}
		}
		return Result{Action: ActionNone, Key: k}
	}
	if k.Equal(m.Prefix) {
		m.mode = ModePrefixWait
		m.armedAt = now
		return Result{Action: ActionNone, Key: k}
	}
	return Result{Action: ActionPane, Key: k}
}

// FeedBytes decodes as many keys as possible from data. leftover is any
// incomplete trailing sequence. In Normal mode, bytes that are not the
// prefix stay as raw pane input so UTF-8 and CSI sequences pass through.
func (m *Machine) FeedBytes(data []byte, now time.Time) (results []Result, pane []byte, leftover []byte) {
	if m == nil {
		return nil, append([]byte(nil), data...), nil
	}
	m.Expire(now)
	buf := append([]byte(nil), data...)
	for len(buf) > 0 {
		if m.mode == ModeNormal {
			n, incomplete := PrefixLen(buf, m.Prefix)
			if incomplete && n == 0 && len(m.Prefix.Bytes()) > 1 {
				// Could still become the prefix; hold the bytes.
				if startsWith(m.Prefix.Bytes(), buf) {
					return results, pane, buf
				}
			}
			if n > 0 {
				if len(pane) > 0 {
					results = append(results, Result{Action: ActionPane})
				}
				m.mode = ModePrefixWait
				m.armedAt = now
				results = append(results, Result{Action: ActionNone, Key: m.Prefix})
				buf = buf[n:]
				continue
			}
			// Not the prefix: consume one decoded key's bytes as pane
			// input when we can, otherwise one byte. Prefer passing
			// the original bytes through unchanged.
			_, kn, inc := Decode(buf)
			if inc {
				// Hold a trailing incomplete sequence only if we are
				// not sure; in Normal mode incomplete CSI should still
				// reach the pane immediately so applications see ESC.
				pane = append(pane, buf...)
				buf = nil
				break
			}
			if kn < 1 {
				kn = 1
			}
			pane = append(pane, buf[:kn]...)
			buf = buf[kn:]
			continue
		}
		k, n, inc := Decode(buf)
		if inc {
			return results, pane, buf
		}
		if n < 1 {
			n = 1
		}
		buf = buf[n:]
		results = append(results, m.Feed(k, now))
	}
	return results, pane, nil
}

func startsWith(full, part []byte) bool {
	if len(part) > len(full) {
		return false
	}
	for i := range part {
		if part[i] != full[i] {
			return false
		}
	}
	return true
}
