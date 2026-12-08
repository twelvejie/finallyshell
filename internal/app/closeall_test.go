package app

import (
	"slices"
	"testing"
	"time"

	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// blankSpot is a point near the bottom of the empty list and screenshot
// fixtures.
func blankSpot(tt *ui.Tester) (x, y float32) {
	tt.Frame()
	return 100, 800
}

// closeAllFromBlank chooses "Close all" in the menu of the list's blank
// area.
func closeAllFromBlank(t *testing.T, a *App, tt *ui.Tester) {
	t.Helper()
	tt.Frame()
	list, ok := tt.AccessByRole(ui.RoleList, "")
	if !ok {
		t.Fatal("no session list")
	}
	last := listLabel(a.sessions[len(a.sessions)-1])
	row, ok := tt.AccessByRole(ui.RoleListItem, last)
	if !ok || row.Offscreen {
		t.Fatalf("last session row %q is not visible", last)
	}
	rowBottom := row.Bounds.Y + row.Bounds.H
	listBottom := list.Bounds.Y + list.Bounds.H
	if rowBottom >= listBottom {
		t.Fatalf("no blank space below the session rows: last row ends at %g, list ends at %g", rowBottom, listBottom)
	}
	tt.RightClickAt(list.Bounds.X+list.Bounds.W/2, (rowBottom+listBottom)/2)
	if err := tt.ChooseMenuItem(locales.CloseAllSessions()); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
}

// The blank area of the session list has a menu with "Close all" alone,
// right under the last row and down to the bottom; the rows keep the
// menus they had.
func TestCloseAllMenu(t *testing.T) {
	a, p, tt, web, db := panelApp(t)
	a.NewTab()
	a.active = 0
	panelWin(t, a, p, web, tabProcesses)
	tt.Frame()

	only := []string{locales.CloseAllSessions(), "-", locales.LayoutMenuItem()}
	if got, want := rowNames(a), []string{"web-1", "web-1 | Processes", "db-1", locales.NewTab()}; !slices.Equal(got, want) {
		t.Fatalf("rows %q, want %q", got, want)
	}
	var centers [][2]float32
	for _, name := range []string{"web-1", locales.TabProcesses(), "db-1", locales.NotConnected()} {
		x, y := rowCenter(t, tt, name)
		centers = append(centers, [2]float32{x, y})
	}
	last := centers[len(centers)-1]
	rowH := last[1] - centers[len(centers)-2][1]
	// Under the last row, at the left, the middle and the right of the
	// list, and far below.
	for _, at := range [][2]float32{
		{last[0], last[1] + rowH},
		{last[0] - 80, last[1] + rowH},
		{last[0] + 80, last[1] + rowH},
		{last[0], 800},
	} {
		tt.RightClickAt(at[0], at[1])
		if got := tt.Menu(); !slices.Equal(got, only) {
			t.Errorf("menu at %v: %q, want %q", at, got, only)
		}
		tt.CloseMenu()
		tt.Frame()
	}

	// A row shows its own menu, without "Close all": a session's, the
	// panel row's and a new tab's.
	for i, s := range a.sessions {
		tt.RightClickAt(centers[i][0], centers[i][1])
		got := tt.Menu()
		tt.CloseMenu()
		tt.Frame()
		if len(got) == 0 || got[len(got)-1] != locales.Close() || slices.Contains(got, locales.CloseAllSessions()) {
			t.Errorf("menu of row %q: %q", listLabel(s), got)
		}
		switch {
		case s.isPanelTab():
			if want := []string{locales.ShowPanelWindow(), "-", locales.Close()}; !slices.Equal(got, want) {
				t.Errorf("panel row's menu %q, want %q", got, want)
			}
		case s.isNewTab():
			if len(got) != 1 {
				t.Errorf("new tab's menu %q", got)
			}
		default:
			if got[0] != locales.Reconnect() {
				t.Errorf("session's menu %q", got)
			}
		}
	}
	if len(a.sessions) != 4 || a.current() != web || db.status != statusConnected {
		t.Fatalf("looking at the menus changed the list: %q", rowNames(a))
	}

	// With no session the item is there, disabled.
	closeAllFromBlank(t, a, tt)
	if len(a.sessions) != 0 || !tt.HasText(locales.NoSessions()) {
		t.Fatalf("rows left %q", rowNames(a))
	}
	tt.RightClickAt(blankSpot(tt))
	if got := tt.Menu(); !slices.Equal(got, only) {
		t.Fatalf("menu of the empty list %q", got)
	}
	if err := tt.ChooseMenuItem(locales.CloseAllSessions()); err == nil {
		t.Error("Close all is enabled with no session")
	}
}

// Close all closes each row as closing it alone does: connections and
// transfers end, the local shell exits, a panel window closes. The app
// and its other windows stay.
func TestCloseAllMixed(t *testing.T) {
	a, p, tt := localApp(t, testShell) // a blank new tab
	a.monitorPct = 45                  // leave room below all six rows
	web := coloredSession(t, a, "web-1", 1)
	connecting := demoSession(a, "db-1", "10.0.0.12")
	connecting.status = statusConnecting
	failed := demoSession(a, "old-1", "10.0.0.13")
	failed.status = statusFailed
	canceled := 0
	for _, s := range []*Session{web, connecting, failed} {
		s.cancel = func() { canceled++ }
	}
	stopped := 0
	a.transfers.jobs = append(a.transfers.jobs, &transferJob{
		id: 1, sess: web, dir: download, src: "/var/log/syslog", dstDir: p.downloads,
		state: transferRunning, cancel: func() { stopped++ },
	})
	panel, _ := panelWin(t, a, p, web, tabFiles)
	a.openLocal(nil)
	local := a.current()
	untilScreen(t, p, local, "ready")
	shell := local.term()
	a.openOptions()
	a.startRename(web)
	hosts := len(a.hosts.Live())
	tt.Frame()
	if len(a.sessions) != 6 || !a.windowOpen(panelKind(panel)) {
		t.Fatalf("rows %q", rowNames(a))
	}

	closeAllFromBlank(t, a, tt)
	if len(a.sessions) != 0 || a.current() != nil || len(p.questions()) != 0 {
		t.Fatalf("rows left %q, selected %d, questions %+v", rowNames(a), a.active, p.questions())
	}
	if canceled != 3 || stopped != 1 || web.term() != nil || local.term() != nil {
		t.Errorf("canceled %d connections and %d transfers; terminals left: %v %v", canceled, stopped, web.term() != nil, local.term() != nil)
	}
	select {
	case <-shell.Done():
	case <-time.After(5 * time.Second):
		t.Error("the local shell outlived Close all")
	}
	if a.windowOpen(panelKind(panel)) || p.windows[panelKind(panel)] != nil {
		t.Error("the panel window stayed open")
	}
	if !a.windowOpen(WindowOptions) || len(p.windows) != 1 {
		t.Errorf("windows after Close all: %v", p.windows)
	}
	if a.renaming(web) || a.rename.s != nil {
		t.Error("the rename of a closed session is still on")
	}
	// Not the app's shutdown: the saved hosts and the editor are as they
	// were, and a new tab opens.
	if a.fe.discard || len(a.hosts.Live()) != hosts || !tt.HasText(locales.NoSessions()) {
		t.Error("Close all went through the app's shutdown")
	}
	a.NewTab()
	tt.Frame()
	if len(a.sessions) != 1 || a.current() == nil || !a.current().isNewTab() {
		t.Errorf("no new tab after Close all: %q", rowNames(a))
	}
}

// With "Confirm before closing SSH sessions" on, Close all asks once when
// an SSH session is connected or connecting; without the option, or with
// no such session, it asks nothing.
func TestCloseAllConfirm(t *testing.T) {
	setup := func(t *testing.T) (*App, *fakePlatform, *ui.Tester, []*Session) {
		a, p := testApp(t)
		web := coloredSession(t, a, "web-1", 0)
		db := coloredSession(t, a, "db-1", 1)
		connecting := demoSession(a, "app-1", "10.0.0.14")
		connecting.status = statusConnecting
		a.NewTab()
		a.active = 0
		a.openPanelWindow(web, tabFiles)
		tt := ui.NewTester(a.View, 1280, 820)
		p.tt = tt
		tt.Frame()
		return a, p, tt, []*Session{web, db, connecting}
	}

	t.Run("on", func(t *testing.T) {
		a, p, tt, ssh := setup(t)
		a.settings.ConfirmCloseSession = true
		rows := slices.Clone(a.sessions)

		// Cancel keeps every row, the panel window too.
		closeAllFromBlank(t, a, tt)
		p.until(t, "the canceled Close all", func() bool { return !a.askingCloseSession })
		q := p.questions()
		if len(q) != 1 || q[0].Message != locales.ConfirmCloseAllSessionsTitle() || q[0].Detail != locales.ConfirmCloseAllSessionsNote() ||
			q[0].OK != locales.CloseAllSessions() || q[0].Cancel != locales.Cancel() {
			t.Fatalf("questions %+v", q)
		}
		if !slices.Equal(a.sessions, rows) || a.current() != ssh[0] || ssh[0].term() == nil || len(p.windows) != 1 {
			t.Fatalf("Cancel left rows %q, selected %d, windows %v", rowNames(a), a.active, p.windows)
		}

		// Yes closes them all after one question; a tab opened while the
		// question is up was not asked about, and stays.
		p.answer = true
		closeAllFromBlank(t, a, tt)
		if len(a.sessions) != len(rows) {
			t.Fatalf("rows closed before the answer: %q", rowNames(a))
		}
		a.NewTab()
		late := a.current()
		p.until(t, "the confirmed Close all", func() bool { return !a.askingCloseSession })
		if !slices.Equal(a.sessions, []*Session{late}) || a.current() != late || len(p.questions()) != 2 || len(p.windows) != 0 {
			t.Fatalf("Yes left rows %q, windows %v, questions %d", rowNames(a), p.windows, len(p.questions()))
		}
		for _, s := range ssh[:2] {
			if s.term() != nil {
				t.Errorf("%s's terminal is still open", s.label())
			}
		}
	})

	t.Run("off", func(t *testing.T) {
		a, p, tt, _ := setup(t)
		closeAllFromBlank(t, a, tt)
		if len(a.sessions) != 0 || a.askingCloseSession || len(p.questions()) != 0 || len(p.windows) != 0 {
			t.Fatalf("rows %q, questions %+v", rowNames(a), p.questions())
		}
	})

	// Nothing to ask about: sessions that are not connected, a local
	// terminal's row and a new tab close as each does alone.
	t.Run("nothing live", func(t *testing.T) {
		a, p, tt, ssh := setup(t)
		a.settings.ConfirmCloseSession = true
		ssh[0].status, ssh[1].status, ssh[2].status = statusClosed, statusFailed, statusClosed
		closeAllFromBlank(t, a, tt)
		if len(a.sessions) != 0 || a.askingCloseSession || len(p.questions()) != 0 {
			t.Fatalf("rows %q, questions %+v", rowNames(a), p.questions())
		}
	})
}

// The pictures of the blank area's menu and of a row's.
func TestCloseAllShots(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		t.Run(lang, func(t *testing.T) {
			a, p := testApp(t)
			p.SetLocale(lang)
			coloredSession(t, a, "web-1", 1)
			coloredSession(t, a, "db-1", 2)
			a.NewTab()
			a.active = 0
			tt := ui.NewTester(func(c *ui.Context) { c.SetMenuPresentation(ui.PopoverMenus); a.View(c) }, 1280, 820)
			tt.SetLocale(lang)
			p.tt = tt
			tt.Frame()
			tt.RightClickAt(blankSpot(tt))
			if got := tt.Menu(); !slices.Equal(got, []string{locales.CloseAllSessions(), "-", locales.LayoutMenuItem()}) {
				t.Fatalf("menu %q", got)
			}
			saveShot(t, tt, "close-all-blank-"+lang+".png")
			tt.CloseMenu()
			tt.Frame()
			tt.RightClickAt(rowCenter(t, tt, "db-1"))
			if got := tt.Menu(); slices.Contains(got, locales.CloseAllSessions()) {
				t.Fatalf("row menu %q", got)
			}
			saveShot(t, tt, "close-all-row-"+lang+".png")
		})
	}
}
