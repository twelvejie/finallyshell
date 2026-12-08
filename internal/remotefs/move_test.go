package remotefs

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestMove(t *testing.T) {
	c := newTestClient(t)
	dir := t.TempDir()
	at := func(p ...string) string { return filepath.Join(append([]string{dir}, p...)...) }
	for _, d := range []string{"magpie/sub", "rebel", "other/upgrade-magpie.sh"} {
		if err := os.MkdirAll(at(d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, at("upgrade-magpie.sh"), []byte("new"))
	writeFile(t, at("notes.txt"), []byte("notes"))
	writeFile(t, at("rebel", "notes.txt"), []byte("old"))
	if err := os.Symlink("rebel", at("to-rebel")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(at("rebel", "magpie", "sub"), at("to-sub")); err != nil {
		t.Fatal(err)
	}
	ok := func(errs []error) bool { return !slices.ContainsFunc(errs, func(err error) bool { return err != nil }) }

	// A folder goes into another folder, with what it holds.
	if errs := Move(c, dir, []string{"magpie"}, at("rebel"), false); !ok(errs) {
		t.Fatalf("move magpie: %v", errs)
	}
	if _, err := os.Stat(at("rebel", "magpie", "sub")); err != nil {
		t.Errorf("magpie's folder did not go with it: %v", err)
	}
	// Into the folder they are in, directly or through a link: nothing.
	for _, to := range []string{at("rebel"), at("to-rebel"), at("rebel", "magpie", "..")} {
		if errs := Move(c, at("rebel"), []string{"magpie", "ghost"}, to, false); !ok(errs) {
			t.Errorf("into %s: %v", to, errs)
		}
	}
	// Never into itself or a folder inside it, also through a link.
	for _, into := range []string{at("rebel"), at("rebel", "magpie", "sub"), at("to-sub")} {
		if errs := Move(c, dir, []string{"rebel"}, into, false); !errors.Is(errs[0], ErrMoveIntoItself) {
			t.Errorf("rebel into %s: %v", into, errs)
		}
	}
	// A taken name: refused, unless replacing a file with a file; the
	// others go.
	writeFile(t, at("a.txt"), []byte("a"))
	errs := Move(c, dir, []string{"notes.txt", "a.txt"}, at("to-rebel"), false)
	if !errors.As(errs[0], new(*ExistsError)) || errs[1] != nil {
		t.Fatalf("onto a taken name: %v", errs)
	}
	if got, _ := os.ReadFile(at("rebel", "notes.txt")); string(got) != "old" {
		t.Errorf("a refused move changed the file there: %q", got)
	}
	if _, err := os.Stat(at("rebel", "a.txt")); err != nil {
		t.Errorf("a.txt did not move: %v", err)
	}
	if errs := Move(c, dir, []string{"notes.txt"}, at("to-rebel"), true); !ok(errs) {
		t.Fatalf("replace notes.txt: %v", errs)
	}
	if got, _ := os.ReadFile(at("rebel", "notes.txt")); string(got) != "notes" {
		t.Errorf("rebel/notes.txt holds %q", got)
	}
	if _, err := os.Lstat(at("notes.txt")); !os.IsNotExist(err) {
		t.Errorf("notes.txt is still there: %v", err)
	}
	// A file over a folder, and a folder over a folder: refused even
	// with replace.
	os.MkdirAll(at("other", "rebel"), 0o755)
	errs = Move(c, dir, []string{"upgrade-magpie.sh", "rebel"}, at("other"), true)
	var folder *FolderExistsError
	if !errors.As(errs[0], &folder) || folder.Name != "upgrade-magpie.sh" || !errors.As(errs[1], &folder) {
		t.Errorf("over a folder: %v", errs)
	}
	if got, _ := os.ReadFile(at("upgrade-magpie.sh")); string(got) != "new" {
		t.Errorf("upgrade-magpie.sh holds %q", got)
	}
	// A link moves as a link.
	if errs := Move(c, dir, []string{"to-sub"}, at("other"), false); !ok(errs) {
		t.Fatal(errs)
	}
	if fi, err := os.Lstat(at("other", "to-sub")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link: %v %v", fi, err)
	}
	if errs := Move(c, dir, []string{"ghost", "..", "x/y"}, at("other"), false); !errors.Is(errs[0], os.ErrNotExist) ||
		!errors.Is(errs[1], ErrBadName) || !errors.Is(errs[2], ErrBadName) {
		t.Errorf("bad names: %v", errs)
	}
}
