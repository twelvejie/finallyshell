package app

import (
	"fmt"
	"slices"
	"strings"

	"finallyshell/internal/config"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// The app's main windows share one App. Each has a mainWin, the state of
// its own: its rows of the session list, the one selected, the page of
// its left panel, the tab of its bottom panel, the dialogs raised in it.
// App embeds the mainWin in use, so the views and what they call read
// a.sessions and a.active as those of their window: WindowView builds a
// window's view with its mainWin in use, and App.in runs anything else
// there, as what a goroutine posts for a session (inWindowOf).
//
// A session is a row of one window. What means every session, as quitting
// or a setting applied to the terminals that are open, goes over
// everySession, and what asks whether a session is still open, as a
// goroutine's answer does, asks isOpen, not the window in use.

// newMainWin is the state a main window opens with.
func newMainWin() *mainWin {
	return &mainWin{
		active:   -1,
		connTree: managerState{row: -1, win: WindowMain},
		start:    startState{row: -1},
	}
}

// in runs fn with w in use, and the window that was in use again after:
// fn's a.sessions, a.active and the rest are w's.
func (a *App) in(w *mainWin, fn func()) {
	if w == nil || w == a.mainWin {
		fn()
		return
	}
	prev := a.mainWin
	a.mainWin = w
	defer func() { a.mainWin = prev }()
	fn()
}

// resumeIn is fn for later, as once a read from the credential store
// answers, run with the main window w in use, where what it opens goes.
// It does nothing once w has closed: a session opened in a window that
// is gone would connect where nothing shows it and nothing closes it.
func (a *App) resumeIn(w *mainWin, fn func()) func() {
	return func() {
		if slices.Contains(a.wins, w) {
			a.in(w, fn)
		}
	}
}

// winOf is the window whose list has the row s, a session, a new tab or a
// panel row: nil when s is closed.
func (a *App) winOf(s *Session) *mainWin {
	if s == nil {
		return nil
	}
	for _, w := range a.wins {
		if slices.Contains(w.sessions, s) {
			return w
		}
	}
	return nil
}

// isOpen tells whether s is a row of a window, whichever is in use.
func (a *App) isOpen(s *Session) bool { return a.winOf(s) != nil }

// inWindowOf runs fn with s's window in use, as work for s that changes
// what its window shows: its rows, the one selected, a dialog. For a
// closed session it runs in the window in use, where fn finds s gone.
func (a *App) inWindowOf(s *Session, fn func()) { a.in(a.winOf(s), fn) }

// everySession is the rows of every window, in the windows' order and
// each window's own: new tabs and panel rows included.
func (a *App) everySession() []*Session {
	if len(a.wins) == 1 {
		return a.wins[0].sessions
	}
	var out []*Session
	for _, w := range a.wins {
		out = append(out, w.sessions...)
	}
	return out
}

// More main windows, as Chrome has: each is the whole main window with
// sessions of its own. A session moves to a new window, or to another one
// open, from its row's menu, with its connection, terminal, panes,
// transfers and panel window as they are: a terminal is not tied to a
// window, so its view simply builds in another. A saved connection opens
// in a new window from its menu, on the Connections page and in the
// connection manager.
//
// The first window is the app's: its close button quits or hides to the
// tray (closing.go), the tray and the Dock icon show it, and it stays open
// without sessions. The others are top-level windows (WindowSpec.TopLevel)
// of a kind each, mainKind: their close button closes their sessions,
// asking first as "Close all" does, and a window whose last row closes or
// moves away closes too. They hide to the tray with the first one, and
// show again with it.

// mainKindPrefix starts the kinds of the main windows after the first.
const mainKindPrefix = "main:"

// mainKind is the kind of the nth main window opened after the first.
func mainKind(n int) WindowKind { return WindowKind(fmt.Sprintf("%s%d", mainKindPrefix, n)) }

// isMainKind tells whether kind is a main window's after the first.
func isMainKind(kind WindowKind) bool { return strings.HasPrefix(string(kind), mainKindPrefix) }

// The size a main window opens at before the first one has been drawn,
// and the least the user can make one, as the first window's in main.go.
const (
	mainWinWidth, mainWinHeight       = 1280, 820
	mainWinMinWidth, mainWinMinHeight = 900, 560
)

// openMainWindow opens a main window with no rows, at the first one's
// size, offset from the window from, and returns it. It shows the session
// list, whatever page the settings keep for the left panel, as it opens
// for the sessions it gets.
func (a *App) openMainWindow(from *mainWin) *mainWin { return a.openMainWindowAt(from, nil) }

// openMainWindowAt is openMainWindow with the new window's content at the
// point at of the screen, as a session row let go there opens one
// (WindowSpec.At); nil offsets it from from's.
func (a *App) openMainWindowAt(from *mainWin, at *ui.Point) *mainWin {
	a.winCount++
	w := newMainWin()
	w.kind = mainKind(a.winCount)
	w.connTree.win = w.kind
	w.bottomHidden = from.bottomHidden
	a.in(w, func() {
		a.restoreLeftPanel()
		a.left.page = leftSessions
	})
	width, height := float32(mainWinWidth), float32(mainWinHeight)
	if first := a.wins[0]; first.mainW > 0 && first.mainH > 0 && !first.fullScreen.on {
		width, height = first.mainW, first.mainH
	}
	a.wins = append(a.wins, w)
	a.openWindow(WindowSpec{
		Kind:      w.kind,
		Title:     locales.AppTitle,
		Width:     int(width),
		Height:    int(height),
		MinWidth:  min(mainWinMinWidth, int(width)),
		MinHeight: min(mainWinMinHeight, int(height)),
		Parent:    from.kind,
		// Escape and the key of closing a tab are the window's own, as in
		// the first one: the tab's key closes a session, not the window.
		OwnKeys:        true,
		TopLevel:       true,
		Main:           true,
		Cascade:        at == nil,
		At:             at,
		CloseRequested: func() bool { return a.mainWinCloseRequested(w) },
		Closed:         func() { a.mainWinClosed(w) },
		LeftFullScreen: func() { a.in(w, a.leftFullScreen) },
	}, a.viewOf(w))
	return w
}

// mainWinCloseRequested tells whether the main window w, not the first,
// may close as the user asks with its close button: it asks first, as
// "Close all" does, when one of its sessions would ask on its own, and
// closes the window itself if the user says yes.
func (a *App) mainWinCloseRequested(w *mainWin) bool {
	if a.quitApproved || !slices.ContainsFunc(w.sessions, a.confirmsClose) {
		return true
	}
	a.in(w, func() {
		a.confirmClose(Confirmation{
			Title:   locales.AppTitle(),
			Message: locales.ConfirmCloseAllSessionsTitle(),
			Detail:  locales.ConfirmCloseAllSessionsNote(),
			OK:      locales.CloseAllSessions(),
			Cancel:  locales.Cancel(),
		}, func() { a.closeWindow(w.kind) })
	})
	return false
}

// mainWinClosed closes the rows of the main window w, which has closed,
// however it went, and forgets it.
func (a *App) mainWinClosed(w *mainWin) {
	if !slices.Contains(a.wins[1:], w) {
		return
	}
	a.in(w, func() {
		for _, s := range slices.Clone(a.sessions) {
			a.closeRow(s)
		}
		a.closeSysInfo()
	})
	a.wins = slices.DeleteFunc(a.wins, func(x *mainWin) bool { return x == w })
	for p := range a.polls {
		if p.run != nil && p.run.win == w {
			a.stopPoll(p)
		}
	}
	a.redraw()
}

// closeIfEmpty closes w when it is a main window after the first and has
// no row left, as its last session closed or moved away.
func (a *App) closeIfEmpty(w *mainWin) {
	if w != a.wins[0] && len(w.sessions) == 0 && a.windowOpen(w.kind) {
		a.closeWindow(w.kind)
	}
}

// closeMainWindows closes the main windows after the first, as the app
// quits, without asking.
func (a *App) closeMainWindows() {
	for _, w := range slices.Clone(a.wins[1:]) {
		a.closeWindow(w.kind)
	}
}

// canMoveToWindow tells whether s's row moves to another window: a
// session or a local terminal. A new tab does not, nor does a panel row,
// which its session takes along.
func canMoveToWindow(s *Session) bool { return s != nil && !s.isNewTab() }

// moveToWindow moves s, with its panel row, to the end of the list of
// the main window to, selected there, or to a new window for nil, which
// comes to the front. Its window selects the neighbor, as closing it
// would, and closes when it has no row left, unless it is the first.
func (a *App) moveToWindow(s *Session, to *mainWin) { a.moveToWindowAt(s, to, nil) }

// moveToWindowAt is moveToWindow with a new window's content at the point
// at of the screen (openMainWindowAt).
func (a *App) moveToWindowAt(s *Session, to *mainWin, at *ui.Point) {
	from := a.winOf(s)
	if from == nil || !canMoveToWindow(s) || to == from || to != nil && !slices.Contains(a.wins, to) {
		return
	}
	if to == nil {
		to = a.openMainWindowAt(from, at)
	}
	var rows []*Session
	a.in(from, func() { rows = a.takeRows(s) })
	a.in(to, func() {
		a.sessions = append(a.sessions, rows...)
		a.active = len(a.sessions) - len(rows)
	})
	s.panes.refocus = true // the keyboard in its terminal there
	a.closeIfEmpty(from)
	a.plat.FocusWindow(to.kind)
	a.redraw()
}

// takeRows takes s and its panel row out of the window in use, which
// selects the neighbor when s was selected, and lets go of what the
// window held of s: its rename, its System info, its pane being dragged,
// the question its panel window asked before a send. It returns the
// rows, s first.
func (a *App) takeRows(s *Session) []*Session {
	rows := []*Session{s}
	if p := a.panelRowOf(s); p != nil {
		rows = append(rows, p)
	}
	cur := a.current()
	i := slices.Index(a.sessions, s)
	a.sessions = slices.DeleteFunc(a.sessions, func(r *Session) bool { return slices.Contains(rows, r) })
	if slices.Contains(rows, cur) {
		a.active = min(i, len(a.sessions)-1)
	} else {
		a.active = slices.Index(a.sessions, cur)
	}
	a.leavePanelRow(-1)
	if a.rename.s == s {
		a.rename = renameState{}
	}
	if a.sysInfo.s == s {
		a.closeSysInfo()
	}
	if a.moving != nil && s.panes.has(a.moving) {
		a.moving = nil
	}
	if ask := a.sendTo.ask; ask != nil && ask.in != nil && slices.Contains(rows, ask.in) {
		a.sendTo.ask = nil
	}
	return rows
}

// windowLabel is the main window w in the menu that moves a session to
// it: its number, the first window 1, and the names of its rows.
func (a *App) windowLabel(w *mainWin) string {
	var names []string
	for _, s := range w.sessions {
		switch {
		case s.isPanelTab():
		case s.isNewTab():
			names = append(names, locales.NewTab())
		default:
			names = append(names, s.label())
		}
	}
	return locales.WindowInList(slices.Index(a.wins, w)+1, strings.Join(names, ", "))
}

// moveWindowMenu is the items of s's row menu that move it to another
// window: to a new one, and to each other window open, when there are.
// The move waits in a.afterList until the list is built, as a close
// does: the rows after s would build with fewer sessions than the list
// was given.
func (a *App) moveWindowMenu(m *ui.Menu, s *Session) {
	if m.Item(locales.MoveToNewWindow()).Chosen() {
		a.afterList = func() { a.moveToWindow(s, nil) }
	}
	if len(a.wins) < 2 {
		return
	}
	here := a.winOf(s)
	m.Submenu(locales.MoveToWindow(), func(m *ui.Menu) {
		m.MaxWidth(360)
		for _, w := range slices.Clone(a.wins) {
			if w == here {
				continue
			}
			if m.Item(a.windowLabel(w)).ID(string(w.kind)).Chosen() {
				a.afterList = func() { a.moveToWindow(s, w) }
			}
		}
	})
}

// openInNewWindow opens a main window beside from with a new tab, and
// sessions to hosts in it, one after another as "Connect all" opens them,
// the first in the new tab. It returns the window.
func (a *App) openInNewWindow(from *mainWin, hosts []*config.Host) *mainWin {
	w := a.openMainWindow(from)
	a.in(w, func() {
		a.NewTab()
		a.connectEach(a.selectedNewTab(), hosts)
	})
	return w
}

// connectTarget is the main window the connection manager opens its
// connections in: the one it was opened from, or the first when that one
// has closed.
func (a *App) connectTarget() *mainWin {
	if w := a.managerFrom; w != nil && slices.Contains(a.wins, w) {
		return w
	}
	return a.wins[0]
}
