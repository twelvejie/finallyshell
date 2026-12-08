package app

import (
	"os"
	"path"
	"slices"
	"testing"

	"finallyshell/locales"
)

func TestSharedSFTPMenuDefaults(t *testing.T) {
	f := newEditorFixture(t)
	tt := f.tt
	wantTable := []string{
		locales.Edit(), "-", locales.Download(), locales.DownloadTo(), "-",
		locales.Copy(), locales.RightClickPaste(), locales.UploadFiles(), locales.UploadFolder(), locales.UploadAsArchive(), "-",
		locales.NewFolder(), locales.NewFile(), "-", locales.Rename(), locales.ChangePermissions(), locales.Delete(), "-",
		locales.Refresh(), locales.CopyPath(),
	}
	if got := tableMenu(t, tt, "app.yaml"); !slices.Equal(got, wantTable) {
		t.Errorf("file table menu %q, want %q", got, wantTable)
	}

	tt.CloseMenu()
	dir := path.Join(f.dir, "srv")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f.a.openDir(f.s, f.dir)
	f.settled(t)
	f.showInTree(t, dir)
	tt.RightClickAt(treeRowCenter(t, tt, dir))
	wantTree := []string{
		locales.OpenFolder(), "-", locales.DownloadAsArchive(), "-", locales.UploadFiles(), locales.UploadFolder(), locales.UploadAsArchive(), "-",
		locales.NewFolder(), locales.NewFile(), "-", locales.Rename(), locales.ChangePermissions(), locales.Delete(), "-",
		locales.Refresh(), locales.CopyPath(),
	}
	if got := tt.Menu(); !slices.Equal(got, wantTree) {
		t.Errorf("folder tree menu %q, want %q", got, wantTree)
	}
}
