package app

import (
	"fmt"
	"slices"

	"finallyshell/internal/icons"
	"finallyshell/internal/widgets"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// The bottom panel (Files, Transfers, Tunnels, Processes, Network,
// Commands) can take more room than it has under the terminal, in two
// ways, each with a button at the right end of its tabs.
//
// Maximized, it fills the main area in place of the terminal: a state of
// the session (Session.panelMax), which changes nothing in the session
// list, as zooming a pane changes none. The button then restores the
// terminal.
//
// In a window of its own, the panel has moved there: the main window
// shows the session's terminal alone until the window closes. Only then
// has the session a panel row, right below it in the list, indented, with
// the name of the tab the window shows. The row stands for the window: a
// click brings it to the front, closing the row closes it, and the row
// goes when the window does.
//
// The row is a Session without a Host whose panelOf is the session, whose
// connection, files, tunnels, processes and polls the window reads
// (connSession), with a tab of the panel of its own (panelTab). A session
// has one at most; it moves with its session, closes with it, and stays
// as the session reconnects. It is no session of its own: it is not
// counted, connects nothing, closing it ends nothing, and it is never the
// selected row (leavePanelRow).
//
// As it has no Host, isNewTab holds for it too: isPanelTab tells it from
// a new tab.

// panelIndent is how far a panel row's content is indented from its
// session's.
const panelIndent = 16

// The size a panel window opens at, and the least it can have.
const (
	panelWinWidth, panelWinHeight       = 900, 560
	panelWinMinWidth, panelWinMinHeight = 520, 320
)

// isPanelTab tells whether s is a panel row; false for nil.
func (s *Session) isPanelTab() bool { return s != nil && s.panelOf != nil }

// panelKind is the window of the panel row p.
func panelKind(p *Session) WindowKind { return WindowKind(fmt.Sprintf("panel:%d", p.ID)) }

// connSession is the session whose connection the view being built
// shows: a panel window's session, else the selected row, nil for none.
// The bottom panel's pages and the side panel's monitor show it.
func (a *App) connSession() *Session {
	if a.drawing != nil {
		return a.drawing.panelOf
	}
	return a.current()
}

// panelRowOf is s's panel row, nil for none, as for a new tab or nil.
func (a *App) panelRowOf(s *Session) *Session {
	if s == nil || s.isPanelTab() {
		return nil
	}
	for _, p := range a.sessions {
		if p.panelOf == s {
			return p
		}
	}
	return nil
}

// panelMaximized tells whether the main window shows the selected
// session's bottom panel in place of its terminal.
func (a *App) panelMaximized() bool {
	s := a.current()
	return s != nil && s.panelMax && a.panelRowOf(s) == nil
}

// terminalShown tells whether the main window shows the terminal of the
// selected session, which a maximized panel hides.
func (a *App) terminalShown() bool { return !a.panelMaximized() }

// setPanelMaximized shows s's bottom panel in place of its terminal, or
// the terminal again.
func (a *App) setPanelMaximized(s *Session, on bool) {
	if s == nil || s.isNewTab() || s.isLocal() {
		return
	}
	s.panelMax = on
	if !on && barLive(s) {
		s.panes.refocus = true
	}
}

// openPanelWindow moves s's bottom panel to a window of its own, on tab,
// adding its row right below s; with the window open already, it comes
// to the front.
func (a *App) openPanelWindow(s *Session, tab int) {
	if s == nil || s.isNewTab() || s.isLocal() {
		return // no panel window: see panelCornerButtons
	}
	if p := a.panelRowOf(s); p != nil {
		a.plat.FocusWindow(panelKind(p))
		return
	}
	i := slices.Index(a.sessions, s)
	if i < 0 {
		return
	}
	// Closed, as a new tab is: quitting ends nothing.
	p := &Session{ID: nextSessionID.Add(1), status: statusClosed, start: startState{row: -1}, panelOf: s, panelTab: tab}
	cur := a.current()
	a.sessions = slices.Insert(a.sessions, i+1, p)
	a.active = slices.Index(a.sessions, cur)
	s.panelMax = false
	p.panelTitle = panelLabel(p)
	a.openWindow(WindowSpec{
		Kind:     panelKind(p),
		Title:    func() string { return panelLabel(p) },
		Width:    panelWinWidth,
		Height:   panelWinHeight,
		MinWidth: panelWinMinWidth, MinHeight: panelWinMinHeight,
		// Escape cancels what the panel is doing, as a rename; it does not
		// close the window.
		OwnKeys:  true,
		TopLevel: true,
		Closed:   func() { a.panelWindowClosed(p) },
	}, func(c *ui.Context) { a.panelWindowView(c, p) })
}

// panelWindowView is the window of the panel row p: its session's bottom
// panel, on p's tab, and the dialogs the panel raises.
func (a *App) panelWindowView(c *ui.Context, p *Session) {
	a.inWindowOf(p, func() { a.buildPanelWindow(c, p) })
}

// buildPanelWindow is panelWindowView with the window of p's session in
// use.
func (a *App) buildPanelWindow(c *ui.Context, p *Session) {
	a.drawing = p
	defer func() {
		a.stopUnseenPolls()
		a.drawing = nil
	}()
	if a.closeWindowShortcut(c) {
		a.closeWindow(panelKind(p))
	}
	a.bottomPanel(c, &p.panelTab)
	a.panelDialogs(c)
	a.retitlePanelWindows()
}

// panelWindowClosed takes the row of the closed window of p out of the
// list, and stops the polls its window drew.
func (a *App) panelWindowClosed(p *Session) {
	for poll := range a.polls {
		if poll.run != nil && poll.run.frame == p {
			a.stopPoll(poll)
		}
	}
	a.dropPanelRow(p)
	a.redraw()
}

// dropPanelRow takes the panel row p out of the list, the selected row
// staying selected.
func (a *App) dropPanelRow(p *Session) {
	a.inWindowOf(p, func() {
		i := slices.Index(a.sessions, p)
		if i < 0 {
			return
		}
		a.sessions = slices.Delete(a.sessions, i, i+1)
		if a.active >= i && a.active > 0 {
			a.active--
		}
		if len(a.sessions) == 0 {
			a.active = -1
		}
	})
}

// closePanelWindow closes the window of the panel row p, and its row.
func (a *App) closePanelWindow(p *Session) {
	a.dropPanelRow(p)
	a.closeWindow(panelKind(p))
}

// retitlePanelWindows sets the title of each panel window whose session
// was renamed, or which shows another tab, since it was last set.
func (a *App) retitlePanelWindows() {
	for _, p := range a.sessions {
		if !p.isPanelTab() {
			continue
		}
		if t := panelLabel(p); t != p.panelTitle {
			p.panelTitle = t
			a.plat.RetitleWindow(panelKind(p))
		}
	}
}

// leavePanelRow selects a session when a panel row got selected, which
// stands for a window and shows nothing here: the row after it when the
// choice came down from from, as with the Down key, else its session,
// right above it.
func (a *App) leavePanelRow(from int) {
	if !a.current().isPanelTab() {
		return
	}
	if from >= 0 && from < a.active && a.active+1 < len(a.sessions) {
		a.active++
		return
	}
	a.active = slices.Index(a.sessions, a.current().panelOf)
}

// dialogHere tells whether the view being built shows the dialogs of
// s's bottom panel: s's panel window, or the main window for a session
// without one.
func (a *App) dialogHere(s *Session) bool {
	p := a.panelRowOf(s)
	if a.drawing != nil {
		return p == a.drawing
	}
	// The main window that has s; the first one for a session closed
	// since, whose dialog still closes there.
	w := a.winOf(s)
	if w == nil {
		w = a.wins[0]
	}
	return p == nil && w == a.mainWin
}

// panelCornerButtons are the buttons at the right end of the bottom
// panel's tabs in the main window: the one that moves the panel to a
// window, on tab, and the one that maximizes it or restores the
// terminal. A new tab has none, nor has a local terminal, whose pages
// but Commands have nothing to show, nor a panel window.
func (a *App) panelCornerButtons(c *ui.Context, tab int) {
	s := a.current()
	if a.drawing != nil || s == nil || s.isNewTab() || s.isLocal() {
		return
	}
	if widgets.IconButton(c, "external-link", locales.OpenPanelWindow()).Clicked() {
		a.openPanelWindow(s, tab)
		return
	}
	if s.panelMax {
		if widgets.IconButton(c, "minimize-2", locales.RestorePanel()).Clicked() {
			a.setPanelMaximized(s, false)
		}
		return
	}
	if widgets.IconButton(c, "maximize-2", locales.MaximizePanel()).Clicked() {
		a.setPanelMaximized(s, true)
	}
}

// panelTabNames are the names of the tabs of the bottom panel, by their
// constants, as a panel row shows them.
var panelTabNames = [...]func() string{tabFiles: locales.TabFiles, tabTransfers: locales.TabTransfers, tabTunnels: locales.TabTunnels, tabProcesses: locales.TabProcesses, tabNetwork: locales.TabNetwork, tabCommands: locales.TabCommands, tabAgents: locales.TabAgents}

// panelTabName is the name of the panel row p: its tab's.
func panelTabName(p *Session) string {
	if p.panelTab < 0 || p.panelTab >= len(panelTabNames) {
		return ""
	}
	return panelTabNames[p.panelTab]()
}

// panelLabel is the panel row p where only text fits, as its window's
// title, its tooltip and the text the list finds as the user types:
// "server1 | Network".
func panelLabel(p *Session) string {
	return locales.PanelTabLabel(p.panelOf.label(), panelTabName(p))
}

// listLabel is the text of the row s in the session list.
func listLabel(s *Session) string {
	if s.isPanelTab() {
		return panelLabel(s)
	}
	return s.label()
}

// panelRow is the row of the panel row p in the session list: indented
// under its session's, one line with the icon of a window and its tab's
// name. A click brings its window to the front: the row takes the click
// itself, so the list never selects it. It does not drag: its session
// takes it along. It reports whether the user closed it.
func (a *App) panelRow(c *ui.Context, p *Session) (row ui.Element, closed bool) {
	row = ui.Row(c).Gap(8).Padding(5, 4, 5, 8+panelIndent).Radius(5).AlignItems(ui.Center).
		Tooltip(panelLabel(p)).Role(ui.RoleButton).Label(panelLabel(p)).Cursor(ui.CursorPointer)
	hovered := row.Hovered()
	if hovered {
		row.Background(colors.line)
	}
	row.ContextMenu(func(m *ui.Menu) {
		if m.Item(locales.ShowPanelWindow()).Chosen() {
			a.plat.FocusWindow(panelKind(p))
		}
		m.Separator()
		if m.Item(locales.Close()).Danger().Chosen() {
			closed = true
		}
	})
	row.Children(func() {
		ui.Icon(c, icons.Get("external-link")).FontSize(14).Shrink(0)
		ui.Text(c, panelTabName(p)).SingleLine().Grow(1).MinWidth(0)
		closeBtn := widgets.IconButton(c, "x", locales.Close()).Size(20, 20)
		if !hovered {
			closeBtn.Invisible()
		}
		if closeBtn.Clicked() {
			closed = true
		}
	})
	if row.Clicked() && !closed {
		a.plat.FocusWindow(panelKind(p))
	}
	return row, closed
}
