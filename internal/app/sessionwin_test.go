package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"finallyshell/internal/config"
	"finallyshell/internal/sshtest"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// selectedIn is the row selected in the main window w, nil for none.
func selectedIn(w *mainWin) *Session {
	if w.active >= 0 && w.active < len(w.sessions) {
		return w.sessions[w.active]
	}
	return nil
}

// rowsOf are the labels of the rows of the main window w.
func rowsOf(w *mainWin) []string {
	var out []string
	for _, s := range w.sessions {
		out = append(out, listLabel(s))
	}
	return out
}

// A session moves to a new window and to one open from its row's menu,
// connected, with its terminal and its panel row; both lists change and
// the window it leaves selects the neighbor. The first window stays
// without sessions; another closes once its last one moves away.
func TestMoveSessionToWindows(t *testing.T) {
	srv := sshtest.Start(t)
	a, p := testApp(t)
	t.Cleanup(a.CloseAll)
	tt := ui.NewTester(a.View, 1280, 820)
	p.tt = tt
	h := &config.Host{ID: "srv", Name: "web-1", Addr: srv.Host, Port: srv.Port, User: "tester", Auth: config.AuthPassword, NoMonitor: true}
	a.hosts.Add(h)
	web := connectQuiet(t, a, p, h)
	db := demoSession(a, "db-1", "10.0.0.12")
	client, term := web.client, web.term()
	if term == nil {
		t.Fatal("no terminal")
	}
	panel, _ := panelWin(t, a, p, web, tabFiles)
	a.active = 0
	first := a.wins[0]
	tt.Frame()

	// A new tab has no such items; a session's menu has no "Move to
	// window" while there is no other window.
	a.NewTab()
	tt.Frame()
	tt.RightClickAt(rowCenter(t, tt, locales.NotConnected()))
	if menu := tt.Menu(); slices.Contains(menu, locales.MoveToNewWindow()) {
		t.Errorf("a new tab's menu %q", menu)
	}
	tt.CloseMenu()
	a.closeSession(a.current())
	a.active = 0
	tt.Frame()
	tt.RightClickAt(rowCenter(t, tt, "db-1"))
	menu := tt.Menu()
	if i := slices.Index(menu, locales.MoveToNewWindow()); i != 2 || slices.Contains(menu, locales.MoveToWindow()) {
		t.Errorf("menu %q", menu)
	}
	tt.CloseMenu()

	rowMenu(t, tt, "web-1", locales.MoveToNewWindow())
	if len(a.wins) != 2 {
		t.Fatalf("%d windows", len(a.wins))
	}
	second := a.wins[1]
	if got := rowsOf(second); !slices.Equal(got, []string{"web-1", "web-1 | Files"}) || second.active != 0 {
		t.Fatalf("second window: rows %q, active %d", got, second.active)
	}
	if got := rowsOf(first); !slices.Equal(got, []string{"db-1"}) || first.active != 0 {
		t.Fatalf("first window: rows %q, active %d", got, first.active)
	}
	if web.status != statusConnected || web.client != client || web.term() != term || !web.panes.refocus {
		t.Errorf("moved: status %v, same client %v, same terminal %v", web.status, web.client == client, web.term() == term)
	}
	w := p.windows[second.kind]
	if w == nil {
		t.Fatalf("no window %q; windows %v", second.kind, p.windows)
	}
	spec := w.spec
	if !spec.TopLevel || !spec.OwnKeys || !spec.Main || !spec.Cascade || spec.Parent != WindowMain ||
		spec.Width != 1280 || spec.Height != 820 || spec.Title() != locales.AppTitle() {
		t.Errorf("spec %+v", spec)
	}
	if !slices.Contains(p.focused, second.kind) {
		t.Errorf("focused %v", p.focused)
	}
	two := p.show(t, second.kind)
	two.Frame()
	if !two.HasText("web-1") || two.HasText("db-1") || !two.HasText(locales.SessionsTitle(1)) {
		t.Errorf("second window's texts %q", two.Texts())
	}
	if web.panes.refocus {
		t.Error("the moved terminal did not take the keyboard")
	}
	// Escape is the window's: it closes nothing.
	two.Key(0, ui.KeyEscape)
	two.Frame()
	if !a.windowOpen(second.kind) {
		t.Fatal("Escape closed the window")
	}
	// The panel row follows its session, and its window is still its.
	if a.winOf(panel) != second || !a.windowOpen(panelKind(panel)) {
		t.Error("the panel row did not move")
	}

	// To the window open: the first goes empty and stays.
	rowMenu(t, tt, "db-1", locales.MoveToWindow(), a.windowLabel(second))
	if got := rowsOf(second); !slices.Equal(got, []string{"web-1", "web-1 | Files", "db-1"}) || second.active != 2 {
		t.Fatalf("second window: rows %q, active %d", got, second.active)
	}
	if len(first.sessions) != 0 || first.active != -1 || len(a.wins) != 2 {
		t.Fatalf("first window: %d rows, active %d; %d windows", len(first.sessions), first.active, len(a.wins))
	}

	// Back, from the second window's own menu, which lists the first.
	two.Frame()
	two.RightClickAt(rowCenter(t, two, "web-1"))
	two.Frame()
	if err := two.ChooseMenuItem(locales.MoveToWindow(), locales.WindowInList(1, "")); err != nil {
		t.Fatalf("%v; menu %q", err, two.Menu())
	}
	two.Frame()
	if got := rowsOf(first); !slices.Equal(got, []string{"web-1", "web-1 | Files"}) {
		t.Fatalf("first window rows %q", got)
	}
	if got := rowsOf(second); !slices.Equal(got, []string{"db-1"}) || second.active != 0 {
		t.Fatalf("second window: rows %q, active %d", got, second.active)
	}

	// Its last session moving away closes the second window.
	a.moveToWindow(db, first)
	if a.windowOpen(second.kind) || len(a.wins) != 1 || a.isOpen(db) != true || a.winOf(db) != first {
		t.Fatalf("window open %v, %d windows, db in %p", a.windowOpen(second.kind), len(a.wins), a.winOf(db))
	}
	if web.status != statusConnected || web.client != client || web.term() != term {
		t.Error("the session did not stay connected")
	}
	tt.Frame()
	if !tt.HasText(locales.SessionsTitle(2)) {
		t.Errorf("texts %q", tt.Texts())
	}
}

// twoWindows is web-1 in the first window and db-1, connected, moved to
// a second one.
func twoWindows(t *testing.T) (*App, *fakePlatform, *Session, *Session, *mainWin) {
	t.Helper()
	a, p := testApp(t)
	web := demoSession(a, "web-1", "10.0.0.11")
	db := demoSession(a, "db-1", "10.0.0.12")
	a.active = 0
	a.moveToWindow(db, nil)
	if len(a.wins) != 2 {
		t.Fatalf("%d windows", len(a.wins))
	}
	return a, p, web, db, a.wins[1]
}

// The close button of a window but the first asks first, as "Close all"
// does, when a session in it is connected or connecting, then closes its
// sessions; the first window's are left alone.
func TestCloseSessionWindow(t *testing.T) {
	a, p, web, db, second := twoWindows(t)
	a.settings.ConfirmCloseSession = true
	a.in(second, a.NewTab)

	p.answer = false
	if p.userClose(second.kind) {
		t.Fatal("closed without asking")
	}
	untilAsked(t, a, p, 1)
	q := p.questions()[0]
	if q.Message != locales.ConfirmCloseAllSessionsTitle() || q.OK != locales.CloseAllSessions() || q.Parent != second.kind {
		t.Errorf("question %+v", q)
	}
	if !a.windowOpen(second.kind) || !a.isOpen(db) {
		t.Fatal("closed after No")
	}

	p.answer = true
	p.userClose(second.kind)
	untilAsked(t, a, p, 2)
	p.until(t, "the window to close", func() bool { return !a.windowOpen(second.kind) })
	if len(a.wins) != 1 || a.isOpen(db) || !a.isOpen(web) || db.cancel != nil {
		t.Errorf("%d windows, db open %v, web open %v", len(a.wins), a.isOpen(db), a.isOpen(web))
	}

	// Nothing connected: it closes at once.
	a.moveToWindow(web, nil)
	web.status = statusClosed
	third := a.wins[1]
	if !p.userClose(third.kind) || len(p.questions()) != 2 || len(a.wins) != 1 || a.isOpen(web) {
		t.Errorf("closed %v, asked %d, %d windows", a.windowOpen(third.kind), len(p.questions()), len(a.wins))
	}
}

// The key of closing a tab closes the session, in any window; in a
// window but the first, closing its last row closes the window too.
func TestCloseLastSessionClosesWindow(t *testing.T) {
	a, p, web, db, second := twoWindows(t)
	tt := ui.NewTester(a.View, 1280, 820)
	tt.Frame()
	two := p.show(t, second.kind)
	two.Frame()
	closeTab := a.shortcut(scCloseTab)
	two.Key(closeTab.Mods, closeTab.Key)
	p.until(t, "the session to close", func() bool { return !a.isOpen(db) })
	if a.windowOpen(second.kind) || len(a.wins) != 1 {
		t.Errorf("window open %v, %d windows", a.windowOpen(second.kind), len(a.wins))
	}
	tt.Key(closeTab.Mods, closeTab.Key)
	p.until(t, "the session to close", func() bool { return !a.isOpen(web) })
	if len(a.wins) != 1 || len(a.sessions) != 0 {
		t.Errorf("the first window: %d windows, %d rows", len(a.wins), len(a.sessions))
	}
}

// Quitting counts and ends the sessions of every window, and closes the
// other windows without asking about them on their own.
func TestQuitCountsEveryWindow(t *testing.T) {
	a, p, web, db, second := twoWindows(t)
	p.answer = false
	if a.QuitRequested() {
		t.Fatal("quit with sessions open")
	}
	untilAsked(t, a, p, 1)
	if q := p.questions()[0]; q.Detail != locales.ConfirmQuitBody(2) {
		t.Errorf("detail %q", q.Detail)
	}
	a.quitApproved = true
	if !p.windows[second.kind].spec.CloseRequested() {
		t.Error("the second window asks while the app quits")
	}
	a.CloseAll()
	if a.windowOpen(second.kind) || len(a.wins) != 1 || a.isOpen(db) || web.cancel != nil {
		t.Errorf("after CloseAll: window open %v, %d windows", a.windowOpen(second.kind), len(a.wins))
	}
}

// Hiding the first window to the tray hides the others with it (the
// platform's), and closes the dialogs and panel windows only.
func TestTrayKeepsSessionWindows(t *testing.T) {
	a, p, web, db, second := twoWindows(t)
	a.settings.MinimizeToTray = true
	var panel *Session
	a.in(second, func() {
		a.openPanelWindow(db, tabFiles)
		panel = a.panelRowOf(db)
	})
	a.openOptions()
	if a.CloseRequested() {
		t.Fatal("the first window closed")
	}
	if !p.inTray || !a.windowOpen(second.kind) || a.windowOpen(WindowOptions) || a.windowOpen(panelKind(panel)) {
		t.Errorf("tray %v, second %v, options %v, panel %v", p.inTray, a.windowOpen(second.kind), a.windowOpen(WindowOptions), a.windowOpen(panelKind(panel)))
	}
	if !a.isOpen(web) || !a.isOpen(db) {
		t.Error("a session closed")
	}
}

// Dialogs open over the window that asked, full screen is the window's
// own, and the connection manager opens its connections in the window it
// was opened from, or the first once that has closed.
func TestWindowsOwnTheirDialogs(t *testing.T) {
	a, p, web, db, second := twoWindows(t)
	unreachable(a)
	a.in(second, a.openOptions)
	if got := p.windows[WindowOptions].spec.Parent; got != second.kind {
		t.Errorf("options over %q", got)
	}
	a.closeWindow(WindowOptions)

	a.in(second, func() { a.setFullScreen(true) })
	if !second.fullScreen.on || a.wins[0].fullScreen.on || !p.others[second.kind] || p.full {
		t.Errorf("full screen: second %v (system %v), first %v (system %v)", second.fullScreen.on, p.others[second.kind], a.wins[0].fullScreen.on, p.full)
	}
	p.windows[second.kind].spec.LeftFullScreen()
	if second.fullScreen.on {
		t.Error("still in full screen after the window left it")
	}

	h := web.Host
	a.in(second, a.openManager)
	a.connectFromManager(h)
	if selectedIn(second) == nil || selectedIn(second).Host != h || len(a.wins[0].sessions) != 1 {
		t.Fatalf("second rows %q, first rows %q", rowsOf(second), rowsOf(a.wins[0]))
	}
	if p.focused[len(p.focused)-1] != second.kind {
		t.Errorf("focused %v", p.focused)
	}
	p.until(t, "the session to fail", func() bool { return selectedIn(second).status != statusConnecting })

	p.userClose(second.kind)
	p.until(t, "the window to close", func() bool { return !a.windowOpen(second.kind) })
	a.connectFromManager(h)
	if got := rowsOf(a.wins[0]); !slices.Equal(got, []string{"web-1", "web-1"}) {
		t.Errorf("first rows %q", got)
	}
	_ = db
	p.until(t, "the sessions to fail", func() bool {
		return !slices.ContainsFunc(a.sessions, func(s *Session) bool { return s.status == statusConnecting })
	})
}

// "Open in new window" on a saved connection, on the Connections page
// and in the manager, opens a new window and connects it there; with
// several chosen in the manager, they all open in the one new window.
func TestOpenInNewWindow(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		t.Run(lang, func(t *testing.T) {
			a, p, tt := connPageApp(t, lang)
			t.Cleanup(a.CloseAll)
			unreachable(a)
			a.NewTab()
			tt.Frame()
			connMenu(t, tt, "raspberry", locales.OpenInNewWindow())
			if len(a.wins) != 2 {
				t.Fatalf("%d windows", len(a.wins))
			}
			first, second := a.wins[0], a.wins[1]
			if got := rowsOf(second); !slices.Equal(got, []string{"raspberry"}) || selectedIn(second).status != statusConnecting && selectedIn(second).status != statusFailed {
				t.Fatalf("second window rows %q", got)
			}
			if len(first.sessions) != 1 || !selectedIn(first).isNewTab() || first.left.page != leftConnections {
				t.Errorf("first window: rows %q, page %d", rowsOf(first), first.left.page)
			}
			if second.left.page != leftSessions {
				t.Errorf("the new window shows page %d", second.left.page)
			}
			two := p.show(t, second.kind)
			two.Frame()
			if !two.HasText("raspberry") {
				t.Errorf("texts %q", two.Texts())
			}

			// From the manager, opened from the second window, beside it,
			// with the connections chosen.
			a.in(second, a.openManager)
			mt := p.show(t, WindowManager)
			mt.Frame()
			mt.Advance(time.Second)
			x, y := rowCenter(t, mt, "web-1")
			mt.ClickAt(x, y)
			mt.Frame()
			x, y = rowCenter(t, mt, "vps")
			mt.ClickAtWith(ui.Cmd, x, y)
			mt.Frame()
			mt.RightClickAt(rowCenter(t, mt, "vps"))
			mt.Frame()
			if err := mt.ChooseMenuItem(locales.OpenInNewWindow()); err != nil {
				t.Fatalf("%v; menu %q", err, mt.Menu())
			}
			if len(a.wins) != 3 {
				t.Fatalf("%d windows", len(a.wins))
			}
			third := a.wins[2]
			if got := rowsOf(third); !slices.Equal(got, []string{"web-1", "vps"}) {
				t.Errorf("third window rows %q", got)
			}
			if p.windows[third.kind].spec.Parent != second.kind || a.windowOpen(WindowManager) {
				t.Errorf("parent %q, manager open %v", p.windows[third.kind].spec.Parent, a.windowOpen(WindowManager))
			}
			p.until(t, "the sessions to fail", func() bool {
				return !slices.ContainsFunc(a.everySession(), func(s *Session) bool { return s.status == statusConnecting })
			})
		})
	}
}

// The two windows of the issue's mockup, in English and Chinese: web-1
// moved to a window of its own, and the row menu that moves a session.
func TestSessionWindowScreenshots(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		t.Run(lang, func(t *testing.T) {
			a, p, tt, web := readmeApp(t, lang)
			for _, s := range slices.Clone(a.sessions) {
				if s.Host.Name == "backup" {
					a.closeSession(s)
				}
			}
			tt.Frame()
			a.moveToWindow(web, nil)
			second := a.wins[1]
			two := p.show(t, second.kind)
			two.Frame()
			tt.Frame()
			for _, want := range []string{"db-1", "staging", locales.SessionsTitle(2)} {
				if !tt.HasText(want) {
					t.Errorf("first window: no %q", want)
				}
			}
			for _, want := range []string{"web-1", "docker-compose.yml", locales.SessionsTitle(1)} {
				if !two.HasText(want) {
					t.Errorf("second window: no %q", want)
				}
			}
			saveShot(t, tt, "session-window-first-"+lang+".png")
			saveShot(t, two, "session-window-second-"+lang+".png")

			// The menu, drawn in the window as a popover.
			mt := ui.NewTester(func(c *ui.Context) {
				c.SetMenuPresentation(ui.PopoverMenus)
				a.View(c)
			}, 1280, 820)
			mt.SetScale(2)
			mt.SetLocale(lang)
			mt.Frame()
			mt.RightClickAt(rowCenter(t, mt, "db-1"))
			mt.Frame()
			menu := mt.Menu()
			if !slices.Contains(menu, locales.MoveToNewWindow()) || !slices.Contains(menu, locales.MoveToWindow()) {
				t.Errorf("menu %q", menu)
			}
			if !strings.Contains(a.windowLabel(second), "web-1") {
				t.Errorf("label %q", a.windowLabel(second))
			}
			saveShot(t, mt, "session-window-menu-"+lang+".png")
			mt.CloseMenu()
		})
	}
}
