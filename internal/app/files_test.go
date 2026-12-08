package app

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"finallyshell/internal/config"
	"finallyshell/internal/remotefs"
	"finallyshell/internal/sshtest"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// newSearchFixture is a session whose SFTP serves a folder with files and
// subfolders, with the main window drawn; dir is the folder on disk.
func newSearchFixture(t *testing.T) (a *App, p *fakePlatform, tt *ui.Tester, s *Session, dir string) {
	t.Helper()
	dir = t.TempDir()
	for name, data := range map[string]string{
		"deploy.sh":   "#!/bin/sh\n",
		"app.yaml":    "server:\n  port: 8080\n",
		"big.log":     "a log\n",
		"alpha.txt":   strings.Repeat("a", 300),
		"beta.conf":   "b",
		"gamma.yaml":  strings.Repeat("g", 50),
		"src/main.go": "package main\n",
		"data/x":      "x",
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	srv := sshtest.StartSFTP(t, dir)
	a, p = testApp(t)
	h := &config.Host{ID: "files", Name: "web-1", Addr: srv.Host, Port: srv.Port, User: "tester", Auth: config.AuthPassword, NoMonitor: true}
	a.hosts.Add(h)
	a.passwords[h.ID] = sshtest.Password
	tt = ui.NewTester(a.View, 1280, 820)
	p.tt = tt
	a.openSession(h)
	s = a.current()
	// The SFTP server names the folder in its own way, as /C:/... on
	// Windows, so it is the session that says where it is.
	p.until(t, "the files", func() bool {
		if s.hostKeyQ != nil {
			s.hostKeyQ.Answer <- true
			s.hostKeyQ = nil
		}
		return s.status == statusFailed || s.status == statusConnected && s.files.cwd != "" && !s.files.loading
	})
	if s.status != statusConnected {
		t.Fatal(describeError(s.err))
	}
	t.Cleanup(a.CloseAll)
	tt.Frame()
	return a, p, tt, s, dir
}

// shownNames are the names of the rows the file table shows, in order.
func shownNames(f *fileState) []string {
	var out []string
	for _, e := range f.rows() {
		out = append(out, e.Name)
	}
	return out
}

// containing are the names of names that hold q, without case, in order.
func containing(names []string, q string) []string {
	var out []string
	for _, n := range names {
		if strings.Contains(strings.ToLower(n), strings.ToLower(q)) {
			out = append(out, n)
		}
	}
	return out
}

// openFileSearch clicks the magnifier button and types q into the field
// it opens, and waits for the rows to be filtered.
func openFileSearch(t *testing.T, p *fakePlatform, tt *ui.Tester, f *fileState, q string) {
	t.Helper()
	if f.search.open {
		t.Fatal("the search is open already")
	}
	if err := tt.Click(locales.SearchFiles()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !f.search.open || !tt.Focused(locales.SearchFiles()) {
		t.Fatalf("clicked, the field: open %v, focused %v", f.search.open, tt.Focused(locales.SearchFiles()))
	}
	if q == "" {
		return
	}
	tt.Type(q)
	p.until(t, "the filtered rows", func() bool {
		tt.Frame()
		return f.search.filter == q
	})
	tt.Frame()
}

// The magnifier button opens the search field, which filters the folder's
// files and folders by a part of their names, without case, and folds
// back into the button as the owner asked: Escape, its ×, the focus
// leaving it empty, another folder.
func TestFileSearch(t *testing.T) {
	a, p, tt, s, dir := newSearchFixture(t)
	f := &s.files
	all := shownNames(f)
	if len(all) != 8 || !slices.Contains(all, "app.yaml") || !slices.Contains(all, "src") {
		t.Fatalf("the folder: %q", all)
	}

	// Folded: a button the size of the navigation buttons beside it.
	btn, ok := tt.Find(locales.SearchFiles())
	up, _ := tt.Find(locales.ParentFolder())
	if !ok || btn.W != up.W || btn.H != up.H || f.search.open {
		t.Fatalf("the search button %+v, %v, the parent folder's %+v", btn, ok, up)
	}
	saveShot(t, tt, "file-search-button-en.png")

	// Clicked, the field opens in its place, focused. The rows wait for
	// typing to pause.
	if err := tt.Click(locales.SearchFiles()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	field, _ := tt.Find(locales.SearchFiles())
	if !f.search.open || !tt.Focused(locales.SearchFiles()) || field.W <= btn.W {
		t.Fatalf("the field: open %v, focused %v, %+v", f.search.open, tt.Focused(locales.SearchFiles()), field)
	}
	tt.Type("APP")
	if f.search.text != "APP" || f.search.filter != "" || len(shownNames(f)) != len(all) {
		t.Fatalf("filtered at once: text %q, filter %q", f.search.text, f.search.filter)
	}
	p.until(t, "the filtered rows", func() bool {
		tt.Frame()
		return slices.Equal(shownNames(f), []string{"app.yaml"})
	})
	saveShot(t, tt, "file-search-filtered-en.png")

	// Filtering, the field stays open as the focus leaves it.
	tt.ClickAt(rowCenter(t, tt, "app.yaml"))
	tt.Frame()
	if !f.search.open || tt.Focused(locales.SearchFiles()) {
		t.Fatalf("the focus left a filtering field: open %v", f.search.open)
	}

	// Escape empties it, every row comes back, and it folds.
	if err := tt.Click(locales.SearchFiles()); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if f.search.open || f.search.text != "" || !slices.Equal(shownNames(f), all) {
		t.Fatalf("after Escape: open %v, text %q, rows %q", f.search.open, f.search.text, shownNames(f))
	}

	// So does its ×.
	openFileSearch(t, p, tt, f, "yaml")
	if got := shownNames(f); !slices.Equal(got, []string{"app.yaml", "gamma.yaml"}) {
		t.Fatalf("yaml: %q", got)
	}
	if err := tt.Click(locales.ClearFileSearch()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if f.search.open || !slices.Equal(shownNames(f), all) {
		t.Fatalf("after ×: open %v, rows %q", f.search.open, shownNames(f))
	}

	// Escape folds it empty, and the focus leaving it empty does.
	openFileSearch(t, p, tt, f, "")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if f.search.open {
		t.Fatal("Escape left the empty field open")
	}
	openFileSearch(t, p, tt, f, "")
	tt.ClickAt(rowCenter(t, tt, "big.log"))
	tt.Frame()
	if f.search.open {
		t.Fatal("the focus left the empty field, which stays open")
	}
	// Emptied by typing, it stays open while it has the focus.
	openFileSearch(t, p, tt, f, "x")
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if !f.search.open || f.search.filter != "" || !slices.Equal(shownNames(f), all) {
		t.Fatalf("emptied: open %v, filter %q, rows %q", f.search.open, f.search.filter, shownNames(f))
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// Folders are searched too; nothing matching says so.
	openFileSearch(t, p, tt, f, "SRC")
	if got := shownNames(f); !slices.Equal(got, []string{"src"}) {
		t.Fatalf("SRC: %q", got)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("nothing")
	p.until(t, "no rows", func() bool {
		tt.Frame()
		return f.search.filter == "nothing"
	})
	tt.Frame()
	if len(shownNames(f)) != 0 || !tt.HasText(locales.NoMatchingFiles()) {
		t.Fatalf("no match: rows %q, texts %q", shownNames(f), tt.Texts())
	}
	saveShot(t, tt, "file-search-none-en.png")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tt.HasText(locales.NoMatchingFiles()) {
		t.Fatal("no match without a search")
	}

	// Another folder starts with no search, folded.
	openFileSearch(t, p, tt, f, "APP")
	src := path.Join(f.cwd, "src")
	a.openDir(s, src)
	p.until(t, "the subfolder", func() bool { return f.cwd == src && !f.loading })
	tt.Frame()
	if f.search.open || f.search.text != "" || f.search.filter != "" || !slices.Equal(shownNames(f), []string{"main.go"}) {
		t.Fatalf("the next folder: search %+v, rows %q", f.search, shownNames(f))
	}
	a.openDir(s, path.Dir(src))
	p.until(t, "the folder", func() bool { return f.cwd == path.Dir(src) && !f.loading })
	tt.Frame()

	// A file made while a search hides it shows with every row, chosen;
	// one the search lets through keeps it.
	openFileSearch(t, p, tt, f, "yaml")
	for _, name := range []string{"notes.md", "new.yaml"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f.reveal = "new.yaml"
	a.openDir(s, f.cwd)
	p.until(t, "the new file", func() bool { return slices.Contains(shownNames(f), "new.yaml") })
	tt.Frame()
	if f.search.filter != "yaml" || !slices.Equal(shownNames(f), []string{"app.yaml", "gamma.yaml", "new.yaml"}) ||
		f.cursorName() != "new.yaml" || !slices.Equal(f.chosenNames(), []string{"new.yaml"}) {
		t.Fatalf("a matching new file: filter %q, rows %q, cursor %q", f.search.filter, shownNames(f), f.cursorName())
	}
	f.reveal = "notes.md"
	a.openDir(s, f.cwd)
	p.until(t, "the hidden new file", func() bool { return slices.Contains(shownNames(f), "notes.md") })
	tt.Frame()
	if f.search.open || f.search.filter != "" || len(shownNames(f)) != len(all)+2 ||
		f.cursorName() != "notes.md" || !slices.Equal(f.chosenNames(), []string{"notes.md"}) {
		t.Fatalf("a hidden new file: search %+v, rows %q, cursor %q", f.search, shownNames(f), f.cursorName())
	}
	if _, ok := tt.Find("notes.md"); !ok {
		t.Error("the new file is not in view")
	}

	// In Chinese.
	p.SetLocale("zh-Hans")
	tt.Frame()
	saveShot(t, tt, "file-search-button-zh.png")
	openFileSearch(t, p, tt, f, "MAIN")
	if !tt.HasText(locales.NoMatchingFiles()) {
		t.Fatalf("no Chinese no-match line; texts %q", tt.Texts())
	}
	saveShot(t, tt, "file-search-none-zh.png")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("APP")
	p.until(t, "the Chinese rows", func() bool {
		tt.Frame()
		return slices.Equal(shownNames(f), []string{"app.yaml"})
	})
	saveShot(t, tt, "file-search-filtered-zh.png")
}

// Rows chosen and then hidden by the search are chosen no more: Delete
// and Download act only on the rows that show, and the hidden ones come
// back unchosen as the search is cleared.
func TestFileSearchHidesChoice(t *testing.T) {
	a, p, tt, s, _ := newSearchFixture(t)
	f := &s.files
	tt.ClickAt(rowCenter(t, tt, "big.log"))
	if err := tt.ClickWith(ui.Cmd, "app.yaml"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := f.chosenNames(); !slices.Equal(got, []string{"app.yaml", "big.log"}) {
		t.Fatalf("chosen %q", got)
	}
	openFileSearch(t, p, tt, f, "app")
	if f.chosen.Has("big.log") || !slices.Equal(f.chosenNames(), []string{"app.yaml"}) {
		t.Fatalf("filtered, chosen %q", f.chosenNames())
	}
	tt.ClickAt(rowCenter(t, tt, "app.yaml"))
	tt.Key(0, ui.KeyDelete)
	tt.Frame()
	if a.fileDlg == nil || a.fileDlg.op != opDelete || !slices.Equal(a.fileDlg.names, []string{"app.yaml"}) {
		t.Fatalf("Delete asks about %+v", a.fileDlg)
	}
	a.closeFileDialog(a.fileDlg)
	tt.Frame()
	if err := tt.Click(locales.SearchFiles()); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if f.search.open || !slices.Equal(f.chosenNames(), []string{"app.yaml"}) || f.cursorName() != "app.yaml" {
		t.Fatalf("cleared, chosen %q, cursor %q", f.chosenNames(), f.cursorName())
	}
}

// Sorting and searching compose in either order: the rows are those the
// search lets through, in the sort's order, and the cursor and a
// Shift-click range follow the rows that show.
func TestFileSearchSorted(t *testing.T) {
	_, p, tt, s, _ := newSearchFixture(t)
	f := &s.files
	sortBy := func(col string) {
		t.Helper()
		if err := tt.Click(col); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	want := func(q string) []string {
		var names []string
		for _, e := range f.entries {
			names = append(names, e.Name)
		}
		return containing(names, q)
	}

	// Search, then sort by size, both ways.
	openFileSearch(t, p, tt, f, "a")
	tt.ClickAt(rowCenter(t, tt, "beta.conf"))
	sortBy(locales.ColSize())
	got := shownNames(f)
	if !slices.Equal(got, want("a")) || !slices.Equal(got, []string{"data", "beta.conf", "app.yaml", "gamma.yaml", "alpha.txt"}) {
		t.Fatalf("search then size: %q, want %q", got, want("a"))
	}
	if f.cursorName() != "beta.conf" || !slices.Equal(f.chosenNames(), []string{"beta.conf"}) {
		t.Fatalf("sorted, cursor %q, chosen %q", f.cursorName(), f.chosenNames())
	}
	sortBy(locales.ColSize())
	if got := shownNames(f); !slices.Equal(got, []string{"data", "alpha.txt", "gamma.yaml", "app.yaml", "beta.conf"}) || f.cursorName() != "beta.conf" {
		t.Fatalf("descending: %q, cursor %q", got, f.cursorName())
	}
	saveShot(t, tt, "file-search-sorted-en.png")

	// Shift-click chooses the rows that show between the two, none hidden.
	tt.ClickAt(rowCenter(t, tt, "alpha.txt"))
	if err := tt.ClickWith(ui.Shift, "app.yaml"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := f.chosenNames(); !slices.Equal(got, []string{"alpha.txt", "gamma.yaml", "app.yaml"}) || f.chosen.Len() != 3 {
		t.Fatalf("Shift-click chose %q (%d)", got, f.chosen.Len())
	}
	// Down moves among the rows that show.
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if f.cursorName() != "beta.conf" {
		t.Fatalf("Down went to %q", f.cursorName())
	}
	if err := tt.Click(locales.SearchFiles()); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// Sort by type, then search.
	sortBy(locales.ColType())
	openFileSearch(t, p, tt, f, "yaml")
	if got := shownNames(f); !slices.Equal(got, want("yaml")) || len(got) != 2 {
		t.Fatalf("type then search: %q, want %q", got, want("yaml"))
	}
	// Every row back, in the sort's order.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if got := shownNames(f); !slices.Equal(got, want("")) || len(got) != 8 {
		t.Fatalf("cleared: %q", got)
	}
}

// Rows set straight into f.entries, as the README scenes and other tests
// do, show without a listing, as they are set, and a search filters them
// too.
func TestFileSearchFixtureEntries(t *testing.T) {
	_, p, tt, s, _ := newSearchFixture(t)
	f := &s.files
	f.entries = []remotefs.Entry{{Name: "z.txt"}, {Name: "b.txt"}, {Name: "a.conf"}}
	tt.Frame()
	if got := shownNames(f); !slices.Equal(got, []string{"z.txt", "b.txt", "a.conf"}) || !tt.HasText("b.txt") {
		t.Fatalf("set entries: %q", got)
	}
	openFileSearch(t, p, tt, f, "txt")
	f.entries = []remotefs.Entry{{Name: "c.txt"}, {Name: "d.conf"}}
	tt.Frame()
	if got := shownNames(f); !slices.Equal(got, []string{"c.txt"}) || !tt.HasText("c.txt") || tt.HasText("d.conf") {
		t.Fatalf("set entries while searching: %q", got)
	}
}

// The search in the panel's other places: the right column, where the
// path bar keeps a good part of its width with the field open, the
// maximized panel, and the panel's own window.
func TestFileSearchPlaces(t *testing.T) {
	a, p, tt, s, _ := newSearchFixture(t)
	f := &s.files
	// The path bar goes from the toolbar's padding to the search, before
	// the gap between them.
	pathWidth := func(tt *ui.Tester, left float32) float32 {
		t.Helper()
		r, ok := tt.Find(locales.SearchFiles())
		if !ok {
			t.Fatal("no search")
		}
		if f.search.open {
			// The field's input, after its padding and magnifier.
			r.X -= fileSearchInputInset
		}
		return r.X - 4 - (left + 8)
	}
	for _, width := range []float32{defaultRightWidth, panelColumnMinWidth} {
		a.rightWidth = width
		a.setPanelOnRight(true)
		a.bottomTab = tabFiles
		tt.Frame()
		tt.Frame()
		left := winW - a.rightWidth
		closed := pathWidth(tt, left)
		saveShot(t, tt, "file-search-right-button-en.png")
		openFileSearch(t, p, tt, f, "app")
		open := pathWidth(tt, left)
		if refresh, ok := tt.Find(locales.Refresh()); !ok || refresh.X+refresh.W > winW {
			t.Errorf("width %v: Refresh at %+v, %v", width, refresh, ok)
		}
		// At the default width the path bar keeps well over its minimum.
		t.Logf("width %v: the path bar %v wide with the field open, %v without", width, open, closed)
		if min := float32(80); width == defaultRightWidth && open < min+20 || open < min {
			t.Errorf("width %v: the path bar %v wide with the field open, %v without", width, open, closed)
		}
		if !slices.Equal(shownNames(f), []string{"app.yaml"}) {
			t.Errorf("width %v: rows %q", width, shownNames(f))
		}
		if width == defaultRightWidth {
			saveShot(t, tt, "file-search-right-filtered-en.png")
			p.SetLocale("zh-Hans")
			tt.Frame()
			saveShot(t, tt, "file-search-right-filtered-zh.png")
			p.SetLocale("en")
			tt.Frame()
		}
		tt.ClickAt(rowCenter(t, tt, "app.yaml"))
		if err := tt.Click(locales.SearchFiles()); err != nil {
			t.Fatal(err)
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
	}
	a.setPanelOnRight(false)

	// Maximized.
	a.setPanelMaximized(s, true)
	tt.Frame()
	openFileSearch(t, p, tt, f, "gamma")
	if !slices.Equal(shownNames(f), []string{"gamma.yaml"}) || !tt.HasText("gamma.yaml") || tt.HasText("app.yaml") {
		t.Fatalf("maximized: %q", shownNames(f))
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	a.setPanelMaximized(s, false)
	tt.Frame()

	// The panel's window.
	_, wt := panelWin(t, a, p, s, tabFiles)
	if err := wt.Click(locales.SearchFiles()); err != nil {
		t.Fatal(err)
	}
	wt.Frame()
	if !f.search.open || !wt.Focused(locales.SearchFiles()) {
		t.Fatal("the window's search did not open")
	}
	wt.Type("beta")
	p.until(t, "the window's rows", func() bool {
		wt.Frame()
		return f.search.filter == "beta"
	})
	wt.Frame()
	if !wt.HasText("beta.conf") || wt.HasText("alpha.txt") {
		t.Fatalf("window: texts %q", wt.Texts())
	}
	wt.Key(0, ui.KeyEscape)
	wt.Frame()
	if f.search.open || len(shownNames(f)) != 8 {
		t.Fatalf("window, Escape: open %v, rows %q", f.search.open, shownNames(f))
	}
}
