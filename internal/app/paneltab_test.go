package app

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"finallyshell/internal/config"
	"finallyshell/internal/monitor"
	"finallyshell/internal/sshtest"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"
)

// rowNames is the session list as its rows' text: "web-1", and a panel
// row as "web-1 | Network".
func rowNames(a *App) []string {
	var out []string
	for _, s := range a.sessions {
		out = append(out, listLabel(s))
	}
	return out
}

// panelApp is two connected sessions, web-1 with a terminal and db-1,
// web-1 selected on the Processes tab, on fake processes.
func panelApp(t *testing.T) (*App, *fakePlatform, *ui.Tester, *Session, *Session) {
	t.Helper()
	a, p := testApp(t)
	web := coloredSession(t, a, "web-1", 3)
	db := demoSession(a, "db-1", "10.0.0.12")
	a.active = 0
	a.processes.api = demoProcesses()
	a.bottomTab = tabProcesses
	tt := ui.NewTester(a.View, 1280, 820)
	p.tt = tt
	tt.Frame()
	return a, p, tt, web, db
}

// panelWin opens s's panel window on tab and shows it.
func panelWin(t *testing.T, a *App, p *fakePlatform, s *Session, tab int) (*Session, *ui.Tester) {
	t.Helper()
	a.openPanelWindow(s, tab)
	panel := a.panelRowOf(s)
	if panel == nil {
		t.Fatal("no panel row")
	}
	wt := p.show(t, panelKind(panel))
	wt.Frame()
	return panel, wt
}

// Maximize shows the panel in place of the terminal, a state of the
// session: the list stays as it is.
func TestPanelMaximize(t *testing.T) {
	a, p, tt, web, db := panelApp(t)
	termColor := tt.Image().RGBAAt(termSpotX, termSpotY)
	if _, ok := tt.Find(locales.RestorePanel()); ok {
		t.Fatal("Restore panel before it is maximized")
	}
	if err := tt.Click(locales.MaximizePanel()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got, want := rowNames(a), []string{"web-1", "db-1"}; !slices.Equal(got, want) || a.current() != web {
		t.Fatalf("rows %q, active %d", got, a.active)
	}
	if !web.panelMax || db.panelMax || len(p.windows) != 0 {
		t.Fatalf("maximized: web %v, db %v, windows %d", web.panelMax, db.panelMax, len(p.windows))
	}
	p.until(t, "the processes", func() bool { return web.procs.loaded })
	tt.Frame()
	// The panel alone, at the top of the main area: no terminal, no
	// collapse button, and the button restores.
	if r, ok := tt.Find(locales.RestorePanel()); !ok || r.Y > 40 {
		t.Errorf("the panel's tab row at %+v, %v", r, ok)
	}
	if tt.Image().RGBAAt(termSpotX, termSpotY) == termColor {
		t.Error("the terminal shows under a maximized panel")
	}
	for _, want := range []string{"java", "7 processes", "IP web-1.example", locales.OpenPanelWindow()} {
		if !tt.HasText(want) {
			t.Errorf("missing %q; texts %q", want, tt.Texts())
		}
	}
	for _, not := range []string{locales.MaximizePanel(), locales.HidePanel()} {
		if _, ok := tt.Find(not); ok {
			t.Errorf("%q on a maximized panel", not)
		}
	}
	if !tt.HasText("Sessions (2)") {
		t.Errorf("texts %q", tt.Texts())
	}
	saveShot(t, tt, "panel-maximized-en.png")
	p.SetLocale("zh-Hans")
	tt.Frame()
	if _, ok := tt.Find("还原面板"); !ok {
		t.Errorf("Chinese: %q", tt.Texts())
	}
	saveShot(t, tt, "panel-maximized-zh-Hans.png")
	p.SetLocale("en")

	// The other session is as it was; back on this one, still maximized.
	a.active = 1
	tt.Frame()
	if _, ok := tt.Find(locales.MaximizePanel()); !ok || tt.Image().RGBAAt(termSpotX, termSpotY) == tt.Image().RGBAAt(4, 4) {
		t.Errorf("db-1 maximized too; texts %q", tt.Texts())
	}
	a.active = 0
	tt.Frame()
	if _, ok := tt.Find(locales.RestorePanel()); !ok {
		t.Error("web-1 lost its maximized panel")
	}

	// Full screen shows the terminal alone, and leaves the state.
	a.setFullScreen(true)
	tt.Frame()
	if tt.HasText(locales.TabProcesses()) || !a.terminalLive() {
		t.Errorf("full screen: texts %q", tt.Texts())
	}
	a.setFullScreen(false)
	tt.Frame()

	// The pane keys and the panel's shortcut wait for the terminal.
	k := a.shortcut(scBottomPanel)
	tt.Key(k.Mods, k.Key)
	tt.Frame()
	if a.bottomHidden {
		t.Error("the shortcut collapsed a maximized panel")
	}

	if err := tt.Click(locales.RestorePanel()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if web.panelMax || tt.Image().RGBAAt(termSpotX, termSpotY) != termColor {
		t.Error("Restore panel left the terminal hidden")
	}
	if got := rowNames(a); !slices.Equal(got, []string{"web-1", "db-1"}) {
		t.Errorf("rows %q", got)
	}
}

// The panel in a window of its own: its row in the list, the terminal
// alone in the main window, and the window's own tab and title.
func TestPanelWindow(t *testing.T) {
	a, p, tt, web, db := panelApp(t)
	termColor := tt.Image().RGBAAt(termSpotX, termSpotY)
	// inList checks that the session list shows the panel row's name.
	inList := func(name string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(name)
		if !ok || r.X > a.sideWidth || r.X < panelIndent {
			t.Errorf("%s at %+v, not in the list", name, r)
		}
		return r
	}
	web.panelMax = true
	tt.Frame()
	if err := tt.Click(locales.OpenPanelWindow()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got, want := rowNames(a), []string{"web-1", "web-1 | Processes", "db-1"}; !slices.Equal(got, want) {
		t.Fatalf("rows %q, want %q", got, want)
	}
	panel := a.sessions[1]
	kind := panelKind(panel)
	if a.current() != web || web.panelMax || panel.panelOf != web || panel.panelTab != tabProcesses || panel.Host != nil {
		t.Fatalf("active %d, maximized %v, panel of %v on tab %d", a.active, web.panelMax, panel.panelOf, panel.panelTab)
	}
	w := p.windows[kind]
	if w == nil || !a.windowOpen(kind) || !w.spec.TopLevel || !w.spec.OwnKeys || w.spec.Modal || w.spec.Title() != "web-1 | Processes" {
		t.Fatalf("window %+v", w)
	}

	// The main window: the terminal alone, with the row in the list.
	if tt.Image().RGBAAt(termSpotX, termSpotY) != termColor {
		t.Error("no terminal in the main window")
	}
	for _, not := range []string{locales.MaximizePanel(), locales.OpenPanelWindow(), locales.TabNetwork(), locales.HidePanel()} {
		if _, ok := tt.Find(not); ok {
			t.Errorf("%q in the main window while the panel is in its window", not)
		}
	}
	inList("Processes")
	if !tt.HasText("Sessions (2)") || a.sessionCount() != 2 || a.liveSessions() != 2 {
		t.Errorf("count %d, live %d; texts %q", a.sessionCount(), a.liveSessions(), tt.Texts())
	}
	saveShot(t, tt, "panel-window-main-en.png")

	// The window: the panel on its session, polling whatever the main
	// window draws.
	wt := p.show(t, kind)
	wt.Frame()
	p.until(t, "the processes", func() bool { return web.procs.loaded })
	for range 3 {
		tt.Frame()
	}
	wt.Frame()
	if web.procs.poll.run == nil || web.procs.poll.run.frame != panel {
		t.Fatal("the main window's frames stopped the window's poll")
	}
	for _, want := range []string{"java", "7 processes"} {
		if !wt.HasText(want) {
			t.Errorf("missing %q in the window; texts %q", want, wt.Texts())
		}
	}
	for _, not := range []string{locales.MaximizePanel(), locales.OpenPanelWindow(), locales.RestorePanel(), locales.HidePanel()} {
		if _, ok := wt.Find(not); ok {
			t.Errorf("%q in the panel window", not)
		}
	}
	saveShot(t, wt, "panel-window-en.png")

	// Its tab is its own: the row and the title follow it.
	if err := wt.Click(locales.TabNetwork()); err != nil {
		t.Fatal(err)
	}
	wt.Frame()
	tt.Frame()
	if panel.panelTab != tabNetwork || a.bottomTab != tabProcesses || w.title != "web-1 | Network" {
		t.Errorf("panel on %d, session on %d, title %q", panel.panelTab, a.bottomTab, w.title)
	}
	inList("Network")
	if web.procs.poll.run != nil {
		t.Error("the Processes poll runs on the Network tab")
	}
	// The side panel's process list shows the window's Processes tab.
	if err := tt.Click("mysqld"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if panel.panelTab != tabProcesses || a.current() != web || !slices.Equal(p.focused, []WindowKind{kind}) {
		t.Errorf("after the side panel's click: tab %d, active %d, focused %v", panel.panelTab, a.active, p.focused)
	}

	// A click on the row brings the window to the front, and selects
	// nothing; the keys and Ctrl+Tab go over it.
	r := inList("Processes")
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	if a.current() != web || len(p.focused) != 2 || p.focused[1] != kind {
		t.Errorf("after a click on the row: active %d, focused %v", a.active, p.focused)
	}
	a.cycle(1)
	if a.current() != db {
		t.Errorf("next tab selected %d", a.active)
	}
	a.cycle(-1)
	if a.current() != web {
		t.Errorf("previous tab selected %d", a.active)
	}
	a.active = 1
	a.leavePanelRow(0)
	if a.current() != db {
		t.Errorf("Down over the panel row selected %d", a.active)
	}
	a.active = 1
	a.leavePanelRow(2)
	if a.current() != web {
		t.Errorf("Up over the panel row selected %d", a.active)
	}
	tt.Frame()

	// The row's menu shows the window or closes it.
	tt.RightClickAt(r.X+r.W/2, r.Y+r.H/2)
	if got, want := tt.Menu(), []string{locales.ShowPanelWindow(), "-", locales.Close()}; !slices.Equal(got, want) {
		t.Errorf("menu %q, want %q", got, want)
	}
	if err := tt.ChooseMenuItem(locales.ShowPanelWindow()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(p.focused) != 3 {
		t.Errorf("Show window focused %v", p.focused)
	}
	// Opening it again brings it to the front too.
	a.openPanelWindow(web, tabFiles)
	if len(a.sessions) != 3 || len(p.windows) != 1 || len(p.focused) != 4 || panel.panelTab != tabProcesses {
		t.Fatalf("rows %q, windows %d, focused %v", rowNames(a), len(p.windows), p.focused)
	}

	// Closing the window brings the panel back, and stops its polls.
	wt.Frame()
	if web.procs.poll.run == nil {
		t.Fatal("no poll in the window")
	}
	if !p.userClose(kind) {
		t.Fatal("the window did not close")
	}
	if web.procs.poll.run != nil {
		t.Error("the closed window's poll runs on")
	}
	tt.Frame()
	if got := rowNames(a); !slices.Equal(got, []string{"web-1", "db-1"}) || a.current() != web || a.windowOpen(kind) {
		t.Fatalf("after closing the window: rows %q, active %d", got, a.active)
	}
	if _, ok := tt.Find(locales.MaximizePanel()); !ok {
		t.Error("the panel did not come back")
	}

	// The row's close button closes the window; nothing disconnects.
	a.active = 1
	panel, _ = panelWin(t, a, p, db, tabFiles)
	tt.Frame()
	if got := rowNames(a); !slices.Equal(got, []string{"web-1", "db-1", "db-1 | Files"}) || a.current() != db {
		t.Fatalf("rows %q, active %d", got, a.active)
	}
	a.closeSession(panel)
	tt.Frame()
	if got := rowNames(a); !slices.Equal(got, []string{"web-1", "db-1"}) || a.current() != db || db.status != statusConnected || len(p.windows) != 0 {
		t.Errorf("after closing the row: rows %q, active %d, status %v, windows %d", got, a.active, db.status, len(p.windows))
	}

	// Closing the session closes its window, and only that session.
	panelWin(t, a, p, web, tabFiles)
	a.closeSession(web)
	tt.Frame()
	if got := rowNames(a); !slices.Equal(got, []string{"db-1"}) || a.current() != db || len(p.windows) != 0 {
		t.Errorf("after closing web-1: rows %q, active %d, windows %d", got, a.active, len(p.windows))
	}
	if db.status != statusConnected {
		t.Error("db-1 disconnected")
	}
}

// The dialogs of a panel show in the window that shows the panel.
func TestPanelWindowDialogs(t *testing.T) {
	a, p, tt, web, db := panelApp(t)
	_, wt := panelWin(t, a, p, web, tabNetwork)
	a.openTraceDialog(web, "1.1.1.1")
	tt.Frame()
	wt.Frame()
	if tt.HasText(locales.TracePlaceholder()) || !wt.HasText(locales.TracePlaceholder()) {
		t.Errorf("web-1's dialog: main %v, window %v", tt.HasText(locales.TracePlaceholder()), wt.HasText(locales.TracePlaceholder()))
	}
	a.openTraceDialog(db, "1.1.1.1")
	a.active = 1
	for range 3 { // the window's dialog closes over a frame or two
		tt.Frame()
		wt.Frame()
	}
	if !tt.HasText(locales.TracePlaceholder()) || wt.HasText(locales.TracePlaceholder()) {
		t.Errorf("db-1's dialog: main %v, window %v", tt.HasText(locales.TracePlaceholder()), wt.HasText(locales.TracePlaceholder()))
	}
	a.network.dlg = nil

	// "Put in the command bar" from the window shows the session in the
	// main window, and restores a maximized panel there.
	a.active = 1
	web.panelMax = true
	put := false
	ui.NewTester(func(c *ui.Context) {
		if !put {
			put = true
			a.drawing = a.panelRowOf(web)
			a.putInBar(c, web, "uptime")
			a.drawing = nil
		}
	}, 10, 10).Frame()
	if a.current() != web || web.panelMax || web.bar.text != "uptime" || !slices.Contains(p.focused, WindowMain) {
		t.Errorf("active %d, bar %q, focused %v", a.active, web.bar.text, p.focused)
	}
}

// A session takes its panel row along as it is dragged; a panel row
// does not move alone, and a drop between them goes below the panel
// row.
func TestPanelRowMoves(t *testing.T) {
	a, _ := testApp(t)
	x := demoSession(a, "x", "1")
	y := demoSession(a, "y", "2")
	z := demoSession(a, "z", "3")
	a.active = 0
	a.openPanelWindow(x, tabNetwork)
	check := func(what string, want ...string) {
		t.Helper()
		if got := rowNames(a); !slices.Equal(got, want) {
			t.Errorf("%s: rows %q, want %q", what, got, want)
		}
		if a.current() != x {
			t.Errorf("%s: selected %d", what, a.active)
		}
	}
	check("opened", "x", "x | Network", "y", "z")
	a.moveSessions([]int{0}, 4)
	check("x to the end", "y", "z", "x", "x | Network")
	a.moveSessions([]int{3}, 0)
	check("the panel row alone", "y", "z", "x", "x | Network")
	a.moveSessions([]int{0}, 3) // between x and its panel row
	check("y between x and its panel row", "z", "x", "x | Network", "y")
	a.moveSessions([]int{1}, 0)
	check("x to the top", "x", "x | Network", "z", "y")
	a.moveSessions([]int{0}, 1) // onto its own panel row
	check("x before its panel row", "x", "x | Network", "z", "y")
	a.moveSessions([]int{2, 3}, 0)
	check("two to the top", "z", "y", "x", "x | Network")
	_, _ = y, z
}

// Dragging a session's row in the list moves its panel row with it.
func TestPanelRowDrag(t *testing.T) {
	a, p := testApp(t)
	x := demoSession(a, "alpha", "1")
	demoSession(a, "bravo", "2")
	a.active = 0
	a.openPanelWindow(x, tabFiles)
	tt := ui.NewTester(a.View, 1280, 820)
	p.tt = tt
	tt.Frame()
	fx, fy := rowCenter(t, tt, "alpha")
	_, by := rowCenter(t, tt, "bravo")
	dragTo(tt, fx, fy, fx, by+14)
	if got, want := rowNames(a), []string{"bravo", "alpha", "alpha | Files"}; !slices.Equal(got, want) {
		t.Errorf("rows %q, want %q", got, want)
	}
	// The panel row alone does not move.
	_, py := rowCenter(t, tt, "Files")
	_, ty := rowCenter(t, tt, "bravo")
	dragTo(tt, fx, py, fx, ty-14)
	if got, want := rowNames(a), []string{"bravo", "alpha", "alpha | Files"}; !slices.Equal(got, want) {
		t.Errorf("after dragging the panel row: rows %q, want %q", got, want)
	}
}

// A panel row is no session: quitting asks about the sessions only, and
// ends each once.
func TestPanelRowQuit(t *testing.T) {
	a, p := testApp(t)
	x := demoSession(a, "x", "1")
	a.openPanelWindow(x, tabFiles)
	if a.liveSessions() != 1 || a.sessionCount() != 1 {
		t.Fatalf("live %d, count %d", a.liveSessions(), a.sessionCount())
	}
	p.answer = false
	if a.QuitRequested() {
		t.Fatal("quit without asking")
	}
	p.until(t, "the question", func() bool { return !a.askingQuit })
	q := p.questions()
	if len(q) != 1 || !strings.Contains(q[0].Detail, locales.ConfirmQuitBody(1)) {
		t.Errorf("asked %+v", q)
	}
	a.sessions[0].status = statusClosed
	if !a.QuitRequested() {
		t.Error("asked with no session open")
	}
}

// recordingProcesses is fakeProcesses that keeps the connections it was
// asked over.
type recordingProcesses struct {
	*fakeProcesses
	mu      sync.Mutex
	clients []*ssh.Client
}

func (r *recordingProcesses) list(ctx context.Context, client *ssh.Client, l *monitor.ProcessLister) ([]monitor.Process, error) {
	r.mu.Lock()
	r.clients = append(r.clients, client)
	r.mu.Unlock()
	return r.fakeProcesses.list(ctx, client, l)
}

func (r *recordingProcesses) asked() []*ssh.Client {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.clients)
}

// The panel window's files and processes are its session's, over its
// connection: browsing in the window shows in the main window once the
// panel is back.
func TestPanelWindowSharesConnection(t *testing.T) {
	home := t.TempDir()
	for _, d := range []string{"etc", "srv/www"} {
		os.MkdirAll(filepath.Join(home, d), 0o755)
	}
	os.WriteFile(filepath.Join(home, "srv/www/index.html"), []byte("hi"), 0o644)
	srv := sshtest.StartSFTP(t, home)
	a, p := testApp(t)
	procs := &recordingProcesses{fakeProcesses: demoProcesses()}
	a.processes.api = procs
	h := &config.Host{ID: "web", Name: "web-1", Addr: srv.Host, Port: srv.Port, User: "tester", Auth: config.AuthPassword}
	a.hosts.Add(h)
	a.passwords[h.ID] = sshtest.Password
	tt := ui.NewTester(a.View, 1280, 820)
	p.tt = tt
	a.openSession(h)
	s := a.current()
	p.until(t, "the files", func() bool {
		if s.hostKeyQ != nil {
			s.hostKeyQ.Answer <- true
			s.hostKeyQ = nil
		}
		return s.status == statusFailed || s.files.cwd == home && !s.files.loading
	})
	if s.status != statusConnected {
		t.Fatal(describeError(s.err))
	}
	t.Cleanup(a.CloseAll)

	// Files: the window browses the session's folder, and the main
	// window then shows where it went.
	if err := tt.Click(locales.OpenPanelWindow()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	panel := a.panelRowOf(s)
	if panel == nil || panel.panelTab != tabFiles {
		t.Fatalf("no panel row on Files: %q", rowNames(a))
	}
	wt := p.show(t, panelKind(panel))
	wt.Frame()
	if !wt.HasText("srv") {
		t.Fatalf("the window does not list the folder; texts %q", wt.Texts())
	}
	a.openDir(s, path.Join(home, "srv/www"))
	p.until(t, "srv/www", func() bool { return s.files.cwd == path.Join(home, "srv/www") && !s.files.loading })
	wt.Frame()
	if !wt.HasText("index.html") {
		t.Errorf("the window does not list srv/www; texts %q", wt.Texts())
	}
	if err := wt.Click(locales.ParentFolder()); err != nil {
		t.Fatal(err)
	}
	p.until(t, "srv", func() bool { return s.files.cwd == path.Join(home, "srv") && !s.files.loading })

	// Processes: read over the session's connection, while the window
	// shows them.
	if err := wt.Click(locales.TabProcesses()); err != nil {
		t.Fatal(err)
	}
	wt.Frame()
	p.until(t, "the processes", func() bool { return s.procs.loaded })
	wt.Frame()
	asked := procs.asked()
	if len(asked) == 0 || slices.ContainsFunc(asked, func(c *ssh.Client) bool { return c != s.client }) {
		t.Errorf("read over %v, want the session's %p", asked, s.client)
	}
	if !wt.HasText("java") || s.procs.poll.run == nil {
		t.Errorf("polling %v; texts %q", s.procs.poll.run != nil, wt.Texts())
	}
	if panel.procs.poll.run != nil || panel.sftp != nil || panel.client != nil {
		t.Error("the panel row has a connection of its own")
	}

	// Reconnecting the session keeps the window, which then reads the
	// new connection.
	old := s.client
	a.reconnect(s)
	p.until(t, "the new connection", func() bool {
		if s.hostKeyQ != nil {
			s.hostKeyQ.Answer <- true
			s.hostKeyQ = nil
		}
		return s.status == statusConnected && s.client != nil && s.client != old
	})
	if a.current() != s || a.panelRowOf(s) != panel || !a.windowOpen(panelKind(panel)) {
		t.Fatal("the panel window went with the reconnect")
	}
	p.until(t, "a read on the new connection", func() bool {
		wt.Frame()
		asked := procs.asked()
		return asked[len(asked)-1] == s.client
	})

	// The window closed, the main window shows the folder it went to.
	p.userClose(panelKind(panel))
	a.bottomTab = tabFiles
	p.until(t, "the files again", func() bool { return s.files.cwd != "" && !s.files.loading })
	tt.Frame()
	if a.current() != s || !tt.HasText(locales.MaximizePanel()) {
		t.Errorf("the panel did not come back; texts %q", tt.Texts())
	}
}

// The panel window and its row in both languages, on the Network and
// the Processes tabs: the frames SHOT_DIR keeps.
func TestPanelWindowScreenshots(t *testing.T) {
	a, p, s, _, _, tt := networkApp(t)
	demoSession(a, "db-1", "10.0.0.12")
	a.processes.api = demoProcesses()
	if err := tt.Click(locales.GeoDownload()); err != nil {
		t.Fatal(err)
	}
	p.until(t, "the data", func() bool { return a.locationsShown() })
	a.geoNotNow(true)
	a.openNetTab(s, netGroup(t, s, "0.0.0.0:80"))
	tt.Frame()
	saveShot(t, tt, "panel-buttons-en.png")
	if err := tt.Click(locales.OpenPanelWindow()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got, want := rowNames(a), []string{"web-1", "web-1 | Network", "db-1"}; !slices.Equal(got, want) {
		t.Fatalf("rows %q, want %q", got, want)
	}
	panel := a.panelRowOf(s)
	wt := p.show(t, panelKind(panel))
	for _, lang := range []string{"en", "zh-Hans"} {
		a.setLanguage(lang)
		panel.panelTab = tabNetwork
		tt.Frame()
		wt.Frame()
		if lang == "zh-Hans" && (!wt.HasText("网络") || listLabel(panel) != "web-1 | 网络") {
			t.Errorf("Chinese: %q; texts %q", listLabel(panel), wt.Texts())
		}
		saveShot(t, wt, "panel-window-network-"+lang+".png")
		saveShot(t, tt, "panel-window-main-"+lang+".png")
		panel.panelTab = tabProcesses
		wt.Frame()
		p.until(t, "the processes", func() bool { return s.procs.loaded })
		s.procs.pid = 7267
		wt.Frame()
		saveShot(t, wt, "panel-window-processes-"+lang+".png")
	}
	a.setLanguage("en")
}

// A panel row is not renamed: it is named after its session, whose new
// name its text form and its window's title then read.
func TestPanelRowRename(t *testing.T) {
	a, tt, _ := renameApp(t)
	alpha := a.sessions[0]
	a.active = 0
	a.openPanelWindow(alpha, tabNetwork)
	tt.Frame()
	x, y := rowCenter(t, tt, locales.TabNetwork())
	if x > a.sideWidth {
		t.Fatalf("Network at %v, not in the list", x)
	}
	tt.RightClickAt(x, y)
	if menu := tt.Menu(); slices.Contains(menu, locales.Rename()) || !slices.Contains(menu, locales.ShowPanelWindow()) {
		t.Errorf("panel row's menu %q", menu)
	}
	tt.CloseMenu()

	renameFromMenu(t, tt, alpha)
	tt.Type("build\n")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if alpha.label() != "build" || listLabel(a.sessions[1]) != "build | Network" {
		t.Errorf("label %q, panel row %q", alpha.label(), listLabel(a.sessions[1]))
	}
}
