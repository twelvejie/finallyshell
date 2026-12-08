package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"finallyshell/internal/config"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// namedArrangements are the arrangements the main window's behaviors
// are tried in: the presets, the session list in the right column, and
// the monitor and the session list both on the right.
var namedArrangements = []struct {
	name string
	l    arrangement
}{
	{"default", defaultArrangement},
	{"session list on top", arrangement{slotLeftBottom, slotLeftTop, slotUnderTerminal}},
	{"panel on the right", arrangement{slotLeftTop, slotLeftBottom, slotRightBottom}},
	{"monitor on the right", arrangement{slotRightTop, slotLeftBottom, slotUnderTerminal}},
	{"session list on the right", arrangement{slotLeftTop, slotRightTop, slotUnderTerminal}},
	{"session list over the panel on the right", arrangement{slotLeftTop, slotRightTop, slotRightBottom}},
	{"everything on the right", arrangement{slotRightTop, slotRightBottom, slotUnderTerminal}},
}

// useArrangement puts a's window into l, as the Layout page does.
func useArrangement(a *App, tt *ui.Tester, l arrangement) {
	a.setLayout(l)
	tt.Frame()
}

// arrangeApp is the main window, winW by winH, with two connected
// sessions, in l.
func arrangeApp(t *testing.T, l arrangement) (*App, *fakePlatform, *ui.Tester) {
	t.Helper()
	a, p := testApp(t)
	demoSession(a, "web-1", "45.56.78.90")
	demoSession(a, "db-1", "10.0.0.12")
	a.active = 0
	tt := ui.NewTester(a.View, winW, winH)
	p.tt = tt
	tt.Frame()
	useArrangement(a, tt, l)
	return a, p, tt
}

// The panel hides, maximizes and opens in a window of its own wherever
// it is, the other blocks staying where they are; Close all is in the
// session list's blank area wherever that is.
func TestArrangementPanelAndCloseAll(t *testing.T) {
	for _, na := range namedArrangements {
		t.Run(na.name, func(t *testing.T) {
			a, p, tt := arrangeApp(t, na.l)
			checkMainShows(t, a, tt, na.l)

			// Hide, then show.
			if err := tt.Click(locales.HidePanel()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !a.bottomHidden {
				t.Fatal("not hidden")
			}
			for _, b := range []block{blockMonitor, blockSessions} {
				side, _, ok := mainSide(t, a, tt, blockAnchors(a)[b])
				if !ok || side != column(na.l[b]) {
					t.Errorf("hidden panel: %s in column %d (shown %v)", blockName(b), side, ok)
				}
			}
			if _, ok := tt.Find(locales.ShowPanel()); !ok {
				if _, ok := tt.Access(locales.ShowPanel()); !ok {
					t.Errorf("no Show panel; texts %q", tt.Texts())
				}
			}
			if r, ok := tt.Access(locales.ShowPanel()); ok {
				tt.ClickAt(center(r.Bounds))
			}
			tt.Frame()
			if a.bottomHidden {
				t.Fatal("still hidden")
			}
			checkMainShows(t, a, tt, na.l)

			// Maximize: the panel in place of the terminal, the other
			// blocks where they were.
			if err := tt.Click(locales.MaximizePanel()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !a.panelMaximized() {
				t.Fatal("not maximized")
			}
			for _, b := range []block{blockMonitor, blockSessions} {
				side, _, ok := mainSide(t, a, tt, blockAnchors(a)[b])
				if !ok || side != column(na.l[b]) {
					t.Errorf("maximized: %s in column %d (shown %v)", blockName(b), side, ok)
				}
			}
			if side, _, ok := mainSide(t, a, tt, locales.TabTransfers()); !ok || side != 0 {
				t.Errorf("maximized: the panel in column %d (shown %v)", side, ok)
			}
			if err := tt.Click(locales.RestorePanel()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			checkMainShows(t, a, tt, na.l)

			// A window of its own: the main window shows the terminal
			// where the panel was, and the other blocks where they were.
			if err := tt.Click(locales.OpenPanelWindow()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			row := a.panelRowOf(a.sessions[0])
			if row == nil || !a.windowOpen(panelKind(row)) {
				t.Fatal("no panel window")
			}
			if _, ok := tt.Find(locales.TabTransfers()); ok {
				t.Error("the panel still in the main window")
			}
			for _, b := range []block{blockMonitor, blockSessions} {
				side, _, ok := mainSide(t, a, tt, blockAnchors(a)[b])
				if !ok || side != column(na.l[b]) {
					t.Errorf("panel window: %s in column %d (shown %v)", blockName(b), side, ok)
				}
			}
			a.closeSession(row)
			_ = p
			tt.Frame()
			checkMainShows(t, a, tt, na.l)

			// The session list's other page, and back, where it is; its
			// header's buttons with it.
			if err := tt.Click(locales.ConnectionsPage()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if a.left.page != leftConnections {
				t.Fatal("not on the connections page")
			}
			if side, _, ok := mainSide(t, a, tt, locales.ConnectionsPage()); !ok || side != column(na.l[blockSessions]) {
				t.Errorf("connections page in column %d (shown %v)", side, ok)
			}
			if r, ok := tt.Access(locales.NewConnection()); !ok || a.layoutNow(winW, winH).leftW < r.Bounds.X && column(na.l[blockSessions]) == -1 {
				t.Errorf("New connection %+v", r)
			}
			if err := tt.Click(locales.SessionsTitle(a.sessionCount())); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if a.left.page != leftSessions {
				t.Fatal("not back on the sessions page")
			}

			// Full screen shows the terminal alone, and the layout after.
			a.setFullScreen(true)
			tt.Frame()
			if _, ok := tt.Find("IP 45.56.78.90"); ok {
				t.Error("the monitor in full screen")
			}
			a.setFullScreen(false)
			checkMainShows(t, a, tt, na.l)

			// Close all, from the session list's blank area.
			closeAllFromBlank(t, a, tt)
			if len(a.sessions) != 0 {
				t.Errorf("%d sessions after Close all", len(a.sessions))
			}
		})
	}
}

// The dividers of every column and the terminal resize by the mouse
// and go back with a double click, in every arrangement; a swap keeps
// them where they were.
func TestArrangementDividers(t *testing.T) {
	for _, na := range namedArrangements {
		t.Run(na.name, func(t *testing.T) {
			a, _, tt := arrangeApp(t, na.l)
			const y = 300
			room := float32(winH - 1)
			type divider struct {
				name  string
				find  func() (float32, float32)
				by    float32 // the drag, along the divider's axis
				vert  bool
				size  func() float32
				reset float32
				want  func(before float32) float32
			}
			var ds []divider
			if na.l.inColumn(-1) {
				ds = append(ds, divider{
					name: "left column", by: 40, size: func() float32 { return a.sideWidth }, reset: defaultSideWidth,
					find: func() (float32, float32) { return handleNear(t, tt, a.sideWidth-20, y, 0.5, 0, ui.CursorResizeEW) },
					want: func(b float32) float32 { return b + 40 },
				})
			}
			if na.l.inColumn(1) {
				ds = append(ds, divider{
					name: "right column", by: -40, size: func() float32 { return a.rightWidth }, reset: defaultRightWidth,
					find: func() (float32, float32) {
						return handleNear(t, tt, winW-a.rightWidth+20, y, -0.5, 0, ui.CursorResizeEW)
					},
					want: func(b float32) float32 { return b + 40 },
				})
			}
			pctDivider := func(name string, pct *float32, reset float32, x func() float32) divider {
				return divider{
					name: name, by: 40, vert: true, size: func() float32 { return *pct }, reset: reset,
					find: func() (float32, float32) { return handleNear(t, tt, x(), *pct/100*room-20, 0, 0.5, ui.CursorResizeNS) },
					want: func(b float32) float32 { return b + 40*100/room },
				}
			}
			_, lt := na.l.at(slotLeftTop)
			_, lb := na.l.at(slotLeftBottom)
			if lt && lb {
				ds = append(ds, pctDivider("left column's places", &a.monitorPct, defaultMonitorPct, func() float32 { return a.sideWidth / 2 }))
			}
			_, rt := na.l.at(slotRightTop)
			_, rb := na.l.at(slotRightBottom)
			if rt && rb {
				ds = append(ds, pctDivider("right column's places", &a.rightMonitorPct, defaultRightMonitorPct, func() float32 { return winW - a.rightWidth/2 }))
			}
			if na.l[blockPanel] == slotUnderTerminal {
				ds = append(ds, pctDivider("terminal", &a.terminalPct, defaultTerminalPct, func() float32 {
					m := a.layoutNow(winW, winH)
					left := float32(0)
					if m.hasLT || m.hasLB {
						left = m.leftW
					}
					return left + 60
				}))
			}
			for _, d := range ds {
				before := d.size()
				x, yy := d.find()
				tt.Press(x, yy)
				for i := float32(1); i <= 4; i++ {
					if d.vert {
						tt.Move(x, yy+d.by*i/4)
					} else {
						tt.Move(x+d.by*i/4, yy)
					}
				}
				if d.vert {
					tt.Release(x, yy+d.by)
				} else {
					tt.Release(x+d.by, yy)
				}
				tt.Frame()
				if got, want := d.size(), d.want(before); !near(got, want) {
					t.Errorf("%s: %v after the drag, want %v", d.name, got, want)
				}
				checkMainShows(t, a, tt, na.l)
				x, yy = d.find()
				tt.ClickAt(x, yy)
				tt.ClickAt(x, yy)
				tt.Frame()
				if got := d.size(); got != d.reset {
					t.Errorf("%s: %v after a double click, want %v", d.name, got, d.reset)
				}
				// The divider clicked has the keyboard: the arrows move it.
				key := ui.KeyRight
				if d.vert {
					key = ui.KeyDown
				}
				tt.Key(0, key)
				tt.Frame()
				if got := d.size(); got == d.reset {
					t.Errorf("%s: the arrow key did not move it", d.name)
				}
			}
			if len(ds) == 0 {
				t.Fatal("no divider")
			}
			// A swap in the column keeps its divider where it was.
			a.monitorPct, a.rightMonitorPct = 40, 70
			for _, side := range []int{-1, 1} {
				top, bottom := slotLeftTop, slotLeftBottom
				if side == 1 {
					top, bottom = slotRightTop, slotRightBottom
				}
				b, ok := a.layout.at(top)
				if _, ok2 := a.layout.at(bottom); !ok || !ok2 {
					continue
				}
				useArrangement(a, tt, a.layout.place(b, bottom))
				if a.monitorPct != 40 || a.rightMonitorPct != 70 {
					t.Errorf("swap in column %d moved the divider: %v %v", side, a.monitorPct, a.rightMonitorPct)
				}
			}
		})
	}
}

// At the window's least size, in every arrangement, the panel shown or
// hidden, every block shows, each column at least its least width and
// the terminal at least its own.
func TestArrangementsAtLeastSize(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		t.Run(lang, func(t *testing.T) { testAtLeastSize(t, lang) })
	}
}

func testAtLeastSize(t *testing.T, lang string) {
	a, p := testApp(t)
	p.SetLocale(lang)
	demoSession(a, "web-1", "45.56.78.90")
	demoSession(a, "db-1", "10.0.0.12")
	a.active = 0
	tt := ui.NewTester(a.View, minWindowW, minWindowH)
	tt.SetLocale(lang)
	p.tt = tt
	a.sideWidth, a.rightWidth = 400, 700 // wider than the window allows
	for _, l := range reachableArrangements() {
		for _, hidden := range []bool{false, true} {
			name := fmt.Sprintf("%v hidden %v", l, hidden)
			a.layout, a.bottomHidden = l, hidden
			tt.Frame()
			m := a.layoutNow(minWindowW, minWindowH)
			used := m.centerMin
			if m.hasLT || m.hasLB {
				used += m.leftW + 1
				if m.leftW < m.leftMin {
					t.Errorf("%s: left column %v", name, m.leftW)
				}
			}
			if m.hasRT || m.hasRB {
				used += m.rightW + 1
				if m.rightW < m.rightMin {
					t.Errorf("%s: right column %v", name, m.rightW)
				}
			}
			if used > minWindowW {
				t.Errorf("%s: %v DIPs needed", name, used)
			}
			anchors := blockAnchors(a)
			for b := range blockCount {
				if b == blockPanel && hidden {
					continue
				}
				r, ok := tt.Find(anchors[b])
				if !ok || r.X < 0 || r.X+8 > minWindowW || r.Y < 0 || r.Y+r.H > minWindowH {
					t.Errorf("%s: %q at %+v (shown %v)", name, anchors[b], r, ok)
				}
			}
			if l == (arrangement{slotLeftTop, slotLeftBottom, slotRightBottom}) && !hidden {
				saveShot(t, tt, "layout-least-size-"+p.locale+".png")
			}
		}
	}
}

// The right column is never drawn narrower than the panel needs once
// the panel is back in it, however the column got narrower while the
// panel was away (hidden beside another block, maximized, in its own
// window, or under the terminal) and however it comes back; a settings
// file with too narrow a column is widened too. The saved width follows.
func TestPanelBackIntoNarrowColumn(t *testing.T) {
	shared := arrangement{slotLeftTop, slotRightTop, slotRightBottom} // the session list over the panel
	// narrow drags the right column's divider as far right as it goes.
	narrow := func(t *testing.T, a *App, tt *ui.Tester) {
		t.Helper()
		const y = 300
		x, _ := handleNear(t, tt, winW-a.rightWidth+20, y, -0.5, 0, ui.CursorResizeEW)
		tt.Press(x, y)
		for i := float32(1); i <= 4; i++ {
			tt.Move(x+2000*i/4, y)
		}
		tt.Release(x+2000, y)
		tt.Frame()
		if a.rightWidth != columnMinWidth {
			t.Fatalf("width %v after the drag, want %v", a.rightWidth, columnMinWidth)
		}
	}
	check := func(t *testing.T, a *App, tt *ui.Tester) {
		t.Helper()
		tt.Frame()
		tt.Frame()
		m := a.layoutNow(winW, winH)
		if m.rightW < panelColumnMinWidth || a.rightWidth < panelColumnMinWidth {
			t.Errorf("drawn %v, kept %v: narrower than the panel's %v", m.rightW, a.rightWidth, panelColumnMinWidth)
		}
		// As drawn: the column's divider is that far from the edge.
		x, _ := handleNear(t, tt, winW-panelColumnMinWidth+20, 300, -0.5, 0, ui.CursorResizeEW)
		if w := winW - x; w < panelColumnMinWidth-1 {
			t.Errorf("the column is %v wide on screen", w)
		}
		tt.Advance(time.Second)
		tt.Frame()
		if w := config.LoadSettings().RightPanelWidth; w < panelColumnMinWidth {
			t.Errorf("saved width %v", w)
		}
	}
	hidden := func(t *testing.T, a *App, tt *ui.Tester) {
		useArrangement(a, tt, shared)
		a.setBottomPanelHidden(true)
		tt.Frame()
		narrow(t, a, tt)
	}
	cases := []struct {
		name string
		away func(t *testing.T, a *App, tt *ui.Tester)
		back func(t *testing.T, a *App, tt *ui.Tester)
	}{
		{"shown by its button", hidden, func(t *testing.T, a *App, tt *ui.Tester) {
			r, ok := tt.Access(locales.ShowPanel())
			if !ok {
				t.Fatal("no Show panel")
			}
			tt.ClickAt(center(r.Bounds))
		}},
		{"shown from the menu", hidden, func(t *testing.T, a *App, tt *ui.Tester) {
			if err := tt.RightClick(locales.TabTransfers()); err != nil {
				t.Fatal(err)
			}
			if err := tt.ChooseMenuItem(locales.ShowPanel()); err != nil {
				t.Fatal(err)
			}
		}},
		{"shown by the shortcut", hidden, func(t *testing.T, a *App, tt *ui.Tester) {
			k := a.shortcut(scBottomPanel)
			tt.Key(k.Mods, k.Key)
		}},
		{"restored after maximize", func(t *testing.T, a *App, tt *ui.Tester) {
			useArrangement(a, tt, shared)
			if err := tt.Click(locales.MaximizePanel()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			narrow(t, a, tt)
		}, func(t *testing.T, a *App, tt *ui.Tester) {
			if err := tt.Click(locales.RestorePanel()); err != nil {
				t.Fatal(err)
			}
		}},
		{"its window closed", func(t *testing.T, a *App, tt *ui.Tester) {
			useArrangement(a, tt, shared)
			a.openPanelWindow(a.sessions[0], tabFiles)
			tt.Frame()
			narrow(t, a, tt)
		}, func(t *testing.T, a *App, tt *ui.Tester) {
			a.closeSession(a.panelRowOf(a.sessions[0]))
		}},
		{"moved in by a preset", func(t *testing.T, a *App, tt *ui.Tester) {
			useArrangement(a, tt, arrangement{slotRightTop, slotLeftBottom, slotUnderTerminal})
			narrow(t, a, tt)
		}, func(t *testing.T, a *App, tt *ui.Tester) {
			a.setLayout(arrangement{slotRightTop, slotLeftBottom, slotRightBottom})
		}},
		{"moved in by a drag", func(t *testing.T, a *App, tt *ui.Tester) {
			useArrangement(a, tt, arrangement{slotLeftTop, slotRightTop, slotUnderTerminal})
			narrow(t, a, tt)
		}, func(t *testing.T, a *App, tt *ui.Tester) {
			a.placeBlock(blockPanel, slotRightBottom)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, _, tt := arrangeApp(t, defaultArrangement)
			tc.away(t, a, tt)
			tc.back(t, a, tt)
			check(t, a, tt)
		})
	}
	t.Run("settings file", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("FINALLYSHELL_DIR", dir)
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"monitorSlot":"leftTop","sessionListSlot":"rightTop","bottomPanelSlot":"rightBottom","rightPanelWidth":250}`), 0o600); err != nil {
			t.Fatal(err)
		}
		p := newFakePlatform(t)
		a := New(p)
		a.saveHosts = func(*config.Store) error { return nil }
		demoSession(a, "web-1", "45.56.78.90")
		a.active = 0
		tt := ui.NewTester(a.View, winW, winH)
		p.tt = tt
		check(t, a, tt)
	})
}
