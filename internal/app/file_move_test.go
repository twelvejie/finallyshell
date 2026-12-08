package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"finallyshell/internal/remotefs"
	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

// newMoveFixture is the editor's fixture with the folders magpie (with
// sub in it) and rebel beside its files, listed.
func newMoveFixture(t *testing.T) *editorFixture {
	t.Helper()
	f := newEditorFixture(t)
	for _, d := range []string{"magpie/sub", "rebel"} {
		if err := os.MkdirAll(filepath.Join(f.dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	f.a.openDir(f.s, f.dir)
	f.settled(t)
	f.tt.Frame()
	return f
}

// moved waits for a move to be done and the panel to show it.
func (f *editorFixture) moved(t *testing.T) {
	t.Helper()
	f.p.until(t, "the move", func() bool { return !f.s.files.moving })
	f.settled(t)
	f.tt.Frame()
}

// centerInTree scrolls the folder tree to put the folder p in its
// middle: a drag near the tree's edges scrolls it.
func (f *editorFixture) centerInTree(t *testing.T, p string) {
	t.Helper()
	tree := &f.s.files.tree
	for i := range tree.Rows() {
		if tree.Item(i) == p {
			tree.List.ScrollTo(i, ui.Center)
			f.tt.Frame()
			f.tt.Frame()
			return
		}
	}
	t.Fatalf("%s is not in the tree", p)
}

// tableRowCenter is a point on the name of the file table's row of
// name: the tree may show the same name.
func tableRowCenter(t *testing.T, tt *ui.Tester, name string) (x, y float32) {
	t.Helper()
	row, ok := tt.AccessByRole(ui.RoleRow, name)
	if !ok {
		t.Fatalf("no row %q; texts %q", name, tt.Texts())
	}
	r := row.Bounds
	return r.X + 60, r.Y + r.H/2
}

// dragOver presses at (x0, y0) and moves the pointer to (x1, y1) in
// steps, without letting go.
func dragOver(tt *ui.Tester, x0, y0, x1, y1 float32) {
	tt.Press(x0, y0)
	for k := 1; k <= 4; k++ {
		s := float32(k) / 4
		tt.Move(x0+(x1-x0)*s, y0+(y1-y0)*s)
	}
	tt.Frame()
}

// dragRow drags the table's row of name onto the row of onto.
func (f *editorFixture) dragRow(t *testing.T, name, onto string) {
	t.Helper()
	x0, y0 := tableRowCenter(t, f.tt, name)
	x1, y1 := tableRowCenter(t, f.tt, onto)
	dragTo(f.tt, x0, y0, x1, y1)
}

func (f *editorFixture) listed(name string) bool {
	return slices.ContainsFunc(f.s.files.entries, func(e remotefs.Entry) bool { return e.Name == name })
}

// Dragging a row onto a folder row moves it there; dragging one of the
// rows chosen moves them all; the listing shows it.
func TestFileMoveToFolderRow(t *testing.T) {
	f := newMoveFixture(t)
	tt, s := f.tt, f.s
	magpie := filepath.Join(f.dir, "magpie")

	// Over the folder, before letting go: the row and the hint show
	// where it would go.
	x0, y0 := tableRowCenter(t, tt, "deploy.sh")
	x1, y1 := tableRowCenter(t, tt, "magpie")
	dragOver(tt, x0, y0, x1, y1)
	if !tt.HasText(locales.DropToMove(magpie)) || s.files.moveHint != magpie || s.files.moveRowShown != "magpie" {
		t.Fatalf("no hint over magpie: %q", tt.Texts())
	}
	tt.Release(x1, y1)
	f.moved(t)
	if f.exists("deploy.sh") || !f.exists("magpie/deploy.sh") || f.listed("deploy.sh") {
		t.Fatalf("deploy.sh: here %v, in magpie %v, listed %v", f.exists("deploy.sh"), f.exists("magpie/deploy.sh"), f.listed("deploy.sh"))
	}
	if got := f.read(t, "magpie/deploy.sh"); got != deployScript {
		t.Errorf("magpie/deploy.sh holds %q", got)
	}
	if tt.HasText(locales.DropToMove(magpie)) {
		t.Error("the hint stays after the drop")
	}

	// Several chosen: a click, a Cmd-click and a Shift-click choose them,
	// and dragging one of them moves them all, a folder with them.
	tt.ClickAt(tableRowCenter(t, tt, "app.yaml"))
	x, y := tableRowCenter(t, tt, "big.log")
	tt.ClickAtWith(ui.Cmd, x, y)
	x, y = tableRowCenter(t, tt, "magpie")
	tt.ClickAtWith(ui.Cmd, x, y)
	tt.Frame()
	want := []string{"magpie", "app.yaml", "big.log"}
	if got := s.files.chosenNames(); !slices.Equal(got, want) {
		t.Fatalf("chosen %q, want %q", got, want)
	}
	x0, y0 = tableRowCenter(t, tt, "big.log")
	x1, y1 = tableRowCenter(t, tt, "rebel")
	dragOver(tt, x0, y0, x1, y1)
	// The badge beside the pointer counts them.
	if !tt.HasText(locales.DropToMove(filepath.Join(f.dir, "rebel"))) {
		t.Fatalf("no hint over rebel: %q", tt.Texts())
	}
	saveShot(t, tt, "file-move-several-en.png")
	tt.Release(x1, y1)
	f.moved(t)
	for _, n := range want {
		if f.exists(n) || !f.exists(filepath.Join("rebel", n)) || f.listed(n) {
			t.Errorf("%s: here %v, listed %v", n, f.exists(n), f.listed(n))
		}
	}
	if !f.exists("rebel/magpie/sub") || !f.exists("rebel/magpie/deploy.sh") {
		t.Error("magpie's content did not go with it")
	}
	if got := s.files.chosenNames(); len(got) != 0 {
		t.Errorf("chosen after the move %q", got)
	}
	// The tree shows the folder where it went, and not where it was.
	if subs := s.files.subdirs[f.dir]; slices.Contains(subs, magpie) || !slices.Contains(subs, filepath.Join(f.dir, "rebel")) {
		t.Errorf("tree of %s: %q", f.dir, subs)
	}

	// Files from the system's file manager dropped on a folder row still
	// upload, into the folder shown, as they did.
	local := filepath.Join(t.TempDir(), "report.txt")
	os.WriteFile(local, []byte("numbers"), 0o644)
	x, y = tableRowCenter(t, tt, "rebel")
	if !tt.DropFiles(x, y, local) {
		t.Fatal("the table took no files")
	}
	f.p.until(t, "the upload", func() bool { return f.a.transfers.active() == 0 && f.exists("report.txt") })
	if s.files.moving || f.a.moveReport != nil {
		t.Error("a file drop started a move")
	}

	// A press and release without moving is a click, and a double click
	// still opens a folder.
	tt.ClickAt(tableRowCenter(t, tt, "legacy.ini"))
	tt.Frame()
	if got := s.files.chosenNames(); !slices.Equal(got, []string{"legacy.ini"}) || !f.exists("legacy.ini") {
		t.Fatalf("click: chosen %q", got)
	}
	x, y = tableRowCenter(t, tt, "rebel")
	tt.ClickAt(x, y)
	tt.ClickAt(x, y)
	f.settled(t)
	if s.files.cwd != filepath.Join(f.dir, "rebel") {
		t.Fatalf("double click: cwd %s", s.files.cwd)
	}
}

// Dropping on a folder of the tree moves the rows there, in or out of
// the current folder; the up button takes them to the parent folder.
func TestFileMoveToTree(t *testing.T) {
	f := newMoveFixture(t)
	a, tt, s := f.a, f.tt, f.s
	os.MkdirAll(filepath.Join(f.dir, "srv", "www"), 0o755)
	a.openDir(s, filepath.Join(f.dir, "rebel"))
	f.settled(t)
	a.openDir(s, filepath.Join(f.dir, "srv"))
	f.settled(t)
	// Into rebel, from srv: a folder the table doesn't show.
	os.WriteFile(filepath.Join(f.dir, "srv", "upgrade-magpie.sh"), []byte("#!/bin/sh\n"), 0o755)
	a.openDir(s, filepath.Join(f.dir, "srv"))
	f.settled(t)
	tt.Frame()
	rebel := filepath.Join(f.dir, "rebel")
	f.centerInTree(t, rebel)
	x0, y0 := tableRowCenter(t, tt, "upgrade-magpie.sh")
	x1, y1 := treeRowCenter(t, tt, rebel)
	dragOver(tt, x0, y0, x1, y1)
	if !tt.HasText(locales.DropToMove(rebel)) {
		t.Fatalf("no hint over the tree's rebel: %q", tt.Texts())
	}
	saveShot(t, tt, "file-move-tree-en.png")
	tt.Release(x1, y1)
	f.moved(t)
	if !f.exists("rebel/upgrade-magpie.sh") || f.exists("srv/upgrade-magpie.sh") || f.listed("upgrade-magpie.sh") {
		t.Fatalf("upgrade-magpie.sh: in rebel %v, in srv %v", f.exists("rebel/upgrade-magpie.sh"), f.exists("srv/upgrade-magpie.sh"))
	}

	// A folder too, which the tree then shows where it went.
	www := filepath.Join(f.dir, "srv", "www")
	f.centerInTree(t, rebel)
	x0, y0 = tableRowCenter(t, tt, "www")
	x1, y1 = treeRowCenter(t, tt, rebel)
	dragTo(tt, x0, y0, x1, y1)
	f.moved(t)
	if !f.exists("rebel/www") || f.exists("srv/www") {
		t.Fatalf("www: in rebel %v, in srv %v", f.exists("rebel/www"), f.exists("srv/www"))
	}
	if slices.Contains(s.files.subdirs[filepath.Join(f.dir, "srv")], www) {
		t.Errorf("the tree still has %s", www)
	}
	f.p.until(t, "rebel's folders", func() bool {
		return slices.Contains(s.files.subdirs[rebel], filepath.Join(rebel, "www"))
	})

	// The up button: into the folder above.
	a.openDir(s, rebel)
	f.settled(t)
	tt.Frame()
	up, ok := tt.AccessByRole(ui.RoleButton, locales.ParentFolder())
	if !ok {
		t.Fatal("no up button")
	}
	x0, y0 = tableRowCenter(t, tt, "upgrade-magpie.sh")
	x1, y1 = up.Bounds.X+up.Bounds.W/2, up.Bounds.Y+up.Bounds.H/2
	dragOver(tt, x0, y0, x1, y1)
	if !tt.HasText(locales.DropToMove(f.dir)) {
		t.Fatalf("no hint over the up button: %q", tt.Texts())
	}
	tt.Release(x1, y1)
	f.moved(t)
	if !f.exists("upgrade-magpie.sh") || f.exists("rebel/upgrade-magpie.sh") {
		t.Fatal("the up button did not take upgrade-magpie.sh up")
	}

	// A folder of the path bar's breadcrumbs, above the current one.
	a.settings.FilePathBreadcrumbs = true
	a.openDir(s, filepath.Join(rebel, "www"))
	f.settled(t)
	os.WriteFile(filepath.Join(rebel, "www", "index.html"), nil, 0o644)
	a.openDir(s, filepath.Join(rebel, "www"))
	f.settled(t)
	tt.Frame()
	crumb, ok := tt.AccessByRole(ui.RoleButton, rebel)
	if !ok {
		t.Fatalf("no breadcrumb of %s", rebel)
	}
	x0, y0 = tableRowCenter(t, tt, "index.html")
	dragTo(tt, x0, y0, crumb.Bounds.X+crumb.Bounds.W/2, crumb.Bounds.Y+crumb.Bounds.H/2)
	f.moved(t)
	if !f.exists("rebel/index.html") || f.exists("rebel/www/index.html") {
		t.Fatal("the breadcrumb did not take index.html")
	}
}

// What can't be a move does nothing: a folder onto itself or into a
// folder inside it, rows onto their own folder, a file onto a file.
func TestFileMoveRefused(t *testing.T) {
	f := newMoveFixture(t)
	a, tt, s := f.a, f.tt, f.s
	magpie, sub := filepath.Join(f.dir, "magpie"), filepath.Join(f.dir, "magpie", "sub")
	same := func(what string) {
		t.Helper()
		f.moved(t)
		if !f.exists("magpie/sub") || !f.exists("deploy.sh") || !f.exists("app.yaml") || a.moveReport != nil || a.replace != nil {
			t.Fatalf("%s changed something: report %+v, question %+v", what, a.moveReport, a.replace)
		}
	}
	// Onto itself.
	x0, y0 := tableRowCenter(t, tt, "magpie")
	dragOver(tt, x0, y0, x0+30, y0+1)
	if s.files.moveHint != "" {
		t.Errorf("magpie over itself shows %q", s.files.moveHint)
	}
	tt.Release(x0+30, y0+1)
	same("magpie onto itself")
	// A file onto a file.
	f.dragRow(t, "deploy.sh", "app.yaml")
	same("deploy.sh onto app.yaml")

	// Into a folder inside it, in the tree; onto its own folder.
	s.files.tree.Open.Add(magpie)
	tt.Frame()
	f.p.until(t, "magpie's folders", func() bool { return s.files.subdirs[magpie] != nil })
	tt.Frame()
	f.centerInTree(t, sub)
	x1, y1 := treeRowCenter(t, tt, sub)
	dragOver(tt, x0, y0, x1, y1)
	if s.files.moveHint != "" || tt.HasText(locales.DropToMove(sub)) {
		t.Errorf("magpie over magpie/sub shows %q", s.files.moveHint)
	}
	tt.Release(x1, y1)
	same("magpie into magpie/sub")
	f.centerInTree(t, f.dir)
	x0, y0 = tableRowCenter(t, tt, "deploy.sh")
	x1, y1 = treeRowCenter(t, tt, f.dir)
	dragOver(tt, x0, y0, x1, y1)
	if s.files.moveHint != "" {
		t.Errorf("deploy.sh over its own folder shows %q", s.files.moveHint)
	}
	tt.Release(x1, y1)
	same("deploy.sh onto its own folder")

	// A header drags no rows.
	hx, hy := tableRowCenter(t, tt, "magpie")
	if r, ok := tt.Find(locales.ColName()); ok {
		dragTo(tt, r.X+r.W/2, r.Y+r.H/2, hx, hy)
	}
	same("a header dragged onto magpie")

	// Without SFTP, or while a move runs, rows don't drag.
	rows := a.fileMoveRows(s, s.files.rows())
	if rows([]int{0}) == nil {
		t.Fatal("rows don't drag")
	}
	s.files.moving = true
	if rows([]int{0}) != nil {
		t.Error("rows drag while a move runs")
	}
	s.files.moving = false
	other := &Session{}
	other.files.init()
	other.files.cwd = f.dir
	if a.fileMoveRows(other, s.files.rows())([]int{0}) != nil {
		t.Error("rows drag without SFTP")
	}
	d := &fileMoveDrag{s: s, dir: f.dir, names: []string{"deploy.sh"}}
	if d.takes(other, magpie) || !d.takes(s, magpie) {
		t.Error("another session's panel takes the rows")
	}
}

// A taken name asks first: declining leaves both, replacing replaces a
// file; a folder is never merged or replaced, which the report says,
// and what could move moved.
func TestFileMoveConflict(t *testing.T) {
	f := newMoveFixture(t)
	a, tt, s := f.a, f.tt, f.s
	rebel := filepath.Join(f.dir, "rebel")
	os.WriteFile(filepath.Join(rebel, "app.yaml"), []byte("old: true\n"), 0o644)

	f.dragRow(t, "app.yaml", "rebel")
	f.p.until(t, "the question", func() bool { return a.replace != nil && !s.files.moving })
	tt.Frame()
	if !tt.HasText(locales.ReplaceTitle()) || !tt.HasText(locales.ReplaceBody(1, rebel)) {
		t.Fatalf("no question; texts %q", tt.Texts())
	}
	saveShot(t, tt, "file-move-replace-en.png")
	if err := tt.Click(locales.Cancel()); err != nil {
		t.Fatal(err)
	}
	f.moved(t)
	if a.replace != nil || a.moveReport != nil || f.read(t, "app.yaml") != appYAML || f.read(t, "rebel/app.yaml") != "old: true\n" {
		t.Fatalf("declining changed something: question %+v, report %+v", a.replace, a.moveReport)
	}

	// Replace, with another file beside it that moves at once.
	tt.ClickAt(tableRowCenter(t, tt, "app.yaml"))
	x, y := tableRowCenter(t, tt, "legacy.ini")
	tt.ClickAtWith(ui.Cmd, x, y)
	f.dragRow(t, "app.yaml", "rebel")
	f.p.until(t, "the question", func() bool { return a.replace != nil && !s.files.moving })
	if !f.exists("rebel/legacy.ini") || f.exists("legacy.ini") {
		t.Error("legacy.ini, whose name is free, waited for the question")
	}
	if err := tt.Click(locales.Replace()); err != nil {
		t.Fatal(err)
	}
	f.moved(t)
	if f.exists("app.yaml") || f.read(t, "rebel/app.yaml") != appYAML || a.moveReport != nil {
		t.Fatalf("replace: app.yaml %v; report %+v", f.exists("app.yaml"), a.moveReport)
	}

	// A folder onto a folder of the same name, beside a file: the file
	// moves, the folder stays, and the report says why.
	os.MkdirAll(filepath.Join(rebel, "magpie"), 0o755)
	tt.ClickAt(tableRowCenter(t, tt, "magpie"))
	x, y = tableRowCenter(t, tt, "big.log")
	tt.ClickAtWith(ui.Cmd, x, y)
	f.dragRow(t, "magpie", "rebel")
	f.moved(t)
	if a.replace != nil {
		t.Fatal("asked to replace a folder")
	}
	r := a.moveReport
	if r == nil || len(r.failed) != 1 || r.failed[0].name != "magpie" || r.moved != 1 {
		t.Fatalf("report %+v", r)
	}
	if !tt.HasText(locales.MoveFailedTitle(1)) || !tt.HasText(locales.MoveFolderExists("magpie")) || !tt.HasText(locales.MoveOthersMoved(1, rebel)) {
		t.Fatalf("report shows %q", tt.Texts())
	}
	if !f.exists("magpie/sub") || !f.exists("rebel/big.log") || f.exists("big.log") {
		t.Errorf("magpie %v, big.log moved %v", f.exists("magpie/sub"), f.exists("rebel/big.log"))
	}
	saveShot(t, tt, "file-move-failed-en.png")
	if err := tt.Click(locales.Ok()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.moveReport != nil {
		t.Fatal("OK left the report")
	}

	// An item gone from the server since it was listed: the others move,
	// the report says which one did not and why.
	tt.ClickAt(tableRowCenter(t, tt, "deploy.sh"))
	x, y = tableRowCenter(t, tt, "a.out")
	tt.ClickAtWith(ui.Cmd, x, y)
	os.Remove(filepath.Join(f.dir, "a.out"))
	f.dragRow(t, "deploy.sh", "magpie")
	f.moved(t)
	if r := a.moveReport; r == nil || len(r.failed) != 1 || r.failed[0].name != "a.out" || !os.IsNotExist(r.failed[0].err) {
		t.Fatalf("report %+v", r)
	}
	if !f.exists("magpie/deploy.sh") || !tt.HasText("a.out") {
		t.Errorf("deploy.sh moved %v; texts %q", f.exists("magpie/deploy.sh"), tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.moveReport != nil {
		t.Fatal("Escape left the report")
	}
}

// With a search, only the rows it shows drag: those chosen before it
// hid them stay. Sorted, the rows drag by name, not by place.
func TestFileMoveSearchSort(t *testing.T) {
	f := newMoveFixture(t)
	p, tt, s := f.p, f.tt, f.s
	tt.ClickAt(tableRowCenter(t, tt, "app.yaml"))
	for _, n := range []string{"legacy.ini", "deploy.sh"} {
		x, y := tableRowCenter(t, tt, n)
		tt.ClickAtWith(ui.Cmd, x, y)
	}
	openFileSearch(t, p, tt, &s.files, "a")
	// Sorted by size, largest first.
	for range 2 {
		if err := tt.Click(locales.ColSize()); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if s.files.sort.Column != "size" || !s.files.sort.Descending {
		t.Fatalf("sort %+v", s.files.sort)
	}
	if got := s.files.chosenNames(); len(got) != 2 || !slices.Contains(got, "app.yaml") || !slices.Contains(got, "legacy.ini") {
		t.Fatalf("chosen %q", got)
	}
	f.dragRow(t, "app.yaml", "magpie")
	f.moved(t)
	if !f.exists("magpie/app.yaml") || !f.exists("magpie/legacy.ini") || !f.exists("deploy.sh") || f.exists("magpie/deploy.sh") {
		t.Fatalf("app.yaml %v, legacy.ini %v, deploy.sh stayed %v", f.exists("magpie/app.yaml"), f.exists("magpie/legacy.ini"), f.exists("deploy.sh"))
	}
	if got := shownNames(&s.files); slices.Contains(got, "app.yaml") || !slices.Contains(got, "a.out") {
		t.Errorf("shown %q", got)
	}
}
