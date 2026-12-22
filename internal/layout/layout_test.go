package layout

import (
	"errors"
	"testing"
)

func TestSinglePaneFillsWindow(t *testing.T) {
	t.Parallel()
	g, err := Compute(Leaf(0), 80, 23, DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	got := g.Leaves[0]
	want := Rect{X: 0, Y: 0, W: 80, H: 23}
	if got != want {
		t.Fatalf("rect = %+v, want %+v", got, want)
	}
	if len(g.Borders) != 0 {
		t.Fatalf("borders = %v", g.Borders)
	}
}

func TestHorizontalThenVerticalNest(t *testing.T) {
	t.Parallel()
	root := Leaf(0)
	var err error
	root, err = Split(root, 0, 1, SplitHorizontal)
	if err != nil {
		t.Fatal(err)
	}
	root, err = Split(root, 1, 2, SplitVertical)
	if err != nil {
		t.Fatal(err)
	}
	opt := DefaultOptions()
	g, err := Compute(root, 80, 23, opt)
	if err != nil {
		t.Fatal(err)
	}
	if Overlap(g.Leaves) {
		t.Fatalf("overlapping leaves: %+v", g.Leaves)
	}
	left := g.Leaves[0]
	top := g.Leaves[1]
	bot := g.Leaves[2]
	if left.X != 0 || left.Y != 0 || left.H != 23 {
		t.Fatalf("left = %+v", left)
	}
	if top.X != left.W+1 || bot.X != top.X {
		t.Fatalf("right column x: left=%+v top=%+v bot=%+v", left, top, bot)
	}
	if top.Y != 0 || bot.Y != top.H+1 {
		t.Fatalf("stack y: top=%+v bot=%+v", top, bot)
	}
	if left.W+1+top.W != 80 {
		t.Fatalf("widths %d + 1 + %d != 80", left.W, top.W)
	}
	if top.H+1+bot.H != 23 {
		t.Fatalf("heights %d + 1 + %d != 23", top.H, bot.H)
	}
	if len(g.Borders) != 2 {
		t.Fatalf("borders = %d, want 2", len(g.Borders))
	}
	order := Leaves(root)
	if len(order) != 3 || order[0] != 0 || order[1] != 1 || order[2] != 2 {
		t.Fatalf("tree order = %v", order)
	}
}

func TestMinSizeSplitFails(t *testing.T) {
	t.Parallel()
	opt := DefaultOptions()
	small := Rect{W: 4, H: 4} // 2 + 1 + 2 = 5 needed for -h with borders
	if CanSplit(small, SplitHorizontal, opt) {
		t.Fatal("expected horizontal split to fail")
	}
	ok := Rect{W: 5, H: 2}
	if !CanSplit(ok, SplitHorizontal, opt) {
		t.Fatal("5x2 should split horizontally")
	}
	if CanSplit(Rect{W: 2, H: 4}, SplitVertical, opt) {
		t.Fatal("expected vertical split to fail")
	}
}

func TestZoomRestoresRectangles(t *testing.T) {
	t.Parallel()
	root, err := Split(Leaf(0), 0, 1, SplitHorizontal)
	if err != nil {
		t.Fatal(err)
	}
	opt := DefaultOptions()
	before, err := Compute(root, 80, 23, opt)
	if err != nil {
		t.Fatal(err)
	}
	zoomed := ZoomGeom(0, 80, 23)
	if zoomed.Leaves[0] != (Rect{W: 80, H: 23}) {
		t.Fatalf("zoom rect = %+v", zoomed.Leaves[0])
	}
	if _, ok := zoomed.Leaves[1]; ok {
		t.Fatal("inactive pane should be omitted while zoomed")
	}
	after, err := Compute(root, 80, 23, opt)
	if err != nil {
		t.Fatal(err)
	}
	if before.Leaves[0] != after.Leaves[0] || before.Leaves[1] != after.Leaves[1] {
		t.Fatalf("unzoom changed geometry: before %+v after %+v", before.Leaves, after.Leaves)
	}
}

func TestNeighbor2x2(t *testing.T) {
	t.Parallel()
	// %0 | %2
	// %1 | %3
	root, err := Split(Leaf(0), 0, 2, SplitHorizontal)
	if err != nil {
		t.Fatal(err)
	}
	root, err = Split(root, 0, 1, SplitVertical)
	if err != nil {
		t.Fatal(err)
	}
	root, err = Split(root, 2, 3, SplitVertical)
	if err != nil {
		t.Fatal(err)
	}
	g, err := Compute(root, 80, 23, DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		from uint32
		dir  Direction
		want uint32
	}{
		{0, DirRight, 2},
		{0, DirDown, 1},
		{1, DirUp, 0},
		{1, DirRight, 3},
		{2, DirLeft, 0},
		{2, DirDown, 3},
		{3, DirLeft, 1},
		{3, DirUp, 2},
	}
	for _, tc := range cases {
		got, ok := Neighbor(g.Leaves, tc.from, tc.dir)
		if !ok || got != tc.want {
			t.Fatalf("from %d dir %d: got %d ok=%v, want %d", tc.from, tc.dir, got, ok, tc.want)
		}
	}
	if _, ok := Neighbor(g.Leaves, 0, DirLeft); ok {
		t.Fatal("left of %0 should miss")
	}
}

func TestRemoveCollapsesSplit(t *testing.T) {
	t.Parallel()
	root, err := Split(Leaf(0), 0, 1, SplitHorizontal)
	if err != nil {
		t.Fatal(err)
	}
	root = Remove(root, 0)
	if root == nil || !root.Leaf || root.PaneID != 1 {
		t.Fatalf("after remove = %+v", root)
	}
	root = Remove(root, 1)
	if root != nil {
		t.Fatalf("expected empty tree, got %+v", root)
	}
}

func TestContentSizeReservesStatus(t *testing.T) {
	t.Parallel()
	w, h := ContentSize(80, 24)
	if w != 80 || h != 23 {
		t.Fatalf("content = %dx%d, want 80x23", w, h)
	}
}

func TestReservationDefaultBottom(t *testing.T) {
	t.Parallel()
	c := DefaultReservation().Content(80, 24)
	if c != (ContentRect{X: 0, Y: 0, Width: 80, Height: 23}) {
		t.Fatalf("content = %+v", c)
	}
	if DefaultReservation().BarRow(24) != 23 {
		t.Fatalf("bar row = %d", DefaultReservation().BarRow(24))
	}
}

func TestReservationTopAndSides(t *testing.T) {
	t.Parallel()
	top := ReservationFor("top").Content(80, 24)
	if top != (ContentRect{X: 0, Y: 1, Width: 80, Height: 23}) {
		t.Fatalf("top content = %+v", top)
	}
	if ReservationFor("top").BarRow(24) != 0 {
		t.Fatalf("top bar row = %d", ReservationFor("top").BarRow(24))
	}
	side := Reservation{Bottom: 1, Left: 2, Right: 3}.Content(80, 24)
	if side != (ContentRect{X: 2, Y: 0, Width: 75, Height: 23}) {
		t.Fatalf("side content = %+v", side)
	}
	x, y := top.ClampCursor(4, 0, 80, 24)
	if x != 4 || y != 1 {
		t.Fatalf("clamped cursor %d,%d", x, y)
	}
}

func TestReservationForChromeFourPositions(t *testing.T) {
	t.Parallel()
	same := ReservationForChrome(Chrome{StatusPosition: "bottom", WindowsPosition: "bottom", ShowWindows: true})
	if same != (Reservation{Bottom: 1}) {
		t.Fatalf("same-side bottom = %+v", same)
	}
	opp := ReservationForChrome(Chrome{StatusPosition: "bottom", WindowsPosition: "top", ShowWindows: true})
	if opp != (Reservation{Top: 1, Bottom: 1}) {
		t.Fatalf("opposite top = %+v", opp)
	}
	if StatusRow("bottom", 24) != 23 {
		t.Fatalf("status row = %d", StatusRow("bottom", 24))
	}
	if WindowsBarRow("bottom", "top", true, 24) != 0 {
		t.Fatalf("windows bar row = %d", WindowsBarRow("bottom", "top", true, 24))
	}
	left := ReservationForChrome(Chrome{StatusPosition: "top", WindowsPosition: "left", ShowWindows: true, SidebarWidth: 10})
	if left != (Reservation{Top: 1, Left: 10}) {
		t.Fatalf("left sidebar = %+v", left)
	}
	area := left.Content(80, 24)
	if area != (ContentRect{X: 10, Y: 1, Width: 70, Height: 23}) {
		t.Fatalf("left content = %+v", area)
	}
	side := left.SidebarRect(80, 24, "left")
	if side != (ContentRect{X: 0, Y: 1, Width: 10, Height: 23}) {
		t.Fatalf("left sidebar rect = %+v", side)
	}
	right := ReservationForChrome(Chrome{StatusPosition: "bottom", WindowsPosition: "right", ShowWindows: true, SidebarWidth: 8})
	rside := right.SidebarRect(80, 24, "right")
	if rside != (ContentRect{X: 72, Y: 0, Width: 8, Height: 23}) {
		t.Fatalf("right sidebar rect = %+v", rside)
	}
	hidden := ReservationForChrome(Chrome{StatusPosition: "bottom", WindowsPosition: "left", ShowWindows: false, SidebarWidth: 10})
	if hidden != (Reservation{Bottom: 1}) {
		t.Fatalf("hidden list reserved chrome: %+v", hidden)
	}
}

func TestPlaceInOffsetsGeometry(t *testing.T) {
	t.Parallel()
	g, err := Compute(Leaf(0), 80, 23, DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	placed := PlaceIn(g, ContentRect{X: 0, Y: 1, Width: 80, Height: 23})
	if placed.Leaves[0] != (Rect{X: 0, Y: 1, W: 80, H: 23}) {
		t.Fatalf("placed = %+v", placed.Leaves[0])
	}
}

func TestComputeTooSmallWindow(t *testing.T) {
	t.Parallel()
	_, err := Compute(Leaf(0), 1, 1, DefaultOptions())
	if !errors.Is(err, ErrTooSmall) {
		t.Fatalf("err = %v, want ErrTooSmall", err)
	}
}

func TestBordersOffAbut(t *testing.T) {
	t.Parallel()
	root, err := Split(Leaf(0), 0, 1, SplitHorizontal)
	if err != nil {
		t.Fatal(err)
	}
	opt := Options{Borders: false, MinW: MinSize, MinH: MinSize}
	g, err := Compute(root, 80, 23, opt)
	if err != nil {
		t.Fatal(err)
	}
	if g.Leaves[0].W+g.Leaves[1].W != 80 {
		t.Fatalf("widths %d + %d", g.Leaves[0].W, g.Leaves[1].W)
	}
	if len(g.Borders) != 0 {
		t.Fatalf("borders = %v", g.Borders)
	}
}
