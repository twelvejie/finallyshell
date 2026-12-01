package app

import (
	"fmt"
	"io/fs"
	"slices"
	"testing"
	"time"

	"finallyshell/internal/remotefs"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// fileSortLongSession has more rows than the file table shows at once.
// The folder and the file that sort first by name sort last by
// permissions and by size.
func fileSortLongSession(a *App) *Session {
	s := demoSession(a, "files", "10.0.0.7")
	f := &s.files
	f.cwd, f.pathEdit, f.entries = "/srv/app", "/srv/app", nil
	stamp := time.Unix(1_700_000_000, 0)
	for i := range 20 {
		mode := fs.FileMode(0o755)
		if i < 10 {
			mode = 0o700
		}
		f.entries = append(f.entries, remotefs.Entry{Name: fmt.Sprintf("dir-%02d", i), Mode: fs.ModeDir | mode, ModTime: stamp})
	}
	for i := range 80 {
		f.entries = append(f.entries, remotefs.Entry{Name: fmt.Sprintf("file-%02d.log", i), Size: int64(i + 1), Mode: 0o644, ModTime: stamp})
	}
	f.subdirs = map[string][]string{"/": {"/srv"}, "/srv": {"/srv/app"}}
	return s
}

// A list sorted again from its top shows the rows that now sort first:
// it does not scroll along with the row that was at its top.
func TestFileSortKeepsScrollOffset(t *testing.T) {
	a, p := testApp(t)
	p.SetLocale("en")
	s := fileSortLongSession(a)
	f := &s.files
	a.active = 0
	tt := ui.NewTester(a.View, 1280, 900)
	p.tt = tt
	tt.Frame()
	if first, last := f.table.Visible(); first != 0 || last >= len(f.entries)-1 {
		t.Fatalf("rows %d to %d of %d in view: the list must start at its top and scroll", first, last, len(f.entries))
	}
	for _, tc := range []struct {
		header     string
		descending bool
		top        string
	}{
		{locales.ColPermissions(), false, "dir-00"},
		{locales.ColPermissions(), true, "dir-10"},
		{locales.ColSize(), false, "dir-00"},
		{locales.ColSize(), true, "dir-00"},
		{locales.ColName(), false, "dir-00"},
		{locales.ColName(), true, "dir-19"},
	} {
		if err := tt.Click(tc.header); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if f.sort.Descending != tc.descending || f.entries[0].Name != tc.top {
			t.Fatalf("%s: sort %+v, first row %q; want descending=%v, first row %q", tc.header, f.sort, f.entries[0].Name, tc.descending, tc.top)
		}
		if first, _ := f.table.Visible(); first != 0 {
			t.Fatalf("%s descending=%v: row %d (%s) is at the top of the list, want row 0 (%s)", tc.header, tc.descending, first, f.entries[first].Name, tc.top)
		}
		if !tt.HasText(tc.top) {
			t.Fatalf("%s descending=%v: %s is not in view", tc.header, tc.descending, tc.top)
		}
	}

	// Scrolled down, the list stays where it is and shows the rows sorted
	// there, as the process and network tables do.
	x, y := rowCenter(t, tt, f.entries[5].Name)
	tt.Scroll(x, y, 0, 400)
	tt.Frame()
	before, _ := f.table.Visible()
	if before == 0 {
		t.Fatal("the wheel did not scroll the file table")
	}
	if err := tt.Click(locales.ColName()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if after, _ := f.table.Visible(); after != before {
		t.Fatalf("sorting moved the scrolled list from row %d to row %d", before, after)
	}
}

// The headers sort in a maximized panel and in a panel's own window as
// they do under the terminal: one order, the session's.
func TestFileSortInPanelViews(t *testing.T) {
	a, p := testApp(t)
	p.SetLocale("en")
	s := fileSortSession(a)
	f := &s.files
	a.active = 0
	a.bottomTab = tabFiles
	tt := ui.NewTester(a.View, 1280, 820)
	p.tt = tt
	tt.Frame()
	inOrder := func(t *testing.T, w *ui.Tester, names ...string) {
		t.Helper()
		var last float32 = -1
		for _, name := range names {
			_, y := rowCenter(t, w, name)
			if y <= last {
				t.Fatalf("%s is not below the row before it; rows %q", name, fileSortNames(f))
			}
			last = y
		}
	}

	s.panelMax = true
	tt.Frame()
	if _, ok := tt.Find(locales.RestorePanel()); !ok {
		t.Fatal("the panel is not maximized")
	}
	for _, descending := range []bool{false, true} {
		if err := tt.Click(locales.ColSize()); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if f.sort != (ui.SortOrder{Column: "size", Descending: descending}) {
			t.Fatalf("maximized: sort %+v, want size descending=%v", f.sort, descending)
		}
	}
	inOrder(t, tt, "middle.sh", "zeta.bin", "alpha.log")

	// The window shows the order chosen in the main window, and changes it.
	_, wt := panelWin(t, a, p, s, tabFiles)
	inOrder(t, wt, "middle.sh", "zeta.bin", "alpha.log")
	if err := wt.Click(locales.ColModified()); err != nil {
		t.Fatal(err)
	}
	wt.Frame()
	if f.sort != (ui.SortOrder{Column: "modified"}) {
		t.Fatalf("window: sort %+v, want modified ascending", f.sort)
	}
	inOrder(t, wt, "middle.sh", "zeta.bin", "alpha.log")
	if err := wt.Click(locales.ColModified()); err != nil {
		t.Fatal(err)
	}
	wt.Frame()
	if !f.sort.Descending {
		t.Fatalf("window: sort %+v, want modified descending", f.sort)
	}
	inOrder(t, wt, "alpha.log", "zeta.bin", "middle.sh")
}

// Permissions changed in the dialog move the file to its place in a list
// sorted by them, still chosen.
func TestFileSortFollowsPermissionChange(t *testing.T) {
	f := newEditorFixture(t)
	tt := f.tt
	files := &f.s.files
	if err := tt.Click(locales.ColPermissions()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// a.out 0755, deploy.sh 0750, big.log and legacy.ini 0644, app.yaml 0640.
	if got := fileSortNames(files); len(got) != 5 || got[0] != "app.yaml" || got[4] != "a.out" {
		t.Fatalf("by permissions: %q", got)
	}
	f.menu(t, "app.yaml", locales.ChangePermissions())
	f.settled(t)
	// Execute for owner, group and others: 0751, between deploy.sh and a.out.
	for _, role := range []string{locales.PermissionOwner(), locales.PermissionGroup(), locales.PermissionOthers()} {
		box, found := tt.AccessByRole(ui.RoleCheckBox, locales.PermissionExecute())
		group, grouped := tt.AccessByRole(ui.RoleGroup, role)
		if !found || !grouped {
			t.Fatalf("no execute checkbox for %s", role)
		}
		tt.ClickAt(box.Bounds.X+box.Bounds.W/2, group.Bounds.Y+group.Bounds.H/2)
	}
	if got := f.a.fileDlg.perms.mode; got != 0o751 {
		t.Fatalf("dialog mode %03o, want 751", got)
	}
	if err := tt.Click(locales.Ok()); err != nil {
		t.Fatal(err)
	}
	f.settled(t)
	tt.Frame()
	got := fileSortNames(files)
	if want := []string{"big.log", "legacy.ini", "deploy.sh", "app.yaml", "a.out"}; !slices.Equal(got, want) {
		t.Fatalf("after the change: %q, want %q", got, want)
	}
	if files.cursorName() != "app.yaml" || !files.chosen.Has("app.yaml") || files.chosen.Len() != 1 {
		t.Fatalf("cursor %q, chosen %q", files.cursorName(), files.chosenNames())
	}
	if first, _ := files.table.Visible(); first != 0 {
		t.Fatalf("row %d at the top of the list", first)
	}
}
