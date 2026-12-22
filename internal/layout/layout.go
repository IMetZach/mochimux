// Package layout computes nested split-tree geometry without I/O.
//
// tmux flag meaning is preserved:
//   - split-window -h (SplitHorizontal): panes side by side, vertical divider
//   - split-window -v (SplitVertical): panes stacked, horizontal divider
//
// Window content size is the client area after reserving chrome on up to
// four edges. The default reservation is one status row at the bottom.
// Borders, when enabled, consume a 1-cell slot on each internal split edge.
// Minimum pane content size is MinSize×MinSize.
package layout

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

const (
	// StatusRows is the default chrome reserved for the status bar. Prefer
	// Reservation so later chrome can occupy any of the four edges.
	StatusRows = 1

	// MinSize is the minimum pane content width and height.
	MinSize = 2

	defaultRatio = 0.5
)

// Reservation is chrome reserved on each edge of a client terminal.
// Content occupies the remaining rectangle. Left and Right hold a
// window-list sidebar when status_windows_position is left or right.
type Reservation struct {
	Top, Bottom, Left, Right int
}

// Chrome describes status-bar and window-list docking for one terminal.
type Chrome struct {
	StatusPosition  string
	WindowsPosition string
	ShowWindows     bool
	SidebarWidth    int
}

// ContentRect is the pane area after chrome reservation. Width and Height
// are sizes, not exclusive ends.
type ContentRect struct {
	X, Y, Width, Height int
}

// Rect converts c to a layout rectangle.
func (c ContentRect) Rect() Rect {
	return Rect{X: c.X, Y: c.Y, W: c.Width, H: c.Height}
}

// DefaultReservation is one status row at the bottom and no side chrome.
func DefaultReservation() Reservation {
	return Reservation{Bottom: StatusRows}
}

// ReservationFor maps status_position to a reservation. Unknown values
// keep the default bottom row.
func ReservationFor(statusPosition string) Reservation {
	if statusPosition == "top" {
		return Reservation{Top: StatusRows}
	}
	return DefaultReservation()
}

// ReservationForChrome reserves the status bar on its edge and, when the
// window list is docked away from that bar, the extra row or sidebar
// columns. The status bar always keeps a full-width row.
func ReservationForChrome(c Chrome) Reservation {
	res := ReservationFor(c.StatusPosition)
	if !c.ShowWindows {
		return res
	}
	pos := c.WindowsPosition
	if pos == "" {
		pos = c.StatusPosition
	}
	switch pos {
	case "top":
		if c.StatusPosition != "top" {
			res.Top = StatusRows
		}
	case "bottom":
		if c.StatusPosition == "top" {
			res.Bottom = StatusRows
		}
	case "left":
		if c.SidebarWidth > 0 {
			res.Left = c.SidebarWidth
		}
	case "right":
		if c.SidebarWidth > 0 {
			res.Right = c.SidebarWidth
		}
	}
	return res
}

// WindowsBarRow is the opposite-edge window-list row, or -1 when the list
// is not a full-width bar (same edge as the status bar, sidebar, or hidden).
func WindowsBarRow(statusPosition, windowsPosition string, showWindows bool, rows int) int {
	if !showWindows {
		return -1
	}
	if windowsPosition == "" {
		windowsPosition = statusPosition
	}
	if windowsPosition == statusPosition {
		return -1
	}
	if rows < 1 {
		return 0
	}
	switch windowsPosition {
	case "top":
		return 0
	case "bottom":
		return rows - 1
	default:
		return -1
	}
}

// SidebarRect is the left or right window-list rectangle. It occupies the
// content rows only, so the full-width status bar stays intact. Width 0
// means no sidebar.
func (r Reservation) SidebarRect(cols, rows int, windowsPosition string) ContentRect {
	content := r.Content(cols, rows)
	switch windowsPosition {
	case "left":
		if r.Left < 1 {
			return ContentRect{}
		}
		return ContentRect{X: 0, Y: content.Y, Width: r.Left, Height: content.Height}
	case "right":
		if r.Right < 1 {
			return ContentRect{}
		}
		x := cols - r.Right
		if x < 0 {
			x = 0
		}
		return ContentRect{X: x, Y: content.Y, Width: r.Right, Height: content.Height}
	default:
		return ContentRect{}
	}
}

// Content returns the pane rectangle after applying r to a cols×rows
// terminal. Width and Height are at least 1.
func (r Reservation) Content(cols, rows int) ContentRect {
	if cols < 1 {
		cols = 1
	}
	if rows < 1 {
		rows = 1
	}
	top, bottom, left, right := r.Top, r.Bottom, r.Left, r.Right
	if top < 0 {
		top = 0
	}
	if bottom < 0 {
		bottom = 0
	}
	if left < 0 {
		left = 0
	}
	if right < 0 {
		right = 0
	}
	if top+bottom >= rows {
		if top >= rows {
			top = rows - 1
			if top < 0 {
				top = 0
			}
		}
		bottom = rows - top - 1
		if bottom < 0 {
			bottom = 0
		}
	}
	if left+right >= cols {
		if left >= cols {
			left = cols - 1
			if left < 0 {
				left = 0
			}
		}
		right = cols - left - 1
		if right < 0 {
			right = 0
		}
	}
	w := cols - left - right
	h := rows - top - bottom
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	return ContentRect{X: left, Y: top, Width: w, Height: h}
}

// BarRow is the status-bar row for this reservation. Top chrome wins when
// both Top and Bottom are set. With neither, the last row is used.
func (r Reservation) BarRow(rows int) int {
	if rows < 1 {
		return 0
	}
	if r.Top > 0 {
		return 0
	}
	if r.Bottom > 0 {
		y := rows - r.Bottom
		if y < 0 {
			return 0
		}
		return y
	}
	return rows - 1
}

// StatusRow is the full-width status-bar row. The bar always occupies the
// configured edge even when a window-list bar sits on the opposite edge.
func StatusRow(statusPosition string, rows int) int {
	if rows < 1 {
		return 0
	}
	if statusPosition == "top" {
		return 0
	}
	return rows - 1
}

// Contains reports whether (x, y) is inside the content rectangle.
func (c ContentRect) Contains(x, y int) bool {
	return x >= c.X && y >= c.Y && x < c.X+c.Width && y < c.Y+c.Height
}

// ClampCursor keeps (x, y) inside the content rectangle.
func (c ContentRect) ClampCursor(x, y, cols, rows int) (int, int) {
	if cols < 1 {
		cols = 1
	}
	if rows < 1 {
		rows = 1
	}
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	if x >= cols {
		x = cols - 1
	}
	if y >= rows {
		y = rows - 1
	}
	if c.Width > 0 {
		if x < c.X {
			x = c.X
		}
		if x >= c.X+c.Width {
			x = c.X + c.Width - 1
		}
	}
	if c.Height > 0 {
		if y < c.Y {
			y = c.Y
		}
		if y >= c.Y+c.Height {
			y = c.Y + c.Height - 1
		}
	}
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	return x, y
}

// SplitDir is the orientation of an internal split node.
type SplitDir int

const (
	// SplitHorizontal is tmux split-window -h: left/right panes.
	SplitHorizontal SplitDir = iota
	// SplitVertical is tmux split-window -v: top/bottom panes.
	SplitVertical
)

// Direction is a select-pane arrow.
type Direction int

const (
	DirLeft Direction = iota
	DirRight
	DirUp
	DirDown
)

// Rect is a cell rectangle. W and H are sizes, not exclusive ends.
type Rect struct {
	X, Y, W, H int
}

// Contains reports whether (x, y) is inside r.
func (r Rect) Contains(x, y int) bool {
	return x >= r.X && y >= r.Y && x < r.X+r.W && y < r.Y+r.H
}

func (r Rect) cx() int { return r.X + r.W/2 }
func (r Rect) cy() int { return r.Y + r.H/2 }

// Node is a split tree. A leaf has Leaf true and uses PaneID. An internal
// node has Leaf false and children A and B.
type Node struct {
	Leaf   bool
	PaneID uint32
	Dir    SplitDir
	A, B   *Node
	Ratio  float64
}

// Leaf returns a new leaf node for paneID.
func Leaf(paneID uint32) *Node {
	return &Node{Leaf: true, PaneID: paneID}
}

// Options control geometry.
type Options struct {
	Borders bool
	MinW    int
	MinH    int
}

// DefaultOptions matches config.example.toml: borders on, 2×2 minimum.
func DefaultOptions() Options {
	return Options{Borders: true, MinW: MinSize, MinH: MinSize}
}

func (o Options) minW() int {
	if o.MinW <= 0 {
		return MinSize
	}
	return o.MinW
}

func (o Options) minH() int {
	if o.MinH <= 0 {
		return MinSize
	}
	return o.MinH
}

func (o Options) border() int {
	if o.Borders {
		return 1
	}
	return 0
}

// Geom is the computed layout of one window.
type Geom struct {
	Leaves  map[uint32]Rect
	Borders []Rect
}

// ErrTooSmall is returned when a split or layout cannot satisfy MinSize.
var ErrTooSmall = errors.New("layout: not enough space for split")

// ContentSize converts a client terminal size into window content size by
// applying the default bottom status reservation. Width is unchanged.
// Height is at least 1.
func ContentSize(cols, rows int) (int, int) {
	c := DefaultReservation().Content(cols, rows)
	return c.Width, c.Height
}

// OffsetGeom shifts every leaf and border rectangle by (dx, dy).
func OffsetGeom(g Geom, dx, dy int) Geom {
	if dx == 0 && dy == 0 {
		return g
	}
	out := Geom{
		Leaves:  make(map[uint32]Rect, len(g.Leaves)),
		Borders: make([]Rect, len(g.Borders)),
	}
	for id, r := range g.Leaves {
		r.X += dx
		r.Y += dy
		out.Leaves[id] = r
	}
	for i, r := range g.Borders {
		r.X += dx
		r.Y += dy
		out.Borders[i] = r
	}
	return out
}

// PlaceIn offsets content-local geometry into the reserved content origin.
func PlaceIn(g Geom, area ContentRect) Geom {
	return OffsetGeom(g, area.X, area.Y)
}

// Leaves returns pane IDs in tree order: left/top child A, then B.
// Cycle order for select-pane -t :.+ is this order.
func Leaves(n *Node) []uint32 {
	if n == nil {
		return nil
	}
	if n.Leaf {
		return []uint32{n.PaneID}
	}
	return append(Leaves(n.A), Leaves(n.B)...)
}

// Find returns the leaf node for paneID.
func Find(n *Node, paneID uint32) *Node {
	if n == nil {
		return nil
	}
	if n.Leaf {
		if n.PaneID == paneID {
			return n
		}
		return nil
	}
	if got := Find(n.A, paneID); got != nil {
		return got
	}
	return Find(n.B, paneID)
}

// Split replaces the leaf target with an internal node whose A child is the
// original pane and whose B child is newID. The caller must have already
// checked that the target rectangle can hold the split.
func Split(root *Node, target, newID uint32, dir SplitDir) (*Node, error) {
	if root == nil {
		return nil, errors.New("layout: empty tree")
	}
	if Find(root, target) == nil {
		return nil, fmt.Errorf("layout: pane %d not in tree", target)
	}
	if Find(root, newID) != nil {
		return nil, fmt.Errorf("layout: pane %d already in tree", newID)
	}
	var split func(*Node) *Node
	split = func(n *Node) *Node {
		if n.Leaf {
			if n.PaneID != target {
				return n
			}
			return &Node{
				Dir:   dir,
				A:     Leaf(n.PaneID),
				B:     Leaf(newID),
				Ratio: defaultRatio,
			}
		}
		n.A = split(n.A)
		n.B = split(n.B)
		return n
	}
	return split(root), nil
}

// Remove deletes paneID from the tree. The sibling subtree replaces the
// parent split. A nil result means the tree is empty.
func Remove(root *Node, paneID uint32) *Node {
	if root == nil {
		return nil
	}
	if root.Leaf {
		if root.PaneID == paneID {
			return nil
		}
		return root
	}
	if root.A != nil && root.A.Leaf && root.A.PaneID == paneID {
		return root.B
	}
	if root.B != nil && root.B.Leaf && root.B.PaneID == paneID {
		return root.A
	}
	root.A = Remove(root.A, paneID)
	root.B = Remove(root.B, paneID)
	if root.A == nil {
		return root.B
	}
	if root.B == nil {
		return root.A
	}
	return root
}

// Compute assigns rectangles for every leaf and every border slot.
func Compute(root *Node, width, height int, opt Options) (Geom, error) {
	g := Geom{Leaves: make(map[uint32]Rect)}
	if root == nil {
		return g, errors.New("layout: empty tree")
	}
	if width < opt.minW() || height < opt.minH() {
		return g, fmt.Errorf("%w: window %dx%d", ErrTooSmall, width, height)
	}
	if err := place(root, Rect{X: 0, Y: 0, W: width, H: height}, opt, &g); err != nil {
		return Geom{}, err
	}
	return g, nil
}

func place(n *Node, r Rect, opt Options, g *Geom) error {
	if n.Leaf {
		if r.W < opt.minW() || r.H < opt.minH() {
			return fmt.Errorf("%w: pane %d got %dx%d", ErrTooSmall, n.PaneID, r.W, r.H)
		}
		g.Leaves[n.PaneID] = r
		return nil
	}
	if n.A == nil || n.B == nil {
		return errors.New("layout: split missing child")
	}
	ratio := n.Ratio
	if ratio <= 0 || ratio >= 1 {
		ratio = defaultRatio
	}
	b := opt.border()
	switch n.Dir {
	case SplitHorizontal:
		usable := r.W - b
		aW, err := share(usable, ratio, opt.minW())
		if err != nil {
			return err
		}
		if err := place(n.A, Rect{X: r.X, Y: r.Y, W: aW, H: r.H}, opt, g); err != nil {
			return err
		}
		if b > 0 {
			g.Borders = append(g.Borders, Rect{X: r.X + aW, Y: r.Y, W: b, H: r.H})
		}
		return place(n.B, Rect{X: r.X + aW + b, Y: r.Y, W: usable - aW, H: r.H}, opt, g)
	case SplitVertical:
		usable := r.H - b
		aH, err := share(usable, ratio, opt.minH())
		if err != nil {
			return err
		}
		if err := place(n.A, Rect{X: r.X, Y: r.Y, W: r.W, H: aH}, opt, g); err != nil {
			return err
		}
		if b > 0 {
			g.Borders = append(g.Borders, Rect{X: r.X, Y: r.Y + aH, W: r.W, H: b})
		}
		return place(n.B, Rect{X: r.X, Y: r.Y + aH + b, W: r.W, H: usable - aH}, opt, g)
	default:
		return fmt.Errorf("layout: unknown split dir %d", n.Dir)
	}
}

func share(usable int, ratio float64, min int) (int, error) {
	if usable < 2*min {
		return 0, fmt.Errorf("%w: usable %d", ErrTooSmall, usable)
	}
	a := int(float64(usable) * ratio)
	if a < min {
		a = min
	}
	if usable-a < min {
		a = usable - min
	}
	return a, nil
}

// CanSplit reports whether rect can be split in dir under opt.
func CanSplit(r Rect, dir SplitDir, opt Options) bool {
	b := opt.border()
	switch dir {
	case SplitHorizontal:
		return r.W-b >= 2*opt.minW() && r.H >= opt.minH()
	case SplitVertical:
		return r.H-b >= 2*opt.minH() && r.W >= opt.minW()
	default:
		return false
	}
}

// ZoomGeom gives the active pane the whole content area. Other panes are
// omitted from Leaves; they keep their last pty size.
func ZoomGeom(active uint32, width, height int) Geom {
	return Geom{
		Leaves: map[uint32]Rect{
			active: {X: 0, Y: 0, W: width, H: height},
		},
	}
}

// ZoomGeomIn is ZoomGeom placed at the content origin.
func ZoomGeomIn(active uint32, area ContentRect) Geom {
	return PlaceIn(ZoomGeom(active, area.Width, area.Height), area)
}

// Neighbor returns the nearest pane in dir from current, using rectangle
// centers. Ties prefer the candidate whose center is closest on the
// perpendicular axis, then the smaller pane ID.
func Neighbor(leaves map[uint32]Rect, current uint32, dir Direction) (uint32, bool) {
	cur, ok := leaves[current]
	if !ok {
		return 0, false
	}
	type cand struct {
		id    uint32
		pri   int
		sec   int
		found bool
	}
	best := cand{}
	for id, r := range leaves {
		if id == current {
			continue
		}
		var pri, sec int
		switch dir {
		case DirLeft:
			if r.cx() >= cur.cx() {
				continue
			}
			pri = cur.cx() - r.cx()
			sec = abs(r.cy() - cur.cy())
		case DirRight:
			if r.cx() <= cur.cx() {
				continue
			}
			pri = r.cx() - cur.cx()
			sec = abs(r.cy() - cur.cy())
		case DirUp:
			if r.cy() >= cur.cy() {
				continue
			}
			pri = cur.cy() - r.cy()
			sec = abs(r.cx() - cur.cx())
		case DirDown:
			if r.cy() <= cur.cy() {
				continue
			}
			pri = r.cy() - cur.cy()
			sec = abs(r.cx() - cur.cx())
		default:
			return 0, false
		}
		if !best.found || pri < best.pri || (pri == best.pri && sec < best.sec) || (pri == best.pri && sec == best.sec && id < best.id) {
			best = cand{id: id, pri: pri, sec: sec, found: true}
		}
	}
	if !best.found {
		return 0, false
	}
	return best.id, true
}

// Cycle returns the next pane ID after current in tree order, wrapping.
func Cycle(order []uint32, current uint32, delta int) uint32 {
	if len(order) == 0 {
		return current
	}
	idx := 0
	for i, id := range order {
		if id == current {
			idx = i
			break
		}
	}
	n := len(order)
	idx = (idx + delta) % n
	if idx < 0 {
		idx += n
	}
	return order[idx]
}

// Dump renders a readable tree for the debug list-layout command.
func Dump(n *Node, indent int) string {
	if n == nil {
		return ""
	}
	pad := strings.Repeat("  ", indent)
	if n.Leaf {
		return fmt.Sprintf("%spane %%%d\n", pad, n.PaneID)
	}
	dir := "h"
	if n.Dir == SplitVertical {
		dir = "v"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%ssplit -%s ratio=%.2f\n", pad, dir, n.Ratio)
	b.WriteString(Dump(n.A, indent+1))
	b.WriteString(Dump(n.B, indent+1))
	return b.String()
}

// Overlap reports whether any two leaf rectangles share a cell.
func Overlap(leaves map[uint32]Rect) bool {
	ids := make([]uint32, 0, len(leaves))
	for id := range leaves {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for i := 0; i < len(ids); i++ {
		a := leaves[ids[i]]
		for j := i + 1; j < len(ids); j++ {
			if rectsOverlap(a, leaves[ids[j]]) {
				return true
			}
		}
	}
	return false
}

func rectsOverlap(a, b Rect) bool {
	return a.X < b.X+b.W && a.X+a.W > b.X && a.Y < b.Y+b.H && a.Y+a.H > b.Y
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
