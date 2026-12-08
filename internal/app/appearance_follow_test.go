package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"finallyshell/internal/config"
	"finallyshell/locales"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
)

func TestTerminalReloadsCustomScheme(t *testing.T) {
	for _, follow := range []bool{false, true} {
		t.Run(map[bool]string{false: "fixed", true: "following"}[follow], func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", dir)
			themes := filepath.Join(dir, "ghostty", "themes")
			if err := os.MkdirAll(themes, 0o755); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(themes, "Audit Custom")
			write := func(color string) {
				t.Helper()
				if err := os.WriteFile(path, []byte("background = "+color+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			write("#102030")
			a, _ := testApp(t)
			choose := func(name string) {
				a.changeTerminalSettings(func() {
					a.settings.TermFollowAppearance = follow
					a.settings.TermTheme, a.settings.TermLightTheme = name, name
				})
			}
			choose("Audit Custom")
			choose("Nord")
			write("#405060")
			choose("Audit Custom")
			if a.termTheme.Background != ui.Hex("#405060") || a.cachedTheme("Audit Custom").Background != ui.Hex("#405060") {
				t.Error("switching back reused the custom theme's old colors")
			}
			choose("Nord")
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			choose("Audit Custom")
			fallback := config.DefaultTermTheme
			if follow {
				fallback = config.DefaultTermLightTheme
			}
			if a.termTheme.Background != mustTheme(t, fallback).Background {
				t.Error("deleted custom theme did not fall back")
			}
		})
	}
}

func TestColorsPageStartsWithWindowAppearance(t *testing.T) {
	a, _ := testApp(t)
	a.changeTerminalSettings(func() { a.settings.TermFollowAppearance = true })
	tt := ui.NewTesterWith(func(c *ui.Context) { useTheme(c); a.colorsPage(c) }, 760, 800, ui.TesterOptions{Dark: true})
	tt.Frame()
	if !a.look.themeDark {
		t.Fatal("the dark window initially edits the light scheme")
	}
}

func TestTerminalReloadsSharedScheme(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	themes := filepath.Join(dir, "ghostty", "themes")
	if err := os.MkdirAll(themes, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(themes, "Shared Custom")
	write := func(color string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("background = "+color+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("#102030")
	a, _ := testApp(t)
	a.changeTerminalSettings(func() {
		a.settings.TermFollowAppearance, a.settings.TermLightTheme, a.settings.TermDarkTheme = true, "Shared Custom", "Nord"
	})
	write("#405060")
	a.changeTerminalSettings(func() { a.settings.TermDarkTheme = "Shared Custom" })
	if a.termTheme.Background != ui.Hex("#405060") || a.termDarkTheme != a.termTheme {
		t.Error("selecting the light scheme for dark windows reused stale colors")
	}
	a.changeTerminalSettings(func() { a.settings.TermDarkTheme = "Nord" })
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	a.changeTerminalSettings(func() { a.settings.TermDarkTheme = "Shared Custom" })
	if a.termTheme.Background != mustTheme(t, config.DefaultTermLightTheme).Background || a.termDarkTheme.Background != mustTheme(t, config.DefaultTermTheme).Background {
		t.Error("a shared missing theme did not use separate fallbacks")
	}
}

func TestTerminalSchemeFallbackAfterModeChange(t *testing.T) {
	a, _ := testApp(t)
	a.settings.TermTheme, a.settings.TermLightTheme, a.settings.TermDarkTheme = "Missing", "Missing", "Missing"
	for _, follow := range []bool{false, true, false} {
		a.changeTerminalSettings(func() { a.settings.TermFollowAppearance = follow })
		light := config.DefaultTermTheme
		if follow {
			light = config.DefaultTermLightTheme
		}
		if a.termTheme.Background != mustTheme(t, light).Background || a.termDarkTheme.Background != mustTheme(t, config.DefaultTermTheme).Background {
			t.Fatalf("following %v: incorrect fallbacks", follow)
		}
	}
}

func TestTerminalUnavailableDefaultSchemes(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	themes := filepath.Join(dir, "ghostty", "themes")
	if err := os.MkdirAll(themes, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{config.DefaultTermLightTheme, config.DefaultTermTheme} {
		if err := os.WriteFile(filepath.Join(themes, name), []byte("background = invalid\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	a, _ := testApp(t)
	for _, follow := range []bool{false, true} {
		a.changeTerminalSettings(func() { a.settings.TermFollowAppearance = follow })
		opts := a.terminalOptions(nil)
		if opts.Theme == nil || opts.DarkTheme == nil {
			t.Fatal("unreadable defaults left implicit terminal colors")
		}
		light := terminal.DarkTheme()
		if follow {
			light = terminal.LightTheme()
		}
		if opts.Theme.Background != light.Background || opts.DarkTheme.Background != terminal.DarkTheme().Background {
			t.Fatal("unreadable defaults did not fall back to usable colors")
		}
		if a.termColorsFor(false).Background != opts.Theme.Background || a.termColorsFor(true).Background != opts.DarkTheme.Background {
			t.Fatal("backdrops differ from the terminal's fallback colors")
		}
	}
}

func TestTerminalSchemesAcrossPanesAndWindows(t *testing.T) {
	a, _ := testApp(t)
	s := demoSession(a, "web-1", "45.56.78.90")
	first := lookTerminal(t, a, s)
	extra := newSession(s.Host)
	extra.panes.reset(newPane())
	second := lookTerminal(t, a, extra)
	if !s.panes.insert(s.panes.focus, extra.panes.focus, splitRight, false) {
		t.Fatal("could not split the terminal")
	}
	other := demoSession(a, "db-1", "10.0.0.12")
	third := lookTerminal(t, a, other)
	w := a.openMainWindow(a.wins[0])
	a.sessions, a.active = a.sessions[:1], 0
	w.sessions, w.active = []*Session{other}, 0
	main := ui.NewTester(a.View, 1280, 820)
	detached := ui.NewTesterWith(a.viewOf(w), 1280, 820, ui.TesterOptions{Dark: true})
	a.changeTerminalSettings(func() {
		a.settings.TermFollowAppearance, a.settings.TermDarkTheme = true, "Nord"
	})
	main.Frame()
	detached.Frame()
	until(t, main, "both light split panes", func() bool {
		bg1, _ := first.told()
		bg2, _ := second.told()
		return bg1 == a.termTheme.Background && bg2 == a.termTheme.Background
	})
	until(t, detached, "the dark detached terminal", func() bool {
		bg, _ := third.told()
		return bg == a.termDarkTheme.Background
	})
	main.SetDark(true)
	until(t, main, "both dark split panes", func() bool {
		bg1, _ := first.told()
		bg2, _ := second.told()
		return bg1 == a.termDarkTheme.Background && bg2 == a.termDarkTheme.Background
	})
}

func TestTerminalAppearanceSchemes(t *testing.T) {
	a, p := testApp(t)
	for _, tc := range []struct {
		name        string
		settings    config.Settings
		light, dark string
	}{
		{"existing defaults", config.Settings{}, "Tomorrow Night", "Tomorrow Night"},
		{"fixed ignores saved pair", config.Settings{TermTheme: "Nord", TermLightTheme: "Tomorrow", TermDarkTheme: "Dracula"}, "Nord", "Nord"},
		{"follow defaults", config.Settings{TermFollowAppearance: true}, "Tomorrow", "Tomorrow Night"},
		{"follow chosen pair", config.Settings{TermFollowAppearance: true, TermTheme: "Nord", TermLightTheme: "Tomorrow", TermDarkTheme: "Dracula"}, "Tomorrow", "Dracula"},
		{"missing light", config.Settings{TermFollowAppearance: true, TermLightTheme: "No Such Theme", TermDarkTheme: "Dracula"}, "Tomorrow", "Dracula"},
		{"missing dark", config.Settings{TermFollowAppearance: true, TermLightTheme: "Tomorrow", TermDarkTheme: "No Such Theme"}, "Tomorrow", "Tomorrow Night"},
		{"same missing name", config.Settings{TermFollowAppearance: true, TermLightTheme: "No Such Theme", TermDarkTheme: "No Such Theme"}, "Tomorrow", "Tomorrow Night"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a.changeTerminalSettings(func() { a.settings = tc.settings })
			opts := a.terminalOptions(&config.Host{})
			if opts.Theme.Background != mustTheme(t, tc.light).Background || opts.DarkTheme.Background != mustTheme(t, tc.dark).Background {
				t.Fatalf("schemes: light %+v, dark %+v", opts.Theme, opts.DarkTheme)
			}
			b := New(p)
			read := b.terminalOptions(&config.Host{})
			if read.Theme.Background != opts.Theme.Background || read.DarkTheme.Background != opts.DarkTheme.Background || b.settings != tc.settings {
				t.Fatalf("schemes changed after restart: %+v", b.settings)
			}
		})
	}
}

// The view chooses the window's scheme, and the app draws the same
// background. A terminal made while only the dark choice changes takes
// that change before it is shown too.
func TestTerminalFollowsWindowAppearance(t *testing.T) {
	a, _ := testApp(t)
	a.changeTerminalSettings(func() { a.settings.TermFollowAppearance = true })
	s := demoSession(a, "web-1", "45.56.78.90")
	conn := lookTerminal(t, a, s)
	view := func(term *terminal.Terminal) *ui.Tester {
		return ui.NewTester(func(c *ui.Context) {
			useTheme(c)
			a.terminalBackdrop(c, 0).Fill().Children(func() { terminal.View(c, term).Fill() })
		}, 600, 300)
	}
	tt := view(s.term())
	check := func(tt *ui.Tester, conn *lookConn, dark bool, name string) {
		t.Helper()
		tt.SetDark(dark)
		want := mustTheme(t, name).Background
		until(t, tt, "terminal scheme "+name, func() bool {
			bg, _ := conn.told()
			return bg == want
		})
		if got := pixel(tt, 590, 290, 1); !sameColor(got, want) {
			t.Errorf("terminal background %v, want %v", got, want)
		}
	}
	check(tt, conn, false, "Tomorrow")
	check(tt, conn, true, "Tomorrow Night")
	check(tt, conn, false, "Tomorrow")
	text := s.term().Text()
	_, cellH := conn.told()

	made := a.terminalOptions(s.Host)
	a.changeTerminalSettings(func() { a.settings.TermDarkTheme = "Dracula" })
	if a.termTheme != made.Theme {
		t.Fatal("changing the dark choice changed the light one")
	}
	check(tt, conn, true, "Dracula")
	if _, h := conn.told(); h != cellH || s.term().Text() != text {
		t.Error("changing appearance changed terminal text or font size")
	}

	lateConn := &lookConn{idleConn: idleConn{make(chan struct{})}}
	defer close(lateConn.done)
	made.Conn = lateConn
	late, err := terminal.New(made)
	if err != nil {
		t.Fatal(err)
	}
	defer late.Close()
	a.updateTerminal(late, made)
	check(view(late), lateConn, true, "Dracula")

	// Turning following off restores the old fixed scheme in both modes.
	a.changeTerminalSettings(func() { a.settings.TermFollowAppearance, a.settings.TermTheme = false, "Nord" })
	check(tt, conn, true, "Nord")
	check(tt, conn, false, "Nord")
}

func TestColorsPageFollowAppearance(t *testing.T) {
	a, p := testApp(t)
	a.changeTerminalSettings(func() { a.settings.TermTheme = "Nord" })
	a.optionsNav.Page = pageColors
	a.openOptions()
	tt := p.show(t, WindowOptions)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click(locales.TermFollowAppearance())
	for _, label := range []string{locales.TermLightTheme(), locales.TermDarkTheme(), locales.TermFollowAppearanceNote()} {
		if !tt.HasText(label) {
			t.Errorf("no %q", label)
		}
	}
	if !a.settings.TermFollowAppearance || a.settings.TermTheme != "Nord" {
		t.Fatalf("following replaced the fixed choice: %+v", a.settings)
	}
	saveShot(t, tt, "options-colors-follow-en.png")
	p.SetLocale("zh-Hans")
	tt.Frame()
	saveShot(t, tt, "options-colors-follow-zh.png")
	p.SetLocale("en")
	tt.Frame()

	// Editing the dark scheme in a light window previews that scheme
	// without changing the appearance or the light scheme.
	click(locales.TermDarkTheme())
	a.look.themeQuery = "dracula"
	tt.Frame()
	click("Dracula")
	if a.settings.TermDarkTheme != "Dracula" || a.settings.TermLightTheme != "" || theme.Dark {
		t.Fatalf("dark choice: %+v, window dark %v", a.settings, theme.Dark)
	}
	preview, ok := tt.Find("tester@web-1:~/deploy$ ls --color")
	if !ok {
		t.Fatal("no preview prompt")
	}
	if got := pixel(tt, int(preview.X)-5, int(preview.Y)+2, 2); !sameColor(got, mustTheme(t, "Dracula").Background) {
		t.Errorf("inactive scheme's preview %v", got)
	}
	click(locales.TermLightTheme())
	a.look.themeQuery = "nord"
	tt.Frame()
	click("Nord")
	if a.settings.TermLightTheme != "Nord" || a.settings.TermDarkTheme != "Dracula" {
		t.Fatalf("light choice changed dark: %+v", a.settings)
	}
	if saved := config.LoadSettings(); saved != a.settings {
		t.Fatalf("choices not saved: %+v", saved)
	}

	p.SetLocale("zh-Hans")
	a.look.themeQuery = ""
	tt.Frame()
	for _, label := range []string{"跟随界面外观", "浅色界面配色", "深色界面配色"} {
		if !tt.HasText(label) {
			t.Errorf("Chinese page has no %q", label)
		}
	}
	click(locales.TermFollowAppearance())
	if a.settings.TermFollowAppearance || a.termTheme.Background != mustTheme(t, "Nord").Background || a.termDarkTheme != a.termTheme {
		t.Fatalf("fixed choice not restored: %+v", a.settings)
	}
	click(locales.TermFollowAppearance())
	if a.settings.TermLightTheme != "Nord" || a.settings.TermDarkTheme != "Dracula" {
		t.Fatal("toggling following lost its choices")
	}
	tt.Scroll(740, 530, 0, 300)
	click(locales.LookRestoreDefaults())
	if a.settings != (config.Settings{}) {
		t.Fatalf("defaults did not reset all color choices: %+v", a.settings)
	}
	if a.look.themeName != config.DefaultTermTheme {
		t.Fatalf("default theme %q", a.look.themeName)
	}
}

// A terminal no view shows yet, as one opened in a background tab, tells
// a program asking its background (OSC 11) the dark scheme's in a dark
// window that follows the appearance, not the light scheme's that
// Options.Theme holds.
func TestHiddenTerminalReportsWindowScheme(t *testing.T) {
	query := `sh -c 'stty raw -echo; printf "\033]11;?\007"; dd bs=1 count=24 2>/dev/null | tr "\033\007" "EB"; printf "\r\nend\r\n"; cat'`
	a, p, tt := localApp(t, query)
	a.changeTerminalSettings(func() {
		a.settings.TermFollowAppearance, a.settings.TermDarkTheme = true, "Dracula"
	})
	tt.SetDark(true)
	tt.Frame()
	if !theme.Dark {
		t.Fatal("the window is not dark")
	}
	back := a.active
	a.openLocal(nil)
	s := a.sessions[len(a.sessions)-1]
	a.active = back // in the background: no view shows its terminal
	untilScreen(t, p, s, "end")
	bg := a.termDarkTheme.Background
	want := fmt.Sprintf("rgb:%04x/%04x/%04x", uint16(bg.R)*257, uint16(bg.G)*257, uint16(bg.B)*257)
	if got := s.term().Text(); !strings.Contains(got, want) {
		t.Fatalf("background reported: %q, want %s", got, want)
	}
}
