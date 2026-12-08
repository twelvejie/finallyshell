package app

import (
	"fmt"
	"os"
	"slices"
	"testing"

	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// dragApp is an app with sessions named names in its first window, the
// first selected, its content placed on the screen at (100, 100) unless
// unplaced, as on Wayland.
func dragApp(t *testing.T, placed bool, names ...string) (*App, *fakePlatform, *ui.Tester) {
	t.Helper()
	a, p := testApp(t)
	t.Cleanup(a.CloseAll)
	for i, name := range names {
		demoSession(a, name, fmt.Sprintf("10.0.0.%d", i+1))
	}
	a.active = 0
	if placed {
		p.place(WindowMain, ui.Rect{X: 100, Y: 100, W: 1280, H: 820})
	}
	tt := ui.NewTester(a.View, 1280, 820)
	p.tt = tt
	tt.Frame()
	return a, p, tt
}

// startDrag presses the row of name and moves the pointer far enough to
// drag it, then to (x, y), a frame at each step.
func startDrag(t *testing.T, tt *ui.Tester, name string, x, y float32) {
	t.Helper()
	x0, y0 := rowCenter(t, tt, name)
	tt.Press(x0, y0)
	tt.Move(x0, y0+8)
	tt.Frame()
	tt.Move((x0+x)/2, (y0+y)/2)
	tt.Frame()
	tt.Move(x, y)
	tt.Frame()
}

// dragRowTo drags the row of name and lets it go at (x, y), with the
// frames after that the list takes it or the miss is told and handled.
func dragRowTo(t *testing.T, tt *ui.Tester, name string, x, y float32) {
	t.Helper()
	startDrag(t, tt, name, x, y)
	tt.Release(x, y)
	for range 3 {
		tt.Frame()
	}
}

// A row let go outside the window, over no other, moves to a new main
// window opened where it was let go, its content's corner near the
// pointer; the first window selects the neighbor.
func TestDragSessionOutOpensWindow(t *testing.T) {
	a, p, tt := dragApp(t, true, "web-1", "db-1", "cache-1")
	first := a.wins[0]
	_, y := rowCenter(t, tt, "db-1")
	dragRowTo(t, tt, "db-1", -300, y)
	if len(a.wins) != 2 {
		t.Fatalf("%d windows", len(a.wins))
	}
	second := a.wins[1]
	if got := rowsOf(second); !slices.Equal(got, []string{"db-1"}) {
		t.Fatalf("new window's rows %q", got)
	}
	if got := rowsOf(first); !slices.Equal(got, []string{"web-1", "cache-1"}) || selectedIn(first).label() != "web-1" {
		t.Fatalf("first window's rows %q, selected %v", got, selectedIn(first))
	}
	spec := p.windows[second.kind].spec
	want := ui.Point{X: 100 - 300 - dropInset, Y: 100 + y - dropInset}
	if spec.At == nil || *spec.At != want || spec.Cascade {
		t.Errorf("opened at %v, cascade %v; want %v", spec.At, spec.Cascade, want)
	}
	if !slices.Contains(p.focused, second.kind) {
		t.Errorf("focused %v", p.focused)
	}
}

// A row let go over another main window joins its list at the end,
// selected; the windows are asked front to back, and the one in front
// takes it. Let go on its own window's title bar, it stays.
func TestDragSessionIntoWindow(t *testing.T) {
	a, p, tt := dragApp(t, true, "web-1", "db-1", "cache-1")
	first := a.wins[0]
	var back, front *mainWin
	a.in(first, func() {
		back = a.openMainWindow(first)
		front = a.openMainWindow(first)
	})
	a.in(back, func() {
		demoSession(a, "x-1", "10.0.1.1")
		a.active = 0
	})
	a.in(front, a.NewTab)
	// Both to the right of the first window, overlapping; the front one
	// placed last. The first comes in front again as it is clicked.
	p.place(back.kind, ui.Rect{X: 1500, Y: 100, W: 1000, H: 700})
	p.place(front.kind, ui.Rect{X: 1700, Y: 200, W: 1000, H: 700})
	p.place(WindowMain, ui.Rect{X: 100, Y: 100, W: 1280, H: 820})
	tt.Frame()

	// The title bar of its own window: nothing moves.
	x, _ := rowCenter(t, tt, "db-1")
	dragRowTo(t, tt, "db-1", x, -10)
	if len(a.wins) != 3 || len(first.sessions) != 3 {
		t.Fatalf("let go on its title bar: %d windows, rows %q", len(a.wins), rowsOf(first))
	}

	// Over both other windows: the front one takes it.
	dragRowTo(t, tt, "db-1", 1700-100+50, 300-100)
	if got := rowsOf(front); len(got) != 2 || got[1] != "db-1" || front.active != 1 {
		t.Fatalf("front window's rows %q, active %d", got, front.active)
	}
	if got := rowsOf(first); !slices.Equal(got, []string{"web-1", "cache-1"}) {
		t.Fatalf("first window's rows %q", got)
	}
	if len(back.sessions) != 1 || len(a.wins) != 3 {
		t.Fatalf("back window's rows %q, %d windows", rowsOf(back), len(a.wins))
	}
	// Over the back window alone.
	dragRowTo(t, tt, "cache-1", 1500-100+50, 150-100)
	if got := rowsOf(back); len(got) != 2 || got[1] != "cache-1" {
		t.Fatalf("back window's rows %q", got)
	}
}

// The only session of a window after the first, let go over no window,
// stays there; let go over the first window, it joins it and its window
// closes.
func TestDragOnlySessionOfWindow(t *testing.T) {
	a, p, _ := dragApp(t, true, "web-1", "db-1")
	first := a.wins[0]
	a.moveToWindow(a.sessions[1], nil)
	second := a.wins[1]
	p.place(second.kind, ui.Rect{X: 1500, Y: 100, W: 1280, H: 820})
	two := p.show(t, second.kind)
	two.SetScale(1)
	two.Frame()

	_, y := rowCenter(t, two, "db-1")
	dragRowTo(t, two, "db-1", 1400, y)
	if len(a.wins) != 2 || len(second.sessions) != 1 {
		t.Fatalf("let go over nothing: %d windows, rows %q", len(a.wins), rowsOf(second))
	}
	dragRowTo(t, two, "db-1", -800, y)
	if got := rowsOf(first); !slices.Equal(got, []string{"web-1", "db-1"}) {
		t.Fatalf("first window's rows %q", got)
	}
	if len(a.wins) != 1 || a.windowOpen(second.kind) {
		t.Errorf("the emptied window is still open: %d windows", len(a.wins))
	}
}

// Where the system does not tell where windows are (Wayland), a row let
// go outside the window makes a new one, which the system places; let go
// inside the window off the list, it stays.
func TestDragSessionOutUnplaced(t *testing.T) {
	a, p, tt := dragApp(t, false, "web-1", "db-1")
	dragRowTo(t, tt, "db-1", 800, 300)
	if len(a.wins) != 1 || len(a.sessions) != 2 {
		t.Fatalf("let go in the window: %d windows, rows %q", len(a.wins), rowsOf(a.wins[0]))
	}
	_, y := rowCenter(t, tt, "db-1")
	dragRowTo(t, tt, "db-1", 1400, y)
	if len(a.wins) != 2 || !slices.Equal(rowsOf(a.wins[1]), []string{"db-1"}) {
		t.Fatalf("%d windows", len(a.wins))
	}
	if spec := p.windows[a.wins[1].kind].spec; spec.At != nil || !spec.Cascade {
		t.Errorf("at %v, cascade %v", spec.At, spec.Cascade)
	}
}

// A row let go inside its window but off the list moves nothing, nor does
// one given up with Escape, nor a new tab let go outside the window,
// which never leaves it; and a press in the field of the row being
// renamed drags nothing.
func TestDragSessionMovesNothing(t *testing.T) {
	a, _, tt := dragApp(t, true, "web-1", "db-1")
	a.NewTab()
	a.active = 0
	tt.Frame()
	want := []string{"web-1", "db-1", locales.NewTab()}
	check := func(what string) {
		t.Helper()
		if got := rowsOf(a.wins[0]); len(a.wins) != 1 || !slices.Equal(got, want) {
			t.Fatalf("%s: %d windows, rows %q", what, len(a.wins), got)
		}
	}

	dragRowTo(t, tt, "db-1", 800, 300) // over the terminal
	check("let go off the list")

	_, y := rowCenter(t, tt, "web-1")
	startDrag(t, tt, "db-1", -300, y)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Release(-300, y)
	for range 3 {
		tt.Frame()
	}
	check("Escape")

	dragRowTo(t, tt, locales.NotConnected(), -300, y)
	check("a new tab let go outside")

	a.startRename(a.sessions[1])
	tt.Frame()
	field, ok := tt.Find(locales.Rename())
	if !ok {
		t.Fatal("no field")
	}
	tt.Press(field.X+4, field.Y+field.H/2)
	for _, x := range []float32{field.X + 20, 0, -300} {
		tt.Move(x, field.Y+field.H/2)
		tt.Frame()
	}
	tt.Release(-300, field.Y+field.H/2)
	for range 3 {
		tt.Frame()
	}
	check("a press in the renaming field")
}

// Rows reorder by dragging as with the list's own reordering: the line
// shows where the row goes, a session takes its panel row along, a row
// goes to the end, a new tab reorders too, and a click still selects a
// row.
func TestDragSessionReorders(t *testing.T) {
	a, p, tt := dragApp(t, true, "web-1", "db-1", "cache-1")
	panel, _ := panelWin(t, a, p, a.sessions[0], tabFiles)
	a.NewTab()
	a.active = 0
	tt.Frame()
	if got := rowsOf(a.wins[0]); !slices.Equal(got, []string{"web-1", "web-1 | Files", "db-1", "cache-1", locales.NewTab()}) {
		t.Fatalf("rows %q", got)
	}

	// Over the lower half of cache-1: the line is below it, before the
	// new tab.
	x, y := rowCenter(t, tt, "cache-1")
	startDrag(t, tt, "web-1", x, y+6)
	if a.listDrop.to != 4 {
		t.Errorf("the line is before row %d, want 4", a.listDrop.to)
	}
	tt.Release(x, y+6)
	tt.Frame()
	if got := rowsOf(a.wins[0]); !slices.Equal(got, []string{"db-1", "cache-1", "web-1", "web-1 | Files", locales.NewTab()}) {
		t.Fatalf("after the drop: rows %q", got)
	}
	if a.current().label() != "web-1" || a.listDrop.to != -1 || panel == nil {
		t.Errorf("selected %v, line %d", a.current(), a.listDrop.to)
	}

	// To the end, below the last row.
	_, y = rowCenter(t, tt, locales.NotConnected())
	dragRowTo(t, tt, "db-1", x, y+60)
	if got := rowsOf(a.wins[0]); !slices.Equal(got, []string{"cache-1", "web-1", "web-1 | Files", locales.NewTab(), "db-1"}) {
		t.Fatalf("to the end: rows %q", got)
	}

	// The new tab reorders, to the top.
	_, y = rowCenter(t, tt, "cache-1")
	dragRowTo(t, tt, locales.NotConnected(), x, y-10)
	if got := rowsOf(a.wins[0]); !slices.Equal(got, []string{locales.NewTab(), "cache-1", "web-1", "web-1 | Files", "db-1"}) {
		t.Fatalf("the new tab: rows %q", got)
	}

	// A click selects; a double click on a closed session reconnects it,
	// asking its password first.
	tt.ClickAt(rowCenter(t, tt, "cache-1"))
	tt.Frame()
	if a.current().label() != "cache-1" {
		t.Fatalf("the click selected %s", a.current().label())
	}
	db := a.sessions[4]
	db.status = statusClosed
	tt.Frame()
	dx, dy := rowCenter(t, tt, "db-1")
	tt.ClickAt(dx, dy)
	tt.ClickAt(dx, dy) // a double click
	tt.Frame()
	if a.current() != db {
		t.Fatalf("the double click selected %s", a.current().label())
	}
	p.until(t, "the password asked", func() bool { return a.pwOpen })
}

// Dragging a row near the bottom of a long list scrolls it, and near the
// top back, as the list's own reordering did; the row goes where it is
// let go.
func TestDragSessionScrollsList(t *testing.T) {
	var names []string
	for i := range 30 {
		names = append(names, fmt.Sprintf("host-%02d", i))
	}
	a, _, tt := dragApp(t, true, names...)
	if first, _ := a.sessList.Visible(); first != 0 {
		t.Fatalf("the list starts at row %d", first)
	}
	x, top := rowCenter(t, tt, "host-00")
	bottom := float32(820 - 12)
	startDrag(t, tt, "host-00", x, bottom)
	for range 60 {
		tt.Frame()
	}
	first, last := a.sessList.Visible()
	if first == 0 {
		t.Fatalf("the list did not scroll down: rows %d to %d", first, last)
	}
	tt.Move(x, top-12)
	for range 120 {
		tt.Frame()
	}
	if first, last := a.sessList.Visible(); first != 0 {
		t.Fatalf("the list did not scroll back up: rows %d to %d", first, last)
	}
	tt.Move(x, bottom)
	for range 60 {
		tt.Frame()
	}
	tt.Release(x, bottom)
	tt.Frame()
	if i := slices.IndexFunc(a.sessions, func(s *Session) bool { return s.label() == "host-00" }); i < 20 {
		t.Errorf("host-00 went to row %d", i)
	}
}

// TestDragSessionShots saves a row being dragged over the list, in English
// and Simplified Chinese, with SHOT_DIR set: the line where it would go
// and its copy following the pointer.
func TestDragSessionShots(t *testing.T) {
	if os.Getenv("SHOT_DIR") == "" {
		t.Skip("SHOT_DIR is not set")
	}
	for _, lang := range []string{"en", "zh-Hans"} {
		a, p, tt := dragApp(t, true, "web-1", "db-1", "staging", "cache-1")
		p.SetLocale(lang)
		tt.Frame()
		x, y := rowCenter(t, tt, "staging")
		startDrag(t, tt, "web-1", x+40, y+8)
		saveShot(t, tt, "session-drag-"+lang+".png")
		tt.Key(0, ui.KeyEscape)
		tt.Release(x+40, y+8)
		tt.Frame()
		if a.sessions[0].label() != "web-1" {
			t.Errorf("%s: Escape moved the row", lang)
		}
	}
}
