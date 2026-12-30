// Package notify owns the MochiMux notification queue, wire format, and
// playback policy. The compositor draws the panel in the status section;
// this package does not open a terminal.
//
// Queue order is FIFO: index 0 is the oldest item. Playback is oldest-first
// so nothing starves. The currently playing item stays in the queue until
// its duration elapses, then it is removed, so #{notification_count} is
// len(queue) including the item on screen.
//
// Wire format on the notify Unix socket (one connection may carry one
// message or several newline-delimited messages):
//
//	{"title":"Build","body":"ok"}
//
// A line that is not a JSON object is treated as a plain-text body with an
// empty title, so `echo hello | nc -U "$MOCHIMUX_NOTIFY_SOCKET"` works.
// Empty payloads and payloads larger than MaxPayload (8 KiB) are rejected.
// Notification text is never executed.
package notify

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/IMetZach/daifuku"
)

const (
	// MaxPayload is the largest accepted notify-socket payload.
	MaxPayload = 8 << 10
	// DefaultMaxQueue is used when notifications.max_queue is unset.
	DefaultMaxQueue = 50
	// DefaultFormat matches config.example.toml.
	DefaultFormat = "#{title}: #{body}"
	// MarqueeStep is how often the visible window shifts by one column.
	MarqueeStep = 200 * time.Millisecond
	marqueeGap  = "   "
)

// ErrEmpty is returned when a payload has no notification text.
var ErrEmpty = errors.New("notify: empty payload")

// ErrTooLarge is returned when a payload exceeds MaxPayload.
var ErrTooLarge = errors.New("notify: payload exceeds 8 KiB")

// Notification is one queued message.
type Notification struct {
	ID        uint64
	Title     string
	Body      string
	CreatedAt time.Time
}

// Message is a parsed title/body pair before it is assigned an ID.
type Message struct {
	Title string
	Body  string
}

// Queue is a server-side FIFO of notifications. Oldest is at index 0.
type Queue struct {
	items  []Notification
	max    int
	nextID uint64
}

// NewQueue returns an empty queue. max < 1 becomes DefaultMaxQueue.
func NewQueue(max int) *Queue {
	q := &Queue{}
	q.SetMax(max)
	return q
}

// SetMax changes the drop threshold. Excess oldest items are discarded.
func (q *Queue) SetMax(max int) {
	if q == nil {
		return
	}
	if max < 1 {
		max = DefaultMaxQueue
	}
	q.max = max
	q.trim()
}

// Max is the current drop threshold.
func (q *Queue) Max() int {
	if q == nil || q.max < 1 {
		return DefaultMaxQueue
	}
	return q.max
}

// Len is the number of queued items, including one that is playing.
func (q *Queue) Len() int {
	if q == nil {
		return 0
	}
	return len(q.items)
}

// Items returns a copy of the queue, oldest first.
func (q *Queue) Items() []Notification {
	if q == nil || len(q.items) == 0 {
		return nil
	}
	out := make([]Notification, len(q.items))
	copy(out, q.items)
	return out
}

// Peek returns the oldest item.
func (q *Queue) Peek() (Notification, bool) {
	if q == nil || len(q.items) == 0 {
		return Notification{}, false
	}
	return q.items[0], true
}

// Contains reports whether id is still queued.
func (q *Queue) Contains(id uint64) bool {
	if q == nil {
		return false
	}
	for _, n := range q.items {
		if n.ID == id {
			return true
		}
	}
	return false
}

// Push appends n, assigning ID and CreatedAt when they are zero. When the
// queue exceeds max, the oldest items are dropped. dropped is true if any
// item was discarded.
func (q *Queue) Push(n Notification) (stored Notification, dropped bool) {
	if q == nil {
		return n, false
	}
	if q.max < 1 {
		q.max = DefaultMaxQueue
	}
	q.nextID++
	if n.ID == 0 {
		n.ID = q.nextID
	} else if n.ID > q.nextID {
		q.nextID = n.ID
	}
	if n.CreatedAt.IsZero() {
		n.CreatedAt = time.Now()
	}
	q.items = append(q.items, n)
	before := len(q.items)
	q.trim()
	return n, len(q.items) < before
}

// Pop removes and returns the oldest item.
func (q *Queue) Pop() (Notification, bool) {
	if q == nil || len(q.items) == 0 {
		return Notification{}, false
	}
	n := q.items[0]
	q.items = q.items[1:]
	return n, true
}

// Remove drops the item with id, if present.
func (q *Queue) Remove(id uint64) bool {
	if q == nil {
		return false
	}
	for i, n := range q.items {
		if n.ID == id {
			q.items = append(q.items[:i], q.items[i+1:]...)
			return true
		}
	}
	return false
}

// Clear empties the queue. IDs keep increasing.
func (q *Queue) Clear() {
	if q == nil {
		return
	}
	q.items = nil
}

func (q *Queue) trim() {
	if q.max < 1 {
		return
	}
	for len(q.items) > q.max {
		q.items = q.items[1:]
	}
}

// ParsePayload decodes one notify-socket payload into zero or more messages.
// data must be non-empty and at most MaxPayload bytes.
func ParsePayload(data []byte) ([]Message, error) {
	if len(data) > MaxPayload {
		return nil, ErrTooLarge
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, ErrEmpty
	}
	// A single JSON object may omit the trailing newline.
	trimmed := bytes.TrimSpace(data)
	if trimmed[0] == '{' && !bytes.Contains(trimmed, []byte{'\n'}) {
		msg, err := parseLine(string(trimmed))
		if err != nil {
			return nil, err
		}
		return []Message{msg}, nil
	}
	var out []Message
	for _, raw := range bytes.Split(data, []byte{'\n'}) {
		line := strings.TrimSpace(string(raw))
		if line == "" {
			continue
		}
		msg, err := parseLine(line)
		if err != nil {
			return nil, err
		}
		out = append(out, msg)
	}
	if len(out) == 0 {
		return nil, ErrEmpty
	}
	return out, nil
}

func parseLine(line string) (Message, error) {
	if strings.HasPrefix(line, "{") {
		var wire struct {
			Title string `json:"title"`
			Body  string `json:"body"`
		}
		if err := json.Unmarshal([]byte(line), &wire); err == nil {
			if strings.TrimSpace(wire.Title) == "" && strings.TrimSpace(wire.Body) == "" {
				return Message{}, ErrEmpty
			}
			return Message{Title: wire.Title, Body: wire.Body}, nil
		}
		// Invalid JSON is treated as plain text so a body that happens to
		// start with '{' is still accepted.
	}
	if strings.TrimSpace(line) == "" {
		return Message{}, ErrEmpty
	}
	return Message{Body: line}, nil
}

// RegionWidth is the notification panel width for size at screenWidth.
// small = 25%, medium = 30%, large = 50%, using integer floor. The panel
// lives in the status section of the unified bar.
func RegionWidth(size string, screenWidth int) int {
	if screenWidth < 1 {
		return 0
	}
	pct := 30
	switch size {
	case "small":
		pct = 25
	case "large":
		pct = 50
	}
	w := screenWidth * pct / 100
	if w < 1 {
		w = 1
	}
	if w > screenWidth {
		w = screenWidth
	}
	return w
}

// ExpandFormat replaces #{title} and #{body} in format. An empty format
// uses DefaultFormat. Unknown tokens expand to empty.
func ExpandFormat(format, title, body string) string {
	if format == "" {
		format = DefaultFormat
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
			switch token {
			case "title":
				b.WriteString(title)
			case "body":
				b.WriteString(body)
			}
			i += 2 + end + 1
			continue
		}
		r, n := utf8.DecodeRuneInString(format[i:])
		b.WriteRune(r)
		i += n
	}
	return b.String()
}

// TextWidth is the Daifuku column width of s.
func TextWidth(s string) int {
	return daifuku.StringWidth(s)
}

// Window returns the visible slice of text for a region of the given width.
// If text fits, it is returned unchanged. Otherwise offset columns are
// skipped and the slice is clipped to width. Offset wraps with a short gap
// so a long string keeps scrolling for the whole duration.
func Window(text string, width, offset int) string {
	if width < 1 {
		return ""
	}
	if TextWidth(text) <= width {
		return text
	}
	loop := text + marqueeGap
	loopW := TextWidth(loop)
	if loopW < 1 {
		return clipToWidth(text, width)
	}
	if offset < 0 {
		offset = 0
	}
	offset = offset % loopW
	doubled := loop + loop
	return sliceWidth(doubled, offset, width)
}

func clipToWidth(s string, width int) string {
	return sliceWidth(s, 0, width)
}

func sliceWidth(s string, skip, width int) string {
	col := 0
	start := -1
	var b strings.Builder
	taken := 0
	for _, r := range s {
		w := daifuku.StringWidth(string(r))
		if w < 1 {
			w = 1
		}
		if start < 0 {
			if col+w <= skip {
				col += w
				continue
			}
			start = 0
		}
		if taken+w > width {
			break
		}
		b.WriteRune(r)
		taken += w
		col += w
	}
	return b.String()
}

// Playback tracks the item currently shown in the region.
type Playback struct {
	Active  bool
	ID      uint64
	Started time.Time
}

// Start begins showing id at now.
func (p *Playback) Start(id uint64, now time.Time) {
	p.Active = true
	p.ID = id
	p.Started = now
}

// Stop hides the region.
func (p *Playback) Stop() {
	p.Active = false
	p.ID = 0
	p.Started = time.Time{}
}

// Expired reports whether the current item has been shown for duration.
func (p *Playback) Expired(now time.Time, duration time.Duration) bool {
	if p == nil || !p.Active {
		return false
	}
	if duration < 0 {
		duration = 0
	}
	return !now.Before(p.Started.Add(duration))
}

// Offset is the marquee column shift at now.
func (p *Playback) Offset(now time.Time) int {
	if p == nil || !p.Active {
		return 0
	}
	elapsed := now.Sub(p.Started)
	if elapsed < 0 {
		return 0
	}
	return int(elapsed / MarqueeStep)
}

// FormatList renders queued items oldest first, one per line.
func FormatList(items []Notification, format string) string {
	if len(items) == 0 {
		return "(no notifications)"
	}
	var b strings.Builder
	for i, n := range items {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "%d  %s", n.ID, ExpandFormat(format, n.Title, n.Body))
	}
	return b.String()
}
