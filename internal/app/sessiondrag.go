package app

import (
	"slices"

	"github.com/egoist/mygo/ui"
)

// The session list drags its rows itself rather than with
// ListState.Reorder, which tells the app nothing of a row let go past the
// window's edge: a session row drags a sessionDrag (Element.Drag), the
// list takes it (ui.Drop) and moves the row where the pointer let it go,
// showing where with a line while it is dragged over the list, and a row
// let go over nothing tells where (DragMissed). Let go outside its window,
// a session moves to the main window under the pointer, at the end of its
// list, or to a new window opened there, as a tab dragged out of Chrome
// (dropOutside). MyGo scrolls the list as a drag nears its top or bottom,
// as it does any scroll container.
//
// The row then takes the press from the list, whose rows choose on a
// click no more: the row chooses its session itself (chooseRow).

// sessionDrag is a session row being dragged, or a new tab's.
type sessionDrag struct{ s *Session }

// listDrop is what a window's session list knows of the row dragged over
// it in this frame.
type listDrop struct {
	// rows are the rows built in this frame, each with where it was in
	// the last, for the place a drop goes (dropAt).
	rows []rowPlace
	// to is the row before which the row dragged over the list would go,
	// n for the end, -1 while none is dragged over it. The rows read it
	// as they paint, for the line showing where.
	to, n int
}

// rowPlace is row i of the session list and where it was in the last
// frame, in the window.
type rowPlace struct {
	i int
	r ui.Rect
}

// dropInset is how far right and down of the new window's content corner
// the pointer is, when a session let go outside every window opens one
// there: about where the left panel's first line is.
const dropInset = 24

// startListDrop starts the frame of the session list, with n rows.
func (a *App) startListDrop(n int) {
	d := &a.listDrop
	d.rows, d.to, d.n = d.rows[:0], -1, n
}

// placeRow keeps where row i of the session list is, and paints the line
// over it while a row dragged over the list would go before it, or after
// it for the last row.
func (a *App) placeRow(row ui.Element, i int) {
	d := &a.listDrop
	d.rows = append(d.rows, rowPlace{i: i, r: row.Bounds()})
	row.DrawOver(func(p *ui.Painter, r ui.Rect) {
		y := r.Y
		switch {
		case d.to == i:
		case d.to == d.n && i == d.n-1:
			y = r.Y + r.H
		default:
			return
		}
		// As the line of MyGo's own lists: a dot at the start.
		p.Fill(ui.Rect{X: r.X + 4, Y: y - 1, W: r.W - 4, H: 2}, theme.Accent, 1)
		p.Fill(ui.Rect{X: r.X, Y: y - 4, W: 8, H: 8}, theme.Accent, 4)
	})
}

// dragRow makes the row of s, a session or a new tab, drag it. While
// it is dragged, where it was shows faintly, and its copy following the
// pointer has the row's background. Let go over nothing, it moves to
// another window, once the list is built (dropOutside). The row being
// renamed does not drag: a press in its field selects text.
func (a *App) dragRow(c *ui.Context, row ui.Element, s *Session, active bool) {
	if a.renaming(s) {
		return
	}
	row.Drag(sessionDrag{s})
	if row.Dragging() {
		row.Opacity(0.4)
		if active {
			row.Background(theme.Accent)
		} else {
			row.Background(theme.Surface).Border(1, theme.Border)
		}
	}
	if at, ok := row.DragMissed(); ok {
		w, h := c.Size()
		win := a.mainWin
		a.afterList = func() { a.dropOutside(win, s, at, w, h) }
	}
}

// takeListDrop moves the row dropped on list, the session list, to the
// place the pointer let it go, or shows that place while a row is dragged
// over it. Call it once the rows are built.
func (a *App) takeListDrop(list ui.Element) {
	if v, ok := ui.Drop[sessionDrag](list); ok {
		if i := slices.Index(a.sessions, v.s); i >= 0 {
			a.moveSessions([]int{i}, a.dropAt(list))
		}
		return
	}
	if v, ok := ui.DragOver[sessionDrag](list); ok && slices.Contains(a.sessions, v.s) {
		a.listDrop.to = a.dropAt(list)
	}
}

// dropAt is the row before which a row let go at the pointer over list
// goes: the first row whose middle is below the pointer, else the one
// after the last row above it, as MyGo's lists have it; and below a
// panel row rather than between it and its session, as moveSessions
// moves it.
func (a *App) dropAt(list ui.Element) int {
	px, py, _ := list.PointerPosition()
	_, y := list.LocalToWindow(px, py)
	n := len(a.sessions)
	to, below := -1, -1
	for _, r := range a.listDrop.rows {
		if r.r.H <= 0 || r.i >= n {
			continue // not shown in the last frame
		}
		if y < r.r.Y+r.r.H/2 {
			if to < 0 || r.i < to {
				to = r.i
			}
		} else if r.i > below {
			below = r.i
		}
	}
	if to < 0 {
		to = min(below+1, n)
		if below < 0 {
			to = n
		}
	}
	if to < n && a.sessions[to].isPanelTab() {
		to++
	}
	return to
}

// dropOutside moves s, whose row in the main window win was let go over
// no element taking it at the point at of win, of size w by h, to
// another window: the main window under the pointer, at the end of its
// list, or a new one with its content's corner near the pointer. A row
// let go inside win, its title bar included, moves nothing, nor does a
// new tab's, which does not leave its window, nor the only session of a
// window after the first let go over no window: it would only make that
// window again. Where the system does not tell where windows are
// (Wayland), a row let go outside win makes a new window, which the
// system places.
func (a *App) dropOutside(win *mainWin, s *Session, at ui.Point, w, h float32) {
	if a.winOf(s) != win || !canMoveToWindow(s) {
		return
	}
	frame, content, ok := a.plat.WindowBounds(win.kind)
	if !ok {
		if at.X >= 0 && at.Y >= 0 && at.X < w && at.Y < h || a.onlyRowOf(win, s) {
			return
		}
		a.moveToWindow(s, nil)
		return
	}
	p := ui.Point{X: content.X + at.X, Y: content.Y + at.Y}
	if rectHas(frame, p) {
		return
	}
	// The main windows front to back: the first under the pointer takes
	// it. Other windows, as the options or a panel's, take nothing.
	for _, k := range a.plat.WindowOrder() {
		to := a.mainWinOfKind(k)
		if to == nil {
			continue
		}
		if f, _, ok := a.plat.WindowBounds(k); ok && rectHas(f, p) {
			if to != win {
				a.moveToWindow(s, to)
			}
			return
		}
	}
	if a.onlyRowOf(win, s) {
		return
	}
	a.moveToWindowAt(s, nil, &ui.Point{X: p.X - dropInset, Y: p.Y - dropInset})
}

// onlyRowOf tells whether s, with its panel row, is all the main window
// w has, w not being the first.
func (a *App) onlyRowOf(w *mainWin, s *Session) bool {
	if w == a.wins[0] {
		return false
	}
	p := a.panelRowOf(s)
	return !slices.ContainsFunc(w.sessions, func(r *Session) bool { return r != s && r != p })
}

// mainWinOfKind is the open main window of kind, nil for none.
func (a *App) mainWinOfKind(kind WindowKind) *mainWin {
	for _, w := range a.wins {
		if w.kind == kind {
			return w
		}
	}
	return nil
}

// rectHas tells whether p is in r.
func rectHas(r ui.Rect, p ui.Point) bool {
	return p.X >= r.X && p.Y >= r.Y && p.X < r.X+r.W && p.Y < r.Y+r.H
}

// chooseRow chooses row i of the session list, as a click on it does,
// and gives the list the keyboard: the row drags its session, so the
// press is the row's, not the list's (dragRow).
func (a *App) chooseRow(c *ui.Context, i int) {
	a.sessList.Choose(i)
	a.sessList.ScrollIntoView(i)
	if !a.sessList.FocusWithin(c) {
		a.sessList.Focus(c)
	}
}
