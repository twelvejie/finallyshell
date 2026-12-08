package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"finallyshell/locales"

	"github.com/egoist/mygo/ui"
)

func TestRemoteClipboardCopyMenuAndShortcut(t *testing.T) {
	a, p, tt, s, remote := newSearchFixture(t)
	if err := os.Mkdir(filepath.Join(remote, "src", "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	p.SetLocale("en")
	menu := tableMenu(t, tt, "alpha.txt")
	if copyIndex := slices.Index(menu, locales.Copy()); copyIndex < 0 || slices.Index(menu, locales.RightClickPaste()) != copyIndex+1 {
		t.Fatalf("copy should be immediately before paste in %q", menu)
	}
	tt.SetClipboard("original")
	if err := tt.ChooseMenuItem(locales.Copy()); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != "original" {
		t.Fatalf("pending copy changed clipboard to %q", got)
	}
	p.until(t, "menu copy", func() bool { return len(a.transfers.jobs) == 1 && a.transfers.jobs[0].finished() })
	first := a.transfers.clipboardDir
	if first == "" {
		t.Fatal(a.transfers.jobs[0].err)
	}
	assertClipboardFiles(t, tt, filepath.Join(first, "alpha.txt"))

	tt.ClickAt(rowCenter(t, tt, "alpha.txt"))
	x, y := rowCenter(t, tt, "src")
	tt.ClickAtWith(ui.Cmd, x, y)
	tt.Key(ui.Cmd, ui.KeyC)
	tt.Frame()
	assertClipboardFiles(t, tt, filepath.Join(first, "alpha.txt"))
	p.until(t, "shortcut copy", func() bool { return len(a.transfers.jobs) == 2 && a.transfers.jobs[1].finished() })
	second := a.transfers.clipboardDir
	if second == first {
		t.Fatalf("shortcut copy did not replace previous copy: %v", a.transfers.jobs[1].err)
	}
	assertClipboardFiles(t, tt, filepath.Join(second, "alpha.txt"), filepath.Join(second, "src"))
	if info, err := os.Stat(filepath.Join(second, "src", "empty")); err != nil || !info.IsDir() {
		t.Fatalf("empty subfolder was not copied: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(second, "src", "main.go")); err != nil || string(got) != "package main\n" {
		t.Fatalf("copied file content = %q, %v", got, err)
	}
	a.transfers.clipboardIO.Wait()
	assertClipboardDirRemoved(t, first)

	// A selected row must not claim the path input's copy shortcut.
	search, ok := tt.Find(locales.SearchFiles())
	if !ok {
		t.Fatal("missing file search button")
	}
	tt.ClickAt(search.X-16, search.Y+search.H/2)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	tt.Frame()
	if len(a.transfers.jobs) != 2 || tt.Clipboard() != s.files.pathEdit {
		t.Fatalf("path field copy: %d jobs, clipboard %q", len(a.transfers.jobs), tt.Clipboard())
	}
	a.CloseAll()
	assertClipboardDirRemoved(t, second)
}

func TestRemoteClipboardCopyShortcutModifiersAndRepeat(t *testing.T) {
	a, p, tt, s, _ := newSearchFixture(t)
	tt.ClickAt(rowCenter(t, tt, "alpha.txt"))
	if !s.files.chosen.Has("alpha.txt") || !tt.Focused("alpha.txt") {
		t.Fatal("the file table must have a focused selection")
	}

	// Spell out the platform modifiers independently of ui.Cmd.
	copyMod, otherMod := ui.Ctrl, ui.Super
	if runtime.GOOS == "darwin" {
		copyMod, otherMod = ui.Super, ui.Ctrl
	}
	tt.Key(otherMod, ui.KeyC)
	if n := len(a.transfers.jobs); n != 0 {
		t.Fatalf("copy with the other platform's modifier queued %d transfers", n)
	}

	tt.Key(copyMod, ui.KeyC)
	if n := len(a.transfers.jobs); n != 1 {
		t.Fatalf("one copy press queued %d transfers, want 1", n)
	}
	first := a.transfers.jobs[0]
	if first.sess != s || first.dir != download || first.copyID == 0 {
		t.Fatal("the copy press did not queue a clipboard download for this session")
	}
	for range 3 {
		tt.KeyRepeat(copyMod, ui.KeyC)
	}
	tt.KeyUp(ui.KeyC)
	if n := len(a.transfers.jobs); n != 1 {
		t.Fatalf("auto-repeat queued %d transfers, want 1", n)
	}
	p.until(t, "first shortcut copy", first.finished)

	tt.Key(copyMod, ui.KeyC)
	if n := len(a.transfers.jobs); n != 2 {
		t.Fatalf("a fresh copy press left %d transfers, want 2", n)
	}
	p.until(t, "second shortcut copy", a.transfers.jobs[1].finished)

	if runtime.GOOS == "darwin" {
		// The macOS Edit menu can deliver Cmd+C as a Copy command.
		tt.Command("copy")
		if n := len(a.transfers.jobs); n != 3 {
			t.Fatalf("the macOS Copy command left %d transfers, want 3", n)
		}
		p.until(t, "macOS Copy command", a.transfers.jobs[2].finished)
	}
}

func TestRemoteClipboardCopyTerminalFocus(t *testing.T) {
	a, p := testApp(t)
	s, conn := addTerm(t, a, "files", "127.0.0.1", false)
	t.Cleanup(a.CloseAll) // localSFTP's cleanup must close both pipe ends first.
	a.active = 0
	s.files.cwd = filepath.ToSlash(t.TempDir())
	s.files.pathEdit = s.files.cwd
	s.sftp = localSFTP(t)
	tt := ui.NewTester(a.View, 1280, 820)
	p.tt = tt

	const name = "ld-2.12.so"
	tt.ClickAt(rowCenter(t, tt, name))
	if !s.files.chosen.Has(name) || !tt.Focused(name) {
		t.Fatal("the file table must have a focused selection")
	}
	if err := tt.Click("Terminal"); err != nil {
		t.Fatal(err)
	}
	if !tt.Focused("Terminal") || !s.files.chosen.Has(name) {
		t.Fatal("the terminal must have focus while the file stays selected")
	}
	term := s.term()
	conn.sent(t, term)
	const clipboard = "keep this"
	tt.SetClipboard(clipboard)
	tt.Key(ui.Ctrl, ui.KeyC)
	if got := conn.sent(t, term); got != "\x03" {
		t.Errorf("terminal sent %q for Ctrl+C, want %q", got, "\x03")
	}
	if n := len(a.transfers.jobs); n != 0 {
		t.Errorf("Ctrl+C in the terminal queued %d transfers", n)
	}
	if got := tt.Clipboard(); got != clipboard {
		t.Errorf("Ctrl+C in the terminal changed the clipboard to %q", got)
	}
}

func TestRemoteClipboardCopyMenuShots(t *testing.T) {
	if os.Getenv("SHOT_DIR") == "" {
		t.Skip("SHOT_DIR is not set")
	}
	a, p, _, s, _ := newSearchFixture(t)
	s.files.pathEdit = "/srv/example"
	s.files.tree.Open.Remove("/")
	tt := ui.NewTester(func(c *ui.Context) {
		c.SetMenuPresentation(ui.PopoverMenus)
		a.View(c)
	}, 1280, 820)
	p.tt = tt
	for _, lang := range []string{"en", "zh-Hans"} {
		p.SetLocale(lang)
		tt.Frame()
		if menu := tableMenu(t, tt, "alpha.txt"); !slices.Contains(menu, locales.Copy()) {
			t.Fatalf("%s copy action missing from %q", lang, menu)
		}
		saveShot(t, tt, "sftp-copy-menu-"+lang+".png")
		tt.CloseMenu()
	}
}

func TestRemoteClipboardCopyFailureAndCancellation(t *testing.T) {
	a, p, tt, s, _ := newSearchFixture(t)
	tt.SetClipboard("keep this")
	a.copyRemoteFiles(s, []string{"alpha.txt", "missing.txt"})
	failed := a.transfers.jobs[0]
	failedDir := failed.copyDir
	p.until(t, "failed copy", failed.finished)
	if failed.state != transferFailed || tt.Clipboard() != "keep this" {
		t.Fatalf("failed copy: state %v, clipboard %q", failed.state, tt.Clipboard())
	}

	a.copyRemoteFiles(s, []string{"alpha.txt"})
	canceled := a.transfers.jobs[1]
	canceledDir := canceled.copyDir
	a.cancelTransfer(canceled)
	p.until(t, "canceled copy", canceled.finished)
	if canceled.state != transferCanceled || tt.Clipboard() != "keep this" {
		t.Fatalf("canceled copy: state %v, clipboard %q", canceled.state, tt.Clipboard())
	}

	p.SetLocale("en")
	p.clipboardErr = errors.New("native write error")
	a.copyRemoteFiles(s, []string{"alpha.txt"})
	write := a.transfers.jobs[2]
	writeDir := write.copyDir
	p.until(t, "failed clipboard write", write.finished)
	if write.state != transferFailed || tt.Clipboard() != "keep this" {
		t.Fatalf("failed write: state %v, clipboard %q", write.state, tt.Clipboard())
	}
	if got := transferErrorText(write.err); got != "Could not write to the clipboard: native write error" {
		t.Errorf("English error = %q", got)
	}
	p.SetLocale("zh-Hans")
	if got := transferErrorText(write.err); got != "无法写入剪贴板：native write error" {
		t.Errorf("Chinese error = %q", got)
	}
	a.transfers.clipboardIO.Wait()
	for _, dir := range []string{failedDir, canceledDir, writeDir} {
		assertClipboardDirRemoved(t, dir)
	}
}

func TestRemoteClipboardCopyLatestRequestWins(t *testing.T) {
	a, p := testApp(t)
	tt := ui.NewTester(a.View, 1280, 820)
	p.tt = tt
	t.Cleanup(a.CloseAll)
	stage := func(name string) (*transferJob, []string) {
		dir, err := a.transfers.newClipboardDir()
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		return &transferJob{copyID: a.transfers.nextClipboardCopy(), copyDir: dir}, []string{file}
	}
	old, oldPaths := stage("older.txt")
	oldDir := old.copyDir
	newer, newerPaths := stage("newer.txt")
	if err := a.finishClipboardCopy(context.Background(), newer, newerPaths, nil); err != nil {
		t.Fatal(err)
	}
	if err := a.finishClipboardCopy(context.Background(), old, oldPaths, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("stale copy returned %v", err)
	}
	assertClipboardFiles(t, tt, newerPaths...)
	a.transfers.clipboardIO.Wait()
	assertClipboardDirRemoved(t, oldDir)

	latest, latestPaths := stage("pending.txt")
	latestDir := latest.copyDir
	a.transfers.jobs = []*transferJob{latest}
	a.CloseAll()
	if err := a.finishClipboardCopy(context.Background(), latest, latestPaths, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("completion after exit returned %v", err)
	}
	assertClipboardDirRemoved(t, latestDir)
	assertClipboardDirRemoved(t, filepath.Dir(newerPaths[0]))
}

func TestRemoteClipboardCopyLinuxFormats(t *testing.T) {
	paths := []string{filepath.Join(t.TempDir(), "a b"), filepath.Join(t.TempDir(), "第二个")}
	data, err := fileClipboardData(paths, "linux")
	if err != nil {
		t.Fatal(err)
	}
	files, err := data.Files()
	if err != nil || !slices.Equal(files, paths) {
		t.Fatalf("file list = %v, %v", files, err)
	}
	uris, err := data.URLs()
	if err != nil || len(uris) != len(paths) || !strings.Contains(uris[0], "a%20b") {
		t.Fatalf("URIs = %v, %v", uris, err)
	}
	gnome, err := data.Read(gnomeCopiedFiles)
	if err != nil || string(gnome) != "copy\n"+strings.Join(uris, "\n") {
		t.Fatalf("GNOME copy data = %q, %v", gnome, err)
	}
}

func TestRemoteClipboardCopySupersedesActiveCopies(t *testing.T) {
	a, _ := testApp(t)
	q := &a.transfers
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	running := &transferJob{copyID: 1, state: transferRunning, cancel: cancel}
	waiting := &transferJob{copyID: 2, state: transferWaiting}
	other := &transferJob{state: transferWaiting}
	q.jobs = []*transferJob{running, waiting, other}
	q.clipboardID = 2
	if id := q.nextClipboardCopy(); id != 3 || ctx.Err() != context.Canceled || waiting.state != transferCanceled || other.state != transferWaiting {
		t.Fatalf("copy %d: running %v, waiting %v, other %v", id, ctx.Err(), waiting.state, other.state)
	}
}

func TestCleanClipboardCopies(t *testing.T) {
	tmp := t.TempDir()
	now := time.Now()
	old := now.Add(-2 * clipboardRootGrace)
	root := func(name string, lock bool, mtime time.Time) (string, *os.File) {
		t.Helper()
		dir := filepath.Join(tmp, clipboardTempPrefix+name)
		if err := os.MkdirAll(filepath.Join(dir, "1"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "1", "staged.txt"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		var f *os.File
		if lock {
			var err error
			if f, err = lockClipboardRoot(filepath.Join(dir, clipboardLockName)); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { f.Close() })
		}
		if err := os.Chtimes(dir, mtime, mtime); err != nil {
			t.Fatal(err)
		}
		return dir, f
	}
	live, _ := root("live", true, old)          // another running instance
	crashed, lock := root("crashed", true, old) // its instance has exited
	lock.Close()
	unlocked, _ := root("unlocked", false, old) // no lock file at all
	fresh, _ := root("fresh", false, now)       // just created, not yet locked
	other, err := os.MkdirTemp(tmp, "other-")
	if err != nil {
		t.Fatal(err)
	}
	target := t.TempDir()
	if err := os.Symlink(target, filepath.Join(tmp, clipboardTempPrefix+"link")); err != nil {
		t.Fatal(err)
	}

	cleanClipboardCopies(tmp, now)
	assertClipboardDirRemoved(t, crashed)
	assertClipboardDirRemoved(t, unlocked)
	for _, dir := range []string{filepath.Join(live, "1", "staged.txt"), fresh, other, target, filepath.Join(tmp, clipboardTempPrefix+"link")} {
		if _, err := os.Lstat(dir); err != nil {
			t.Errorf("%s was removed: %v", dir, err)
		}
	}
}

func TestRemoteClipboardCopyRootLockAndRecreate(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp)
	t.Setenv("TEMP", tmp)
	a, p, tt, _, _ := newSearchFixture(t)
	copyAlpha := func(n int) string {
		t.Helper()
		tt.ClickAt(rowCenter(t, tt, "alpha.txt"))
		tt.Key(ui.Cmd, ui.KeyC)
		tt.Frame()
		p.until(t, "copy", func() bool { return len(a.transfers.jobs) == n && a.transfers.jobs[n-1].finished() })
		dir := a.transfers.clipboardDir
		if job := a.transfers.jobs[n-1]; job.err != nil || dir == "" {
			t.Fatalf("copy %d failed: %v", n, job.err)
		}
		assertClipboardFiles(t, tt, filepath.Join(dir, "alpha.txt"))
		return dir
	}
	first := copyAlpha(1)
	root := filepath.Dir(first)
	if filepath.Dir(root) != tmp || !strings.HasPrefix(filepath.Base(root), clipboardTempPrefix) {
		t.Fatalf("staging root %q is not in %q", root, tmp)
	}
	// A second instance starting up later keeps this one's root.
	cleanClipboardCopies(tmp, time.Now().Add(2*clipboardRootGrace))
	if _, err := os.Stat(filepath.Join(first, "alpha.txt")); err != nil {
		t.Fatalf("cleanup removed a running instance's copy: %v", err)
	}

	// A temp cleaner removes the root from under the running app.
	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	second := copyAlpha(2)
	newRoot := filepath.Dir(second)
	if newRoot == root {
		t.Fatal("the removed root was reused")
	}
	if !clipboardRootInUse(filepath.Join(newRoot, clipboardLockName)) {
		t.Fatal("the recreated root is not marked as in use")
	}
	a.CloseAll()
	assertClipboardDirRemoved(t, newRoot)
}

func assertClipboardFiles(t *testing.T, tt *ui.Tester, want ...string) {
	t.Helper()
	got, err := tt.ClipboardData().Files()
	slices.Sort(got)
	slices.Sort(want)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("clipboard = %v, %v, want %v", got, err, want)
	}
}

func assertClipboardDirRemoved(t *testing.T, dir string) {
	t.Helper()
	if dir == "" {
		t.Fatal("missing staging directory")
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("staging directory %q still exists: %v", dir, err)
	}
}
