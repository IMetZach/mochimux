package render

import (
	"strings"
	"testing"
	"time"

	"github.com/IMetZach/mochimux/internal/config"
	"github.com/IMetZach/mochimux/internal/layout"
	"github.com/IMetZach/mochimux/internal/protocol"
	"github.com/IMetZach/mochimux/internal/status"
	"github.com/IMetZach/mochimux/internal/vt"
)

func TestBorderGlyphsSideBySideAndStacked(t *testing.T) {
	t.Parallel()
	root := layout.Leaf(0)
	var err error
	root, err = layout.Split(root, 0, 1, layout.SplitHorizontal)
	if err != nil {
		t.Fatal(err)
	}
	g, err := layout.Compute(root, 21, 6, layout.DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Borders) != 1 || g.Borders[0].W != 1 {
		t.Fatalf("h-split borders %+v", g.Borders)
	}
	mask := newMask(21, 6)
	MarkBorders(mask, g.Borders)
	x := g.Borders[0].X
	if Glyph(mask, x, 2) != '│' {
		t.Fatalf("vertical glyph %q", Glyph(mask, x, 2))
	}

	root = layout.Leaf(0)
	root, err = layout.Split(root, 0, 1, layout.SplitVertical)
	if err != nil {
		t.Fatal(err)
	}
	g, err = layout.Compute(root, 10, 11, layout.DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Borders) != 1 || g.Borders[0].H != 1 {
		t.Fatalf("v-split borders %+v", g.Borders)
	}
	mask = newMask(10, 11)
	MarkBorders(mask, g.Borders)
	y := g.Borders[0].Y
	if Glyph(mask, 3, y) != '─' {
		t.Fatalf("horizontal glyph %q", Glyph(mask, 3, y))
	}
}

func TestBorderJunctions(t *testing.T) {
	t.Parallel()
	root := layout.Leaf(0)
	var err error
	root, err = layout.Split(root, 0, 1, layout.SplitHorizontal)
	if err != nil {
		t.Fatal(err)
	}
	root, err = layout.Split(root, 1, 2, layout.SplitVertical)
	if err != nil {
		t.Fatal(err)
	}
	g, err := layout.Compute(root, 41, 11, layout.DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	mask := newMask(41, 11)
	MarkBorders(mask, g.Borders)
	foundML, foundTM, foundX := false, false, false
	for y := 0; y < 11; y++ {
		for x := 0; x < 41; x++ {
			if !mask.at(x, y) {
				continue
			}
			switch Glyph(mask, x, y) {
			case '├':
				foundML = true
			case '┬':
				foundTM = true
			case '┼':
				foundX = true
			}
		}
	}
	if !foundML && !foundTM && !foundX {
		t.Fatal("expected a junction glyph at the nested split")
	}
}

func TestBordersOffGrowsContent(t *testing.T) {
	t.Parallel()
	root := layout.Leaf(0)
	var err error
	root, err = layout.Split(root, 0, 1, layout.SplitHorizontal)
	if err != nil {
		t.Fatal(err)
	}
	on, err := layout.Compute(root, 21, 6, layout.Options{Borders: true, MinW: 2, MinH: 2})
	if err != nil {
		t.Fatal(err)
	}
	off, err := layout.Compute(root, 21, 6, layout.Options{Borders: false, MinW: 2, MinH: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(off.Borders) != 0 {
		t.Fatalf("borders still present: %+v", off.Borders)
	}
	if off.Leaves[0].W+off.Leaves[1].W != 21 {
		t.Fatalf("content did not grow: %+v", off.Leaves)
	}
	if on.Leaves[0].W+1+on.Leaves[1].W != 21 {
		t.Fatalf("bordered widths %+v", on.Leaves)
	}
}

func TestCompositorGoldenTwoPanes(t *testing.T) {
	c, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	root := layout.Leaf(0)
	root, err = layout.Split(root, 0, 1, layout.SplitHorizontal)
	if err != nil {
		t.Fatal(err)
	}
	cols, rows := 80, 24
	contentCols, contentRows := layout.ContentSize(cols, rows)
	geom, err := layout.Compute(root, contentCols, contentRows, layout.DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	left := vt.New(geom.Leaves[0].W, geom.Leaves[0].H)
	right := vt.New(geom.Leaves[1].W, geom.Leaves[1].H)
	left.Feed([]byte("LEFT"))
	right.Feed([]byte("RIGHT"))

	now := time.Date(2026, 12, 21, 9, 8, 0, 0, time.Local)
	grid, err := c.Paint(Request{
		Cols:        cols,
		Rows:        rows,
		ContentRows: contentRows,
		Panes: []PaneView{
			{ID: 0, Rect: geom.Leaves[0], Term: left, Active: false},
			{ID: 1, Rect: geom.Leaves[1], Term: right, Active: true},
		},
		Borders: geom.Borders,
		Active:  geom.Leaves[1],
		Cfg:     config.DefaultRender(),
		Status: status.Context{
			Time:              now,
			NotificationCount: 0,
			SessionName:       "0",
			WindowIndex:       0,
			WindowName:        "sh",
			PaneID:            "%1",
		},
		Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	row0 := grid.TextRow(0)
	if !strings.HasPrefix(row0, "LEFT") {
		t.Fatalf("row0 = %q", row0)
	}
	if !strings.Contains(row0, "│") {
		t.Fatalf("missing vertical border in %q", row0)
	}
	if !strings.Contains(row0, "RIGHT") {
		t.Fatalf("right pane missing in %q", row0)
	}
	statusRow := strings.TrimRight(grid.TextRow(rows-1), " ")
	if !strings.Contains(statusRow, "09:08") || !strings.Contains(statusRow, "[0]") {
		t.Fatalf("status = %q", statusRow)
	}
	if !strings.Contains(statusRow, "2026-12-21") || !strings.HasPrefix(strings.TrimLeft(grid.TextRow(rows-1), " "), "0") {
		t.Fatalf("status layout = %q", grid.TextRow(rows-1))
	}
	if !statusRowFullWidth(grid, rows-1) {
		t.Fatal("status bar is not full width")
	}
}

func TestCompositorBordersOff(t *testing.T) {
	c, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	root := layout.Leaf(0)
	root, err = layout.Split(root, 0, 1, layout.SplitHorizontal)
	if err != nil {
		t.Fatal(err)
	}
	cols, rows := 40, 12
	contentCols, contentRows := layout.ContentSize(cols, rows)
	opt := layout.Options{Borders: false, MinW: 2, MinH: 2}
	geom, err := layout.Compute(root, contentCols, contentRows, opt)
	if err != nil {
		t.Fatal(err)
	}
	left := vt.New(geom.Leaves[0].W, geom.Leaves[0].H)
	right := vt.New(geom.Leaves[1].W, geom.Leaves[1].H)
	cfg := config.DefaultRender()
	cfg.PaneBorder = false
	grid, err := c.Paint(Request{
		Cols:        cols,
		Rows:        rows,
		ContentRows: contentRows,
		Panes: []PaneView{
			{ID: 0, Rect: geom.Leaves[0], Term: left, Active: true},
			{ID: 1, Rect: geom.Leaves[1], Term: right},
		},
		Borders: geom.Borders,
		Active:  geom.Leaves[0],
		Cfg:     cfg,
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(grid.TextRow(0), "│") {
		t.Fatalf("border still drawn: %q", grid.TextRow(0))
	}
}

func TestNotificationPanelStaysOnStatusRow(t *testing.T) {
	c, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	root := layout.Leaf(0)
	cols, rows := 80, 24
	contentCols, contentRows := layout.ContentSize(cols, rows)
	geom, err := layout.Compute(root, contentCols, contentRows, layout.DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	term := vt.New(geom.Leaves[0].W, geom.Leaves[0].H)
	term.Feed([]byte("PANECONTENT"))
	now := time.Date(2026, 12, 21, 9, 8, 0, 0, time.Local)
	grid, err := c.Paint(Request{
		Cols:        cols,
		Rows:        rows,
		ContentRows: contentRows,
		Panes: []PaneView{
			{ID: 0, Rect: geom.Leaves[0], Term: term, Active: true},
		},
		Borders: geom.Borders,
		Active:  geom.Leaves[0],
		Cfg:     config.DefaultRender(),
		Status: status.Context{
			Time:              now,
			NotificationCount: 1,
			SessionName:       "0",
		},
		Now:         now,
		NotifyText:  "Build: ok",
		NotifyWidth: 24,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(grid.TextRow(0), "PANECONTENT") {
		t.Fatalf("pane row covered: %q", grid.TextRow(0))
	}
	statusRow := grid.TextRow(rows - 1)
	if !strings.Contains(statusRow, "Build: ok") {
		t.Fatalf("notify region = %q", statusRow)
	}
	if !strings.Contains(statusRow, "[1]") {
		t.Fatalf("count missing: %q", statusRow)
	}
	if strings.Index(statusRow, "Build: ok") < strings.Index(statusRow, "09:08") {
		t.Fatalf("notification is not on the far right: %q", statusRow)
	}
	for y := 0; y < rows-1; y++ {
		if strings.Contains(grid.TextRow(y), "Build: ok") {
			t.Fatalf("notification leaked onto pane row %d: %q", y, grid.TextRow(y))
		}
	}
}

func TestLetterboxStatusOnClientBottom(t *testing.T) {
	t.Parallel()
	session := Grid{Cols: 10, Rows: 4, Cells: make([]protocol.Cell, 40)}
	for i := range session.Cells {
		session.Cells[i] = blankProto()
	}
	now := time.Date(2026, 12, 21, 9, 8, 0, 0, time.Local)
	out := LetterboxStatus(session, 48, 8, StatusBar{
		SessionID: "0",
		Now:       now,
		Hostname:  "testhost",
		Context:   status.Context{Time: now, NotificationCount: 0, SessionName: "0"},
	})
	if out.Cols != 48 || out.Rows != 8 {
		t.Fatalf("size %dx%d", out.Cols, out.Rows)
	}
	if out.At(12, 0).Rune != '·' {
		t.Fatalf("letterbox fill = %+v", out.At(12, 0))
	}
	bottom := out.TextRow(7)
	if !strings.Contains(bottom, "09:08") || !strings.Contains(bottom, "[0]") {
		t.Fatalf("client status = %q", bottom)
	}
	if strings.Contains(out.TextRow(3), "09:08") {
		t.Fatalf("status stayed on session bottom: %q", out.TextRow(3))
	}

	withNotify := LetterboxStatus(session, 40, 8, StatusBar{
		SessionID:  "0",
		Now:        now,
		Hostname:   "testhost",
		NotifyText: "Build: ok",
		Context:    status.Context{Time: now, NotificationCount: 1, SessionName: "0"},
	})
	bottom = withNotify.TextRow(7)
	if !strings.Contains(bottom, "Build: ok") {
		t.Fatalf("letterbox notify = %q", bottom)
	}
	if !strings.Contains(bottom, "[1]") {
		t.Fatalf("letterbox count missing: %q", bottom)
	}
}

func TestCompositorWindowListSingleAndActive(t *testing.T) {
	c, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	now := time.Date(2026, 12, 21, 9, 8, 0, 0, time.Local)
	grid, err := c.Paint(Request{
		Cols:        80,
		Rows:        24,
		ContentRows: 23,
		Cfg:         config.DefaultRender(),
		Status:      status.Context{Time: now, NotificationCount: 0, SessionName: "0"},
		Now:         now,
		Windows:     []status.Window{{Index: 0, Name: "sh", Active: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	row := grid.TextRow(23)
	if !strings.Contains(row, "0:sh*") {
		t.Fatalf("window list = %q", row)
	}
	if !strings.Contains(row, "09:08") || !strings.Contains(row, "[0]") {
		t.Fatalf("status text missing: %q", row)
	}
	if !strings.Contains(row, "2026-12-21") {
		t.Fatalf("date missing: %q", row)
	}
	if !rowHasActiveAttr(grid, 23, "0:sh*") {
		t.Fatal("active window is not highlighted")
	}
}

func TestCompositorWindowListMultipleRenameAndSwitch(t *testing.T) {
	c, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	now := time.Date(2026, 12, 21, 9, 8, 0, 0, time.Local)
	paint := func(windows []status.Window) Grid {
		t.Helper()
		grid, err := c.Paint(Request{
			Cols:        80,
			Rows:        24,
			ContentRows: 23,
			Cfg:         config.DefaultRender(),
			Status:      status.Context{Time: now, NotificationCount: 0},
			Now:         now,
			Hostname:    "sjc22-be106-1ae9105f-8bcc-4a6f-a6ab-74794a8747e9-6E",
			Windows:     windows,
		})
		if err != nil {
			t.Fatal(err)
		}
		return grid
	}

	grid := paint([]status.Window{
		{Index: 0, Name: "sh", Active: true},
		{Index: 1, Name: "vim"},
	})
	row := grid.TextRow(23)
	if !strings.Contains(row, "0:sh*") || !strings.Contains(row, "1:vim") {
		t.Fatalf("multi list = %q", row)
	}

	grid = paint([]status.Window{
		{Index: 0, Name: "logs", Last: true},
		{Index: 1, Name: "vim", Active: true},
	})
	row = grid.TextRow(23)
	if !strings.Contains(row, "0:logs-") || !strings.Contains(row, "1:vim*") {
		t.Fatalf("after rename/switch = %q", row)
	}
	if strings.Contains(row, "0:sh") {
		t.Fatalf("old name remained: %q", row)
	}
	if !rowHasActiveAttr(grid, 23, "1:vim*") {
		t.Fatal("switched window is not highlighted")
	}
}

func TestCompositorWindowListNarrowWidth(t *testing.T) {
	c, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	windows := make([]status.Window, 10)
	for i := range windows {
		windows[i] = status.Window{Index: i, Name: "longname"}
	}
	windows[6].Active = true
	now := time.Date(2026, 12, 21, 9, 8, 0, 0, time.Local)
	grid, err := c.Paint(Request{
		Cols:        32,
		Rows:        8,
		ContentRows: 7,
		Cfg:         config.DefaultRender(),
		Status:      status.Context{Time: now, NotificationCount: 0},
		Now:         now,
		Windows:     windows,
	})
	if err != nil {
		t.Fatal(err)
	}
	row := grid.TextRow(7)
	if len([]rune(row)) != 32 {
		t.Fatalf("status row width %d: %q", len([]rune(row)), row)
	}
	if !strings.Contains(row, "6:longname*") && !strings.Contains(row, "6:") {
		t.Fatalf("active window missing on narrow row: %q", row)
	}
	if !strings.Contains(row, "[0]") {
		t.Fatalf("status text missing: %q", row)
	}
}

func TestCompositorWindowListWithNotification(t *testing.T) {
	c, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	now := time.Date(2026, 12, 21, 9, 8, 0, 0, time.Local)
	grid, err := c.Paint(Request{
		Cols:        80,
		Rows:        24,
		ContentRows: 23,
		Cfg:         config.DefaultRender(),
		Status:      status.Context{Time: now, NotificationCount: 1},
		Now:         now,
		Hostname:    "sjc22-be106-1ae9105f-8bcc-4a6f-a6ab-74794a8747e9-6E",
		NotifyText:  "Build: ok",
		NotifyWidth: 24,
		Windows: []status.Window{
			{Index: 0, Name: "sh", Active: true},
			{Index: 1, Name: "vim"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	row := grid.TextRow(23)
	if !strings.Contains(row, "Build: ok") {
		t.Fatalf("notify region = %q", row)
	}
	if !strings.Contains(row, "0:sh*") || !strings.Contains(row, "1:vim") {
		t.Fatalf("window list missing beside notify: %q", row)
	}
	if !strings.Contains(row, "[1]") {
		t.Fatalf("count missing: %q", row)
	}
	if strings.Index(row, "Build: ok") < strings.Index(row, "0:sh*") {
		t.Fatalf("notification is not on the far right: %q", row)
	}
}

func TestLetterboxWindowListOnClientBottom(t *testing.T) {
	t.Parallel()
	session := Grid{Cols: 10, Rows: 4, Cells: make([]protocol.Cell, 40)}
	for i := range session.Cells {
		session.Cells[i] = blankProto()
	}
	now := time.Date(2026, 12, 21, 9, 8, 0, 0, time.Local)
	out := LetterboxStatus(session, 72, 8, StatusBar{
		SessionID:   "0",
		Now:         now,
		Hostname:    "testhost",
		Windows:     []status.Window{{Index: 0, Name: "sh", Active: true}, {Index: 1, Name: "vim"}},
		ShowWindows: true,
		Context:     status.Context{Time: now, NotificationCount: 0, SessionName: "0"},
	})
	bottom := out.TextRow(7)
	if !strings.Contains(bottom, "0:sh*") || !strings.Contains(bottom, "1:vim") {
		t.Fatalf("letterbox windows = %q", bottom)
	}
	if !strings.Contains(bottom, "09:08") || !strings.Contains(bottom, "[0]") {
		t.Fatalf("letterbox status = %q", bottom)
	}
	if strings.Contains(out.TextRow(3), "0:sh") {
		t.Fatalf("window list stayed on session bottom: %q", out.TextRow(3))
	}

	withNotify := LetterboxStatus(session, 56, 8, StatusBar{
		SessionID:   "0",
		Now:         now,
		Hostname:    "testhost",
		NotifyText:  "Build: ok",
		Windows:     []status.Window{{Index: 0, Name: "sh", Active: true}},
		ShowWindows: true,
		Context:     status.Context{Time: now, NotificationCount: 1, SessionName: "0"},
	})
	bottom = withNotify.TextRow(7)
	if !strings.Contains(bottom, "Build: ok") {
		t.Fatalf("letterbox notify = %q", bottom)
	}
	if !strings.Contains(bottom, "0:sh*") {
		t.Fatalf("letterbox windows with notify = %q", bottom)
	}
	if !strings.Contains(bottom, "[1]") {
		t.Fatalf("letterbox count missing: %q", bottom)
	}
}

func rowHasActiveAttr(g Grid, y int, label string) bool {
	row := g.TextRow(y)
	idx := strings.Index(row, label)
	if idx < 0 {
		return false
	}
	col := 0
	seen := 0
	for x := 0; x < g.Cols && seen < idx; x++ {
		c := g.At(x, y)
		if c.Width == 0 {
			continue
		}
		r := c.Rune
		if r == 0 {
			r = ' '
		}
		seen += len(string(r))
		col = x
	}
	_ = col
	// Walk again to the first cell of the label.
	seen = 0
	for x := 0; x < g.Cols; x++ {
		c := g.At(x, y)
		if c.Width == 0 {
			continue
		}
		r := c.Rune
		if r == 0 {
			r = ' '
		}
		if seen == idx {
			bar := g.At(0, y)
			return c.BG != bar.BG || (c.Attr&(1<<0) != 0 && c.BG.R+c.BG.G+c.BG.B != bar.BG.R+bar.BG.G+bar.BG.B)
		}
		seen += len(string(r))
	}
	return false
}

func rowHasAccent(g Grid, y int, label, theme string) bool {
	row := g.TextRow(y)
	idx := strings.Index(row, label)
	if idx < 0 {
		return false
	}
	want := status.LookupPalette(theme).ActiveBG
	seen := 0
	for x := 0; x < g.Cols; x++ {
		c := g.At(x, y)
		if c.Width == 0 {
			continue
		}
		r := c.Rune
		if r == 0 {
			r = ' '
		}
		if seen == idx {
			return c.BG.R == want.R && c.BG.G == want.G && c.BG.B == want.B
		}
		seen += len(string(r))
	}
	return false
}

func statusRowFullWidth(g Grid, y int) bool {
	if y < 0 || y >= g.Rows || g.Cols < 1 {
		return false
	}
	bg := g.At(0, y).BG
	if bg.Kind == 0 {
		return false
	}
	for x := 0; x < g.Cols; x++ {
		c := g.At(x, y)
		if c.Width == 0 {
			continue
		}
		if c.BG != bg && c.BG.R == bg.R && c.BG.G == bg.G && c.BG.B == bg.B {
			continue
		}
		if c.BG.R == 0 && c.BG.G == 0 && c.BG.B == 0 && c.BG.Kind == 0 {
			return false
		}
	}
	return true
}

func TestStatusPositionTopAndBottom(t *testing.T) {
	c, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	now := time.Date(2026, 12, 21, 9, 8, 0, 0, time.Local)
	paint := func(pos string) Grid {
		t.Helper()
		cfg := config.DefaultRender()
		cfg.StatusPosition = pos
		area := layout.ReservationFor(pos).Content(40, 8)
		term := vt.New(area.Width, area.Height)
		term.Feed([]byte("PANE"))
		grid, err := c.Paint(Request{
			Cols:        40,
			Rows:        8,
			ContentRows: area.Height,
			Content:     area.Rect(),
			Panes: []PaneView{{
				ID:     0,
				Rect:   layout.PlaceIn(layout.ZoomGeom(0, area.Width, area.Height), area).Leaves[0],
				Term:   term,
				Active: true,
			}},
			Cfg:      cfg,
			Status:   status.Context{Time: now, NotificationCount: 0, SessionName: "work"},
			Now:      now,
			Hostname: "testhost",
			Windows:  []status.Window{{Index: 0, Name: "sh", Active: true}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return grid
	}

	bottom := paint("bottom")
	if !strings.Contains(bottom.TextRow(0), "PANE") {
		t.Fatalf("bottom pane row = %q", bottom.TextRow(0))
	}
	if strings.Contains(bottom.TextRow(0), "2026-12-21") {
		t.Fatalf("status leaked onto content: %q", bottom.TextRow(0))
	}
	if !strings.Contains(bottom.TextRow(7), "work") || !strings.Contains(bottom.TextRow(7), "2026-12-21") {
		t.Fatalf("bottom status = %q", bottom.TextRow(7))
	}

	top := paint("top")
	if !strings.Contains(top.TextRow(0), "work") || !strings.Contains(top.TextRow(0), "09:08") {
		t.Fatalf("top status = %q", top.TextRow(0))
	}
	if !strings.Contains(top.TextRow(1), "PANE") {
		t.Fatalf("top pane row = %q", top.TextRow(1))
	}
	if strings.Contains(top.TextRow(7), "2026-12-21") {
		t.Fatalf("top status stayed on bottom: %q", top.TextRow(7))
	}
	if top.CursorOn && top.CursorY < 1 {
		t.Fatalf("top cursor on status row: %d", top.CursorY)
	}

	notifyTop := func() Grid {
		cfg := config.DefaultRender()
		cfg.StatusPosition = "top"
		area := layout.ReservationFor("top").Content(80, 8)
		grid, err := c.Paint(Request{
			Cols:        80,
			Rows:        8,
			ContentRows: area.Height,
			Content:     area.Rect(),
			Cfg:         cfg,
			Status:      status.Context{Time: now, NotificationCount: 1, SessionName: "work"},
			Now:         now,
			Hostname:    "testhost",
			NotifyText:  "Build: ok",
			Windows:     []status.Window{{Index: 0, Name: "sh", Active: true}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return grid
	}()
	if !strings.Contains(notifyTop.TextRow(0), "Build: ok") {
		t.Fatalf("top notification missing: %q", notifyTop.TextRow(0))
	}
	if strings.Contains(notifyTop.TextRow(7), "Build: ok") {
		t.Fatalf("top notification stayed on bottom: %q", notifyTop.TextRow(7))
	}
}

func TestThemedStatusBarLayout(t *testing.T) {
	c, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	now := time.Date(2026, 12, 21, 9, 8, 0, 0, time.Local)
	cfg := config.DefaultRender()
	grid, err := c.Paint(Request{
		Cols:        80,
		Rows:        24,
		ContentRows: 23,
		Cfg:         cfg,
		Status:      status.Context{Time: now, NotificationCount: 2, SessionName: "alpha"},
		Now:         now,
		Hostname:    "testhost",
		NotifyText:  "Build: ok",
		Windows: []status.Window{
			{Index: 0, Name: "sh", Active: true},
			{Index: 1, Name: "vim"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	row := grid.TextRow(23)
	for _, want := range []string{"alpha", "0:sh*", "1:vim", "2026-12-21", "09:08", "testhost", "Build: ok", "[2]"} {
		if !strings.Contains(row, want) {
			t.Fatalf("missing %q in %q", want, row)
		}
	}
	if strings.Contains(row, "tokyo-night") {
		t.Fatalf("theme name displayed: %q", row)
	}
	if strings.Index(row, "alpha") != 0 {
		t.Fatalf("session ID is not at the left: %q", row)
	}
	if strings.Index(row, "Build: ok") < strings.Index(row, "testhost") {
		t.Fatalf("notifications are not on the far right: %q", row)
	}
	if !statusRowFullWidth(grid, 23) {
		t.Fatal("themed status bar is not full width")
	}
	if !rowHasActiveAttr(grid, 23, "0:sh*") {
		t.Fatal("active window missing distinct highlight")
	}
	if !rowHasAccent(grid, 23, "0:sh*", cfg.Theme) {
		t.Fatal("active window is not using the theme accent")
	}
}

func TestPaneBorderStyleNoneOmitsGlyphs(t *testing.T) {
	c, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	root := layout.Leaf(0)
	root, err = layout.Split(root, 0, 1, layout.SplitHorizontal)
	if err != nil {
		t.Fatal(err)
	}
	cols, rows := 21, 6
	contentCols, contentRows := layout.ContentSize(cols, rows)
	opt := layout.Options{Borders: false, MinW: 2, MinH: 2}
	geom, err := layout.Compute(root, contentCols, contentRows, opt)
	if err != nil {
		t.Fatal(err)
	}
	if geom.Leaves[0].W+geom.Leaves[1].W != contentCols {
		t.Fatalf("none style did not grow content: %+v", geom.Leaves)
	}
	left := vt.New(geom.Leaves[0].W, geom.Leaves[0].H)
	right := vt.New(geom.Leaves[1].W, geom.Leaves[1].H)
	left.Feed([]byte("LEFT"))
	right.Feed([]byte("RIGHT"))
	cfg := config.DefaultRender()
	cfg.PaneBorderStyle = "none"
	grid, err := c.Paint(Request{
		Cols:        cols,
		Rows:        rows,
		ContentRows: contentRows,
		Panes: []PaneView{
			{ID: 0, Rect: geom.Leaves[0], Term: left, Active: true},
			{ID: 1, Rect: geom.Leaves[1], Term: right},
		},
		Borders: geom.Borders,
		Active:  geom.Leaves[0],
		Cfg:     cfg,
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(grid.TextRow(0), "│") {
		t.Fatalf("border glyph still drawn: %q", grid.TextRow(0))
	}
	if !strings.Contains(grid.TextRow(0), "LEFT") || !strings.Contains(grid.TextRow(0), "RIGHT") {
		t.Fatalf("panes missing after none borders: %q", grid.TextRow(0))
	}
}

func TestPaintOverrideDrawsCopyViewport(t *testing.T) {
	c, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	term := vt.New(10, 4)
	term.Feed([]byte("LIVE"))
	cells := make([]vt.Cell, 10*4)
	for i := range cells {
		cells[i] = vt.Cell{Rune: ' ', Text: " ", Width: 1}
	}
	cells[0] = vt.Cell{Rune: 'Q', Text: "Q", Width: 1}
	grid, err := c.Paint(Request{
		Cols:        10,
		Rows:        5,
		ContentRows: 4,
		Panes: []PaneView{{
			ID:         1,
			Rect:       layout.Rect{W: 10, H: 4},
			Term:       term,
			Active:     true,
			Override:   cells,
			OverrideW:  10,
			CopyCursor: true,
			CopyX:      0,
			CopyY:      0,
		}},
		Cfg: config.DefaultRender(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(grid.TextRow(0), "Q") {
		t.Fatalf("override row = %q", grid.TextRow(0))
	}
	if strings.Contains(grid.TextRow(0), "LIVE") {
		t.Fatalf("live screen leaked into copy viewport: %q", grid.TextRow(0))
	}
	if !grid.CursorOn || grid.CursorX != 0 || grid.CursorY != 0 {
		t.Fatalf("copy cursor %d,%d on=%v", grid.CursorX, grid.CursorY, grid.CursorOn)
	}
}

func TestWindowListFourPositions(t *testing.T) {
	c, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	now := time.Date(2026, 12, 21, 9, 8, 0, 0, time.Local)
	windows := []status.Window{
		{Index: 0, Name: "sh", Active: true},
		{Index: 1, Name: "vim"},
	}
	paint := func(statusPos, windowsPos string) Grid {
		t.Helper()
		cfg := config.DefaultRender()
		cfg.StatusPosition = statusPos
		cfg.StatusWindowsPosition = windowsPos
		ctx := status.Context{Time: now, SessionName: "work", Windows: windows}
		side := 0
		if windowsPos == "left" || windowsPos == "right" {
			side = status.SidebarWidth(windows, ctx, cfg.StatusWindowFormat, cfg.StatusWindowCurrentFormat, cfg.StatusWindowsMaxWidth, 40)
		}
		res := layout.ReservationForChrome(layout.Chrome{
			StatusPosition:  statusPos,
			WindowsPosition: windowsPos,
			ShowWindows:     true,
			SidebarWidth:    side,
		})
		area := res.Content(40, 10)
		term := vt.New(area.Width, area.Height)
		term.Feed([]byte("PANE"))
		grid, err := c.Paint(Request{
			Cols:        40,
			Rows:        10,
			ContentRows: area.Height,
			Content:     area.Rect(),
			Panes: []PaneView{{
				ID:     0,
				Rect:   layout.PlaceIn(layout.ZoomGeom(0, area.Width, area.Height), area).Leaves[0],
				Term:   term,
				Active: true,
			}},
			Cfg:      cfg,
			Status:   ctx,
			Now:      now,
			Hostname: "testhost",
			Windows:  windows,
		})
		if err != nil {
			t.Fatal(err)
		}
		return grid
	}

	bottom := paint("bottom", "bottom")
	if !strings.Contains(bottom.TextRow(9), "0:sh*") || !strings.Contains(bottom.TextRow(9), "work") {
		t.Fatalf("bottom same-side status = %q", bottom.TextRow(9))
	}
	if strings.Contains(bottom.TextRow(0), "0:sh") {
		t.Fatalf("bottom list leaked onto content: %q", bottom.TextRow(0))
	}

	top := paint("top", "top")
	if !strings.Contains(top.TextRow(0), "0:sh*") || !strings.Contains(top.TextRow(0), "work") {
		t.Fatalf("top same-side status = %q", top.TextRow(0))
	}

	opp := paint("bottom", "top")
	if !strings.Contains(opp.TextRow(0), "0:sh*") || !strings.Contains(opp.TextRow(0), "1:vim") {
		t.Fatalf("opposite window bar = %q", opp.TextRow(0))
	}
	if strings.Contains(opp.TextRow(9), "0:sh") || strings.Contains(opp.TextRow(9), "1:vim") {
		t.Fatalf("status middle should be blank when list is docked away: %q", opp.TextRow(9))
	}
	if !strings.Contains(opp.TextRow(9), "work") || !strings.Contains(opp.TextRow(9), "2026-12-21") {
		t.Fatalf("status bar missing metadata: %q", opp.TextRow(9))
	}
	if !statusRowFullWidth(opp, 0) || !statusRowFullWidth(opp, 9) {
		t.Fatal("opposite window bar or status bar is not full width")
	}
	if !rowHasActiveAttr(opp, 0, "0:sh*") {
		t.Fatal("opposite bar missing active highlight")
	}

	left := paint("bottom", "left")
	if strings.Contains(left.TextRow(9), "0:sh") {
		t.Fatalf("left sidebar left status middle filled: %q", left.TextRow(9))
	}
	if !strings.Contains(left.TextRow(0), "0:sh*") {
		t.Fatalf("left sidebar row = %q", left.TextRow(0))
	}
	if strings.Contains(left.TextRow(9), "│") {
		t.Fatalf("sidebar ate the status row: %q", left.TextRow(9))
	}
	if left.CursorOn && left.CursorX < 1 {
		t.Fatalf("cursor not clamped past left sidebar: %d", left.CursorX)
	}
	if !statusRowFullWidth(left, 9) {
		t.Fatal("status bar is not full width with a left sidebar")
	}

	right := paint("top", "right")
	if strings.Contains(right.TextRow(0), "1:vim") {
		t.Fatalf("right sidebar left status middle filled: %q", right.TextRow(0))
	}
	found := false
	for y := 1; y < 10; y++ {
		if strings.Contains(right.TextRow(y), "0:sh*") {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("right sidebar missing window list")
	}
	if !statusRowFullWidth(right, 0) {
		t.Fatal("top status bar is not full width with a right sidebar")
	}
}

func TestWindowListHiddenReservesNothing(t *testing.T) {
	c, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	now := time.Date(2026, 12, 21, 9, 8, 0, 0, time.Local)
	cfg := config.DefaultRender()
	cfg.StatusWindows = false
	cfg.StatusWindowsPosition = "left"
	area := layout.ReservationFor("bottom").Content(40, 8)
	term := vt.New(area.Width, area.Height)
	term.Feed([]byte("PANE"))
	grid, err := c.Paint(Request{
		Cols:        40,
		Rows:        8,
		ContentRows: area.Height,
		Content:     area.Rect(),
		Panes: []PaneView{{
			ID:     0,
			Rect:   layout.PlaceIn(layout.ZoomGeom(0, area.Width, area.Height), area).Leaves[0],
			Term:   term,
			Active: true,
		}},
		Cfg:      cfg,
		Status:   status.Context{Time: now, SessionName: "work"},
		Now:      now,
		Hostname: "testhost",
		Windows:  []status.Window{{Index: 0, Name: "sh", Active: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(grid.TextRow(7), "0:sh") {
		t.Fatalf("hidden list still drawn: %q", grid.TextRow(7))
	}
	for y := 0; y < grid.Rows; y++ {
		if strings.Contains(grid.TextRow(y), "│") {
			t.Fatalf("hidden sidebar still reserved: %q", grid.TextRow(y))
		}
	}
	if !strings.Contains(grid.TextRow(0), "PANE") {
		t.Fatalf("pane missing: %q", grid.TextRow(0))
	}
}

func TestLetterboxOppositeWindowBar(t *testing.T) {
	t.Parallel()
	session := Grid{Cols: 20, Rows: 6, Cells: make([]protocol.Cell, 120)}
	for i := range session.Cells {
		session.Cells[i] = blankProto()
	}
	now := time.Date(2026, 12, 21, 9, 8, 0, 0, time.Local)
	out := LetterboxStatus(session, 40, 8, StatusBar{
		SessionID:       "0",
		Now:             now,
		Hostname:        "testhost",
		Windows:         []status.Window{{Index: 0, Name: "sh", Active: true}},
		ShowWindows:     true,
		Position:        "bottom",
		WindowsPosition: "top",
		Context:         status.Context{Time: now, SessionName: "0"},
	})
	if !strings.Contains(out.TextRow(0), "0:sh*") {
		t.Fatalf("letterbox window bar = %q", out.TextRow(0))
	}
	if strings.Contains(out.TextRow(7), "0:sh") {
		t.Fatalf("letterbox status middle = %q", out.TextRow(7))
	}
	if !strings.Contains(out.TextRow(7), "[0]") {
		t.Fatalf("letterbox status = %q", out.TextRow(7))
	}
}
