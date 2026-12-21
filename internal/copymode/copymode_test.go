package copymode

import (
	"strings"
	"testing"

	"github.com/IMetZach/daifuku"

	"github.com/IMetZach/mochimux/internal/vt"
)

func lineOf(id int64, text string) Line {
	cells := make([]vt.Cell, len(text))
	for i, r := range text {
		cells[i] = vt.Cell{Rune: r, Text: string(r), Width: 1}
	}
	return Line{Cells: cells, ID: id}
}

func doc(n int) []Line {
	lines := make([]Line, n)
	for i := 0; i < n; i++ {
		lines[i] = lineOf(int64(i), strings.Repeat(" ", 0)+pad(i))
	}
	return lines
}

func pad(i int) string {
	return "L" + strings.Repeat("x", 0) + itoa(i)
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b [8]byte
	n := len(b)
	for i > 0 {
		n--
		b[n] = byte('0' + i%10)
		i /= 10
	}
	return string(b[n:])
}

func TestKMovesIntoHistoryAndGReturns(t *testing.T) {
	t.Parallel()
	lines := doc(20)
	st := Enter(lines, 10, 5, 0, 4, 5)
	if !st.AtBottom {
		t.Fatal("enter should sit at the bottom")
	}
	start := topIndex(st, lines)
	if start != 15 {
		t.Fatalf("top = %d, want 15", start)
	}
	// Five k's walk off the live screen into history.
	for i := 0; i < 5; i++ {
		Handle(&st, lines, 10, 5, "k")
	}
	if st.AtBottom {
		t.Fatal("k should have scrolled off the bottom")
	}
	if topIndex(st, lines) >= 15 {
		t.Fatalf("top = %d, still on the live screen", topIndex(st, lines))
	}
	Handle(&st, lines, 10, 5, "G")
	if !st.AtBottom {
		t.Fatal("G should return to the bottom")
	}
	if topIndex(st, lines) != 15 {
		t.Fatalf("top after G = %d", topIndex(st, lines))
	}
	res := Handle(&st, lines, 10, 5, "q")
	if !res.Exit || res.Yanked {
		t.Fatalf("q = %+v", res)
	}
}

func TestEscapeExits(t *testing.T) {
	t.Parallel()
	lines := doc(3)
	st := Enter(lines, 8, 3, 0, 0, 3)
	res := Handle(&st, lines, 8, 3, "Escape")
	if !res.Exit {
		t.Fatal("Escape should leave copy mode")
	}
}

func TestCharYank(t *testing.T) {
	t.Parallel()
	lines := []Line{lineOf(1, "abcdef")}
	st := Enter(lines, 8, 1, 0, 0, 1)
	Handle(&st, lines, 8, 1, "v")
	Handle(&st, lines, 8, 1, "l")
	Handle(&st, lines, 8, 1, "l")
	res := Handle(&st, lines, 8, 1, "y")
	if !res.Yanked || !res.Exit {
		t.Fatalf("yank = %+v", res)
	}
	if res.Yank != "abc" {
		t.Fatalf("yank = %q", res.Yank)
	}
	fr := Render(State{TopID: 1, CX: 2, CY: 0, Width: 8, Height: 1, Sel: SelChar, AnchorID: 1, AnchorX: 0}, lines, 8, 1, 0)
	if fr.Cells[0].Style.Attr&daifuku.Reverse == 0 {
		t.Fatal("selection should be reverse video")
	}
}

func TestYankCurrentLineWithoutSelection(t *testing.T) {
	t.Parallel()
	lines := []Line{lineOf(1, "hello   ")}
	st := Enter(lines, 8, 1, 0, 0, 1)
	res := Handle(&st, lines, 8, 1, "y")
	if res.Yank != "hello\n" {
		t.Fatalf("yank = %q", res.Yank)
	}
}

func TestWrappedYankOmitsNewline(t *testing.T) {
	t.Parallel()
	a := lineOf(1, "abcd")
	a.Wrapped = true
	b := lineOf(2, "ef")
	lines := []Line{a, b}
	st := Enter(lines, 4, 2, 0, 0, 2)
	Handle(&st, lines, 4, 2, "V")
	Handle(&st, lines, 4, 2, "j")
	res := Handle(&st, lines, 4, 2, "y")
	if res.Yank != "abcdef\n" {
		t.Fatalf("yank = %q", res.Yank)
	}
}

func TestWordMotions(t *testing.T) {
	t.Parallel()
	lines := []Line{lineOf(1, "hello world")}
	st := Enter(lines, 16, 1, 0, 0, 1)
	Handle(&st, lines, 16, 1, "w")
	if st.CX != 6 {
		t.Fatalf("w cx = %d, want 6", st.CX)
	}
	Handle(&st, lines, 16, 1, "b")
	if st.CX != 0 {
		t.Fatalf("b cx = %d, want 0", st.CX)
	}
	Handle(&st, lines, 16, 1, "$")
	if st.CX != 10 {
		t.Fatalf("$ cx = %d, want 10", st.CX)
	}
	Handle(&st, lines, 16, 1, "0")
	if st.CX != 0 {
		t.Fatalf("0 cx = %d", st.CX)
	}
}

func TestHalfPage(t *testing.T) {
	t.Parallel()
	lines := doc(20)
	st := Enter(lines, 8, 10, 0, 9, 10)
	Handle(&st, lines, 8, 10, "C-u")
	if topIndex(st, lines) != 5 {
		t.Fatalf("C-u top = %d", topIndex(st, lines))
	}
	Handle(&st, lines, 8, 10, "C-d")
	if !st.AtBottom || topIndex(st, lines) != 10 {
		t.Fatalf("C-d top = %d bottom=%v", topIndex(st, lines), st.AtBottom)
	}
}

func TestStayPutWhenNotAtBottom(t *testing.T) {
	t.Parallel()
	lines := doc(20)
	st := Enter(lines, 8, 5, 0, 4, 5)
	for i := 0; i < 8; i++ {
		Handle(&st, lines, 8, 5, "k")
	}
	if st.AtBottom {
		t.Fatal("expected to be scrolled up")
	}
	top := st.TopID
	// A new line arrives at the bottom; the viewed line keeps its id.
	grown := append(append([]Line{}, lines...), lineOf(100, "new"))
	Clamp(&st, grown)
	if st.AtBottom {
		t.Fatal("new output should not yank the viewport down")
	}
	if st.TopID != top {
		t.Fatalf("top id changed %d -> %d", top, st.TopID)
	}
	st.AtBottom = true
	Clamp(&st, grown)
	if !st.AtBottom {
		t.Fatal("bottom viewport should follow")
	}
}

func TestIndicator(t *testing.T) {
	t.Parallel()
	lines := doc(10)
	st := Enter(lines, 20, 4, 0, 3, 4)
	fr := Render(st, lines, 20, 4, 6)
	got := cellString(fr.Cells[:20])
	if !strings.Contains(got, "copy 0/6") {
		t.Fatalf("indicator = %q", got)
	}
}
func cellString(cells []vt.Cell) string {
	var b strings.Builder
	for _, c := range cells {
		if c.Width == 0 {
			continue
		}
		if c.Rune == 0 {
			b.WriteByte(' ')
			continue
		}
		b.WriteRune(c.Rune)
	}
	return b.String()
}
