package app

import (
	"fmt"
	"testing"

	"finallyshell/internal/config"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// layoutPageApp is the app with demo sessions, its main window drawn at
// winW by winH, and the options window open on the Layout page.
func layoutPageApp(t *testing.T, lang string) (*App, *fakePlatform, *ui.Tester, *ui.Tester) {
	t.Helper()
	a, p := testApp(t)
	p.SetLocale(lang)
	demoSession(a, "web-1", "45.56.78.90")
	demoSession(a, "db-1", "10.0.0.12")
	a.active = 0
	main := ui.NewTester(a.View, winW, winH)
	main.SetLocale(lang)
	p.tt = main
	main.Frame()
	a.openLayoutPage()
	opt := p.show(t, WindowOptions)
	opt.Frame()
	return a, p, main, opt
}

// groupRect is the box of the group named name in tt: a block, a place
// or the terminal of the thumbnail.
func groupRect(t *testing.T, tt *ui.Tester, name string) ui.Rect {
	t.Helper()
	r, ok := tt.AccessByRole(ui.RoleGroup, name)
	if !ok {
		t.Fatalf("no %q in the thumbnail", name)
	}
	return r.Bounds
}

func center(r ui.Rect) (float32, float32) { return r.X + r.W/2, r.Y + r.H/2 }

// statusText is the line above the thumbnail during a drag.
func statusText(tt *ui.Tester) string {
	for _, r := range tt.AccessAll() {
		if r.Role == ui.RoleStatus {
			return r.Name
		}
	}
	return ""
}

// dragBlock drags b in the thumbnail onto the place s, and returns what
// the line above said over it; with cancel, it presses Escape before
// letting go. shot names a frame to save over the place, "" for none.
func dragBlock(t *testing.T, tt *ui.Tester, b block, s config.Slot, cancel bool, shot string) string {
	t.Helper()
	x0, y0 := center(groupRect(t, tt, blockName(b)))
	tt.Press(x0, y0)
	tt.Move(x0+3, y0+3)
	tt.Move(x0+8, y0+8)
	tt.Frame()
	tt.Frame()
	x1, y1 := center(groupRect(t, tt, slotName(s)))
	for k := 1; k <= 4; k++ {
		f := float32(k) / 4
		tt.Move(x0+(x1-x0)*f, y0+(y1-y0)*f)
	}
	tt.Frame()
	tt.Frame()
	said := statusText(tt)
	if shot != "" {
		saveShot(t, tt, shot)
	}
	if cancel {
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
	}
	tt.Release(x1, y1)
	tt.Frame()
	tt.Frame()
	return said
}

// mainSide reports which column of the main window shows the text
// anchor (-1 left, 0 the terminal's, 1 right), and its height.
func mainSide(t *testing.T, a *App, tt *ui.Tester, anchor string) (side int, y float32, ok bool) {
	r, ok := tt.Find(anchor)
	if !ok {
		return 0, 0, false
	}
	m := a.layoutNow(winW, winH)
	x := r.X + 2
	switch {
	case (m.hasLT || m.hasLB) && x < m.leftW:
		side = -1
	case (m.hasRT || m.hasRB) && x > winW-m.rightW:
		side = 1
	}
	return side, r.Y, true
}

// blockAnchors are texts that show where each block is in the main
// window.
func blockAnchors(a *App) [blockCount]string {
	return [blockCount]string{
		blockMonitor:  "IP 45.56.78.90",
		blockSessions: locales.SessionsTitle(a.sessionCount()),
		blockPanel:    locales.TabTransfers(),
	}
}

// checkMainShows fails unless the main window shows each block where l
// puts it: in its column, above or below the other block there.
func checkMainShows(t *testing.T, a *App, tt *ui.Tester, l arrangement) {
	t.Helper()
	tt.Frame()
	m := a.layoutNow(winW, winH)
	room := float32(winH - 1)
	for b, anchor := range blockAnchors(a) {
		side, y, ok := mainSide(t, a, tt, anchor)
		if !ok {
			t.Errorf("%v: no %q in the main window", l, anchor)
			continue
		}
		s := l[b]
		if side != column(s) {
			t.Errorf("%v: %q in column %d, want %d", l, anchor, side, column(s))
		}
		bad := false
		switch s {
		case slotLeftTop:
			bad = m.hasLB && y > m.leftPct/100*room
		case slotLeftBottom:
			bad = m.hasLT && y < m.leftPct/100*room
		case slotRightTop:
			bad = m.hasRB && y > m.rightPct/100*room
		case slotRightBottom:
			bad = m.hasRT && y < m.rightPct/100*room
		case slotUnderTerminal:
			bad = y < m.termPct/100*room
		}
		if bad {
			t.Errorf("%v: %q at y %v, not in %s", l, anchor, y, s)
		}
	}
	// No column without a block.
	if !l.inColumn(-1) && (m.hasLT || m.hasLB) || !l.inColumn(1) && (m.hasRT || m.hasRB) {
		t.Errorf("%v: an empty column shows", l)
	}
}

// checkThumbShows fails unless the thumbnail draws l: each block in its
// column, to the left or right of the terminal or under it, above or
// below the block it shares its column with.
func checkThumbShows(t *testing.T, tt *ui.Tester, l arrangement) {
	t.Helper()
	tt.Frame()
	term := groupRect(t, tt, locales.LayoutTerminal()+", "+locales.LayoutFixed())
	var rects [blockCount]ui.Rect
	for b := range blockCount {
		rects[b] = groupRect(t, tt, blockName(b))
		x, y := center(rects[b])
		side := 0
		switch {
		case x < term.X:
			side = -1
		case x > term.X+term.W:
			side = 1
		}
		if side != column(l[b]) {
			t.Errorf("thumbnail of %v: %s in column %d", l, blockName(b), side)
		}
		if l[b] == slotUnderTerminal && y < term.Y+term.H {
			t.Errorf("thumbnail of %v: the panel is not under the terminal", l)
		}
	}
	for b := range blockCount {
		for o := range blockCount {
			if o != b && column(l[b]) != 0 && column(l[b]) == column(l[o]) && (l[b] == slotLeftTop || l[b] == slotRightTop) && rects[b].Y >= rects[o].Y {
				t.Errorf("thumbnail of %v: %s is not above %s", l, blockName(b), blockName(o))
			}
		}
	}
}

// pathTo is the moves that take from to to, fewest first.
func pathTo(from, to arrangement) []struct {
	b block
	s config.Slot
} {
	type move = struct {
		b block
		s config.Slot
	}
	prev := map[arrangement][]move{from: nil}
	queue := []arrangement{from}
	for len(queue) > 0 {
		l := queue[0]
		queue = queue[1:]
		if l == to {
			return prev[l]
		}
		for b := range blockCount {
			for _, s := range blockSlots[b] {
				next := l.place(b, s)
				if _, seen := prev[next]; !seen {
					prev[next] = append(append([]move(nil), prev[l]...), move{b, s})
					queue = append(queue, next)
				}
			}
		}
	}
	return nil
}

// The page shows the thumbnail, a select per block, the presets and
// Restore defaults, in both languages.
func TestLayoutPage(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		t.Run(lang, func(t *testing.T) {
			a, _, _, opt := layoutPageApp(t, lang)
			if a.optionsNav.Page != pageLayout {
				t.Fatalf("page %q", a.optionsNav.Page)
			}
			for _, s := range []string{locales.LayoutHint(), locales.LayoutTerminal(), locales.LayoutFixed(), locales.LayoutPresetDefault(), locales.LayoutRestoreDefaults(), locales.LayoutLocalNote()} {
				if !opt.HasText(s) {
					t.Errorf("no %q; texts %q", s, opt.Texts())
				}
			}
			for b := range blockCount {
				sel, ok := opt.AccessByRole(ui.RolePopUpButton, locales.LayoutPositionOf(blockName(b)))
				if !ok || sel.Value != slotName(defaultArrangement[b]) {
					t.Errorf("select of %s: %+v", blockName(b), sel)
				}
			}
			checkThumbShows(t, opt, defaultArrangement)
			saveShot(t, opt, "layout-page-"+lang+".png")
		})
	}
}

// Every arrangement is reached by dragging the blocks in the thumbnail,
// from the default, and the main window and the thumbnail show it.
func TestLayoutDragEveryArrangement(t *testing.T) {
	a, _, main, opt := layoutPageApp(t, "en")
	for _, want := range reachableArrangements() {
		a.setLayout(defaultArrangement)
		opt.Frame()
		for _, mv := range pathTo(defaultArrangement, want) {
			dragBlock(t, opt, mv.b, mv.s, false, "")
			if got := defaultArrangement; a.layout == got && want != got {
				t.Fatalf("%v: the drag of %s to %s did nothing", want, blockName(mv.b), mv.s)
			}
		}
		if a.layout != want {
			t.Errorf("dragged to %v, got %v", want, a.layout)
			continue
		}
		if got := arrangementOf(config.LoadSettings()); got != want {
			t.Errorf("%v saved as %v", want, got)
		}
		checkMainShows(t, a, main, want)
		checkThumbShows(t, opt, want)
	}
}

// Every arrangement is reached with the selects too; each lists only
// its block's places.
func TestLayoutSelectEveryArrangement(t *testing.T) {
	a, _, main, opt := layoutPageApp(t, "en")
	for b := range blockCount {
		label := locales.LayoutPositionOf(blockName(b))
		sel, _ := opt.AccessByRole(ui.RolePopUpButton, label)
		opt.ClickAt(center(sel.Bounds))
		opt.Frame()
		var listed []string
		for _, s := range allSlots {
			if _, ok := opt.AccessByRole(ui.RoleMenuItemRadio, slotName(s)); ok {
				listed = append(listed, slotName(s))
			} else if _, ok := opt.AccessByRole(ui.RoleOption, slotName(s)); ok {
				listed = append(listed, slotName(s))
			}
		}
		want := []string{}
		for _, s := range allSlots {
			if allows(b, s) {
				want = append(want, slotName(s))
			}
		}
		if fmt.Sprint(listed) != fmt.Sprint(want) {
			t.Errorf("%s lists %q, want %q", blockName(b), listed, want)
		}
		opt.Key(0, ui.KeyEscape)
		opt.Frame()
	}
	for _, want := range reachableArrangements() {
		a.setLayout(defaultArrangement)
		opt.Frame()
		for _, mv := range pathTo(defaultArrangement, want) {
			chooseOption(t, opt, locales.LayoutPositionOf(blockName(mv.b)), slotName(mv.s))
		}
		if a.layout != want {
			t.Errorf("chose %v, got %v", want, a.layout)
			continue
		}
		checkMainShows(t, a, main, want)
	}
}

// chooseOption picks option in the select labeled label, by the keyboard
// from the select's list: the option's text shows on the page too.
func chooseOption(t *testing.T, tt *ui.Tester, label, option string) {
	t.Helper()
	sel, ok := tt.AccessByRole(ui.RolePopUpButton, label)
	if !ok {
		t.Fatalf("no select %q", label)
	}
	tt.ClickAt(center(sel.Bounds))
	tt.Frame()
	for _, role := range []ui.Role{ui.RoleOption, ui.RoleMenuItemRadio, ui.RoleMenuItem} {
		if r, ok := tt.AccessByRole(role, option); ok {
			tt.ClickAt(center(r.Bounds))
			tt.Frame()
			return
		}
	}
	t.Fatalf("%s: no option %q", label, option)
}

// A drag swaps with the block in the way, saying so over the place; the
// panel pushed into the left column goes back under the terminal; a
// place the block may not take, and Escape, change nothing.
func TestLayoutDragRules(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		t.Run(lang, func(t *testing.T) {
			a, _, main, opt := layoutPageApp(t, lang)
			// Escape gives the drag up.
			said := dragBlock(t, opt, blockSessions, slotLeftTop, true, "")
			if a.layout != defaultArrangement {
				t.Fatalf("after Escape: %v", a.layout)
			}
			if want := locales.LayoutDropSwap(slotName(slotLeftTop), locales.LayoutBlockMonitorInline()); said != want {
				t.Errorf("said %q, want %q", said, want)
			}
			if opt.HasText(locales.LayoutOriginalPlace()) || statusText(opt) != "" {
				t.Error("the drag still shows after Escape")
			}
			// Dropped: they swap, and the main window follows.
			dragBlock(t, opt, blockSessions, slotLeftTop, false, "")
			sessionsTop := arrangement{slotLeftBottom, slotLeftTop, slotUnderTerminal}
			if a.layout != sessionsTop {
				t.Fatalf("after the drop: %v", a.layout)
			}
			checkMainShows(t, a, main, sessionsTop)
			// The panel may not go to the left column, nor the monitor
			// under the terminal: dropping there changes nothing.
			dragBlock(t, opt, blockPanel, slotLeftBottom, false, "")
			dragBlock(t, opt, blockMonitor, slotUnderTerminal, false, "")
			if a.layout != sessionsTop {
				t.Fatalf("after drops where they may not go: %v", a.layout)
			}
			// The panel to the right; then the monitor onto it: the panel
			// goes back under the terminal, as the line says.
			dragBlock(t, opt, blockPanel, slotRightTop, false, "")
			said = dragBlock(t, opt, blockMonitor, slotRightTop, false, "")
			if want := locales.LayoutDropPush(slotName(slotRightTop), locales.LayoutBlockPanelInline(), slotName(slotUnderTerminal)); said != want {
				t.Errorf("said %q, want %q", said, want)
			}
			if want := (arrangement{slotRightTop, slotLeftTop, slotUnderTerminal}); a.layout != want {
				t.Fatalf("after the push: %v, want %v", a.layout, want)
			}
			// An empty place says where; dropping it back says so.
			said = dragBlock(t, opt, blockSessions, slotLeftTop, false, "")
			if said != locales.LayoutDropBack() {
				t.Errorf("over its own place: %q", said)
			}
			said = dragBlock(t, opt, blockSessions, slotRightBottom, false, "")
			if said != locales.LayoutDropTo(slotName(slotRightBottom)) {
				t.Errorf("over an empty place: %q", said)
			}
			// The left column is empty now and goes away; the terminal
			// takes its width.
			if want := (arrangement{slotRightTop, slotRightBottom, slotUnderTerminal}); a.layout != want {
				t.Fatalf("everything on the right: %v", a.layout)
			}
			main.Frame()
			if r, ok := main.Find(locales.TabTransfers()); !ok || r.X > 80 {
				t.Errorf("the panel's tabs at %+v with the left column empty", r)
			}
		})
	}
}

// A drag in progress shows the places the block may take outlined, the
// right column too while it is empty, and the original place; the
// terminal and the places it may not take are dimmed. Its frame is a
// picture for the owner.
func TestLayoutDragShows(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		t.Run(lang, func(t *testing.T) {
			a, _, _, opt := layoutPageApp(t, lang)
			x0, y0 := center(groupRect(t, opt, blockName(blockSessions)))
			x1, y1 := center(groupRect(t, opt, blockName(blockMonitor)))
			opt.Press(x0, y0)
			opt.Move(x0+3, y0+3)
			opt.Move(x0+8, y0+8)
			opt.Frame()
			opt.Frame()
			for _, s := range allSlots {
				if _, ok := opt.AccessByRole(ui.RoleGroup, slotName(s)); !ok {
					t.Errorf("no place %s during the drag", s)
				}
			}
			if !opt.HasText(locales.LayoutOriginalPlace()) || !opt.HasText(slotName(slotRightTop)) || !opt.HasText(slotName(slotRightBottom)) {
				t.Errorf("texts %q", opt.Texts())
			}
			for k := 1; k <= 4; k++ {
				f := float32(k) / 4
				opt.Move(x0+(x1-x0)*f, y0+(y1-y0)*f)
			}
			opt.Frame()
			opt.Frame()
			if a.layoutUI.over != slotLeftTop {
				t.Errorf("over %q", a.layoutUI.over)
			}
			saveShot(t, opt, "layout-drag-"+lang+".png")
			opt.Key(0, ui.KeyEscape)
			opt.Release(x1, y1)
			opt.Frame()
		})
	}
}

// The presets set their arrangements, keeping the sizes; the one the
// window matches shows as pressed, none after a drag to another; Restore
// defaults puts the sizes back too.
func TestLayoutPresets(t *testing.T) {
	a, _, main, opt := layoutPageApp(t, "en")
	a.sideWidth, a.monitorPct, a.rightWidth, a.rightMonitorPct, a.terminalPct = 300, 40, 500, 30, 55
	pressed := func() []string {
		opt.Frame()
		var on []string
		for _, p := range layoutPresets {
			if r, ok := opt.AccessByRole(ui.RoleToggleButton, p.name()); ok && r.Checked {
				on = append(on, p.name())
			}
		}
		return on
	}
	for _, p := range layoutPresets {
		if err := opt.Click(p.name()); err != nil {
			t.Fatal(err)
		}
		opt.Frame()
		if a.layout != p.l {
			t.Errorf("%s: %v", p.name(), a.layout)
		}
		if got := pressed(); len(got) != 1 || got[0] != p.name() {
			t.Errorf("%s: pressed %q", p.name(), got)
		}
		checkMainShows(t, a, main, p.l)
		// Clicking the pressed one keeps it.
		opt.Click(p.name())
		if got := pressed(); a.layout != p.l || len(got) != 1 {
			t.Errorf("%s again: %v, pressed %q", p.name(), a.layout, got)
		}
	}
	if a.sideWidth != 300 || a.monitorPct != 40 || a.rightWidth != 500 || a.rightMonitorPct != 30 || a.terminalPct != 55 {
		t.Errorf("a preset changed the sizes: %v %v %v %v %v", a.sideWidth, a.monitorPct, a.rightWidth, a.rightMonitorPct, a.terminalPct)
	}
	// A block alone in its column, top or bottom: the same preset.
	a.setLayout(arrangement{slotRightBottom, slotLeftTop, slotUnderTerminal})
	if got := pressed(); len(got) != 1 || got[0] != locales.LayoutPresetMonitorRight() {
		t.Errorf("pressed %q", got)
	}
	a.setLayout(arrangement{slotLeftTop, slotRightTop, slotUnderTerminal})
	if got := pressed(); len(got) != 0 {
		t.Errorf("pressed %q for no preset", got)
	}
	if err := opt.Click(locales.LayoutRestoreDefaults()); err != nil {
		t.Fatal(err)
	}
	opt.Frame()
	if a.layout != defaultArrangement || a.sideWidth != defaultSideWidth || a.monitorPct != defaultMonitorPct || a.rightWidth != defaultRightWidth ||
		a.rightMonitorPct != defaultRightMonitorPct || a.terminalPct != defaultTerminalPct {
		t.Errorf("after Restore defaults: %v %v %v %v %v %v", a.layout, a.sideWidth, a.monitorPct, a.rightWidth, a.rightMonitorPct, a.terminalPct)
	}
	s := config.LoadSettings()
	if s.SidebarWidth != defaultSideWidth || arrangementOf(s) != defaultArrangement {
		t.Errorf("saved %+v", s)
	}
	if got := pressed(); len(got) != 1 || got[0] != locales.LayoutPresetDefault() {
		t.Errorf("pressed %q", got)
	}
}

// The context menus' entries change the same settings as the page, the
// page following; each menu's last entry, Layout…, opens the page.
func TestLayoutContextMenus(t *testing.T) {
	a, p, main, _ := layoutPageApp(t, "en")
	a.closeWindow(WindowOptions)
	a.optionsNav.Page = pageGeneral
	main.Frame()
	sel := func() string {
		opt := p.show(t, WindowOptions)
		opt.Frame()
		r, _ := opt.AccessByRole(ui.RolePopUpButton, locales.LayoutPositionOf(blockName(blockMonitor)))
		return r.Value
	}
	openLayoutFrom := func(name string, rightClick func()) {
		t.Helper()
		a.closeWindow(WindowOptions)
		a.optionsNav.Page = pageGeneral
		main.Frame()
		rightClick()
		menu := main.Menu()
		if len(menu) == 0 || menu[len(menu)-1] != locales.LayoutMenuItem() {
			t.Fatalf("%s: menu %q", name, menu)
		}
		if err := main.ChooseMenuItem(locales.LayoutMenuItem()); err != nil {
			t.Fatal(err)
		}
		main.Frame()
		if !a.windowOpen(WindowOptions) || a.optionsNav.Page != pageLayout {
			t.Errorf("%s: options open %v on %q", name, a.windowOpen(WindowOptions), a.optionsNav.Page)
		}
	}
	monitorMenu := func() {
		if err := main.RightClick("IP 45.56.78.90"); err != nil {
			t.Fatal(err)
		}
	}
	panelMenu := func() {
		if err := main.RightClick(locales.TabTransfers()); err != nil {
			t.Fatal(err)
		}
	}
	openLayoutFrom("monitor", monitorMenu)
	openLayoutFrom("panel", panelMenu)
	openLayoutFrom("session list", func() {
		list, _ := main.AccessByRole(ui.RoleList, "")
		main.RightClickAt(list.Bounds.X+list.Bounds.W/2, list.Bounds.Y+list.Bounds.H-10)
	})

	// The monitor's Move to the right takes the right column's top.
	monitorMenu()
	if err := main.ChooseMenuItem(locales.MoveMonitorRight()); err != nil {
		t.Fatal(err)
	}
	if a.layout[blockMonitor] != slotRightTop || sel() != slotName(slotRightTop) {
		t.Errorf("monitor moved right: %v, select %q", a.layout, sel())
	}
	// The panel's Move to the right takes the right column's bottom.
	panelMenu()
	if err := main.ChooseMenuItem(locales.MovePanelRight()); err != nil {
		t.Fatal(err)
	}
	if want := (arrangement{slotRightTop, slotLeftBottom, slotRightBottom}); a.layout != want {
		t.Errorf("panel moved right: %v", a.layout)
	}
	// With the session list in the right column's top, the monitor moved
	// right swaps with it.
	a.setLayout(arrangement{slotLeftTop, slotRightTop, slotUnderTerminal})
	main.Frame()
	monitorMenu()
	if err := main.ChooseMenuItem(locales.MoveMonitorRight()); err != nil {
		t.Fatal(err)
	}
	if want := (arrangement{slotRightTop, slotLeftTop, slotUnderTerminal}); a.layout != want {
		t.Errorf("monitor onto the session list: %v, want %v", a.layout, want)
	}
	// Back to the left: the left column's top, where the session list
	// is: they swap again.
	main.Frame()
	monitorMenu()
	if err := main.ChooseMenuItem(locales.MoveMonitorLeft()); err != nil {
		t.Fatal(err)
	}
	if want := (arrangement{slotLeftTop, slotRightTop, slotUnderTerminal}); a.layout != want {
		t.Errorf("monitor back left: %v, want %v", a.layout, want)
	}
	// The panel to the right with the session list on top there: the
	// panel takes the bottom.
	main.Frame()
	panelMenu()
	if err := main.ChooseMenuItem(locales.MovePanelRight()); err != nil {
		t.Fatal(err)
	}
	if want := (arrangement{slotLeftTop, slotRightTop, slotRightBottom}); a.layout != want {
		t.Errorf("panel right beside the session list: %v, want %v", a.layout, want)
	}
	main.Frame()
	panelMenu()
	if err := main.ChooseMenuItem(locales.MovePanelBottom()); err != nil {
		t.Fatal(err)
	}
	if want := (arrangement{slotLeftTop, slotRightTop, slotUnderTerminal}); a.layout != want {
		t.Errorf("panel back under the terminal: %v, want %v", a.layout, want)
	}
}

// The page and the main window agree for the presets, the session list
// in the right column and everything on the right; the frames of both
// side by side are pictures for the owner.
func TestLayoutScenes(t *testing.T) {
	scenes := []struct {
		name string
		l    arrangement
	}{
		{"preset-default", layoutPresets[0].l},
		{"preset-sessions-top", layoutPresets[1].l},
		{"preset-panel-right", layoutPresets[2].l},
		{"preset-monitor-right", layoutPresets[3].l},
		{"sessions-right", arrangement{slotLeftTop, slotRightTop, slotUnderTerminal}},
		{"all-right", arrangement{slotRightTop, slotRightBottom, slotUnderTerminal}},
	}
	for _, lang := range []string{"en", "zh-Hans"} {
		t.Run(lang, func(t *testing.T) {
			a, _, main, opt := layoutPageApp(t, lang)
			for _, sc := range scenes {
				a.setLayout(sc.l)
				main.Frame()
				opt.Frame()
				checkMainShows(t, a, main, sc.l)
				checkThumbShows(t, opt, sc.l)
				saveShot(t, main, "scene-"+sc.name+"-main-"+lang+".png")
				saveShot(t, opt, "scene-"+sc.name+"-page-"+lang+".png")
			}
		})
	}
}

// widerFont is how much wider than this machine's fonts the checks
// below allow text to be: CI's are wider, its CJK font most.
const widerFont = 1.2

// textWidthAt is the width of s in the theme's font at size.
func textWidthAt(s string, size float32) float32 {
	w, _ := ui.ShapeText(s, ui.Font{Family: lightTheme.Font, Size: size}, 0).Size()
	return w
}

// The thumbnail's block names fit their blocks, with room for a font a
// fifth wider, in every arrangement and both languages, at the options
// window's default size; the full name is the block's tooltip and
// accessible name.
func TestLayoutThumbNamesFit(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		t.Run(lang, func(t *testing.T) {
			a, _, _, opt := layoutPageApp(t, lang)
			for _, l := range reachableArrangements() {
				a.setLayout(l)
				opt.Frame()
				for b := range blockCount {
					r := groupRect(t, opt, blockName(b))
					room := r.W - 2*thumbPadX - thumbGripSize - thumbGripGap
					if need := textWidthAt(blockShortName(b), thumbNameSize) * widerFont; need > room {
						t.Errorf("%v: %q needs %v of %v", l, blockShortName(b), need, room)
					}
					if !opt.HasText(blockShortName(b)) {
						t.Errorf("%v: no %q", l, blockShortName(b))
					}
				}
			}
		})
	}
}

// The four presets fit one row beside their label, with room for a font
// a fifth wider, in both languages.
func TestLayoutPresetsOneRow(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		t.Run(lang, func(t *testing.T) {
			_, _, _, opt := layoutPageApp(t, lang)
			label, ok := opt.Find(locales.LayoutPresets())
			restore, ok2 := opt.AccessByRole(ui.RoleButton, locales.LayoutRestoreDefaults())
			if !ok || !ok2 {
				t.Fatal("no presets label or Restore defaults")
			}
			room := restore.Bounds.X + restore.Bounds.W - label.X
			need := label.W*widerFont + 4
			var y float32
			for i, p := range layoutPresets {
				r, ok := opt.AccessByRole(ui.RoleToggleButton, p.name())
				if !ok {
					t.Fatalf("no preset %q", p.name())
				}
				if i == 0 {
					y = r.Bounds.Y
				} else if r.Bounds.Y != y {
					t.Errorf("%q on another row", p.name())
				}
				w := textWidthAt(p.name(), layoutPresetSize)
				need += 6 + r.Bounds.W + w*(widerFont-1)
			}
			if need > room {
				t.Errorf("the presets need %v of %v with a wider font", need, room)
			}
		})
	}
}
