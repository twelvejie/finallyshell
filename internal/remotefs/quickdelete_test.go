package remotefs

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRemoveCommandUsesLiteralNames(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires a Unix shell and filenames")
	}
	for _, shell := range []string{"sh", "fish", "tcsh"} {
		t.Run(shell, func(t *testing.T) {
			if _, err := exec.LookPath(shell); err != nil && shell != "sh" {
				t.Skipf("%s is not installed", shell)
			}
			dir := filepath.Join(t.TempDir(), "folder's files")
			keep := filepath.Join(dir, "unselected")
			if err := os.MkdirAll(keep, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(keep, filepath.Join(dir, "selected-link")); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(dir, "selected-folder", "child"), 0o755); err != nil {
				t.Fatal(err)
			}
			literal := "-leading \\' $ *\n!"
			if err := os.WriteFile(filepath.Join(dir, literal), nil, 0o644); err != nil {
				t.Fatal(err)
			}
			picks := []string{literal, "selected-folder", "selected-link"}
			input, err := removeInput(dir, picks)
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range append(picks, dir) {
				if strings.Contains(removeCommand, name) {
					t.Errorf("operand %q occurs in the command", name)
				}
			}
			cmd := exec.Command(shell, "-c", removeCommand)
			cmd.Stdin = strings.NewReader(input)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("rm failed: %v\n%s", err, out)
			}
			for _, name := range picks {
				if _, err := os.Lstat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("%q still exists: %v", name, err)
				}
			}
			if _, err := os.Stat(keep); err != nil {
				t.Fatalf("symlink target was removed: %v", err)
			}
		})
	}
}

func TestRemoveInputRejectsNonLeafNames(t *testing.T) {
	for _, names := range [][]string{nil, {""}, {"."}, {".."}, {"/"}, {"ok", "../outside"}, {"bad\x00name"}} {
		if _, err := removeInput("/dir", names); !errors.Is(err, ErrBadName) {
			t.Errorf("names %q: %v", names, err)
		}
	}
	for _, dir := range []string{"relative", "/bad\x00directory"} {
		if _, err := removeInput(dir, []string{"file"}); !errors.Is(err, ErrBadName) {
			t.Errorf("directory %q: %v", dir, err)
		}
	}
}

func TestRemoveCommandBatchesLargeSelection(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires Unix xargs and rm")
	}
	dir := t.TempDir()
	names := make([]string, 2000)
	for i := range names {
		names[i] = fmt.Sprintf("%04d-%s", i, strings.Repeat("a", 128))
		// rm -f accepts paths that disappeared after listing. Put a real
		// file in every batch, including the final partial batch.
		if i%128 == 0 || i == len(names)-1 {
			if err := os.WriteFile(filepath.Join(dir, names[i]), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	input, err := removeInput(dir, names)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", removeCommand)
	cmd.Stdin = strings.NewReader(input)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("rm failed: %v\n%s", err, out)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("expected empty folder, got %d entries and error %v", len(entries), err)
	}
}

func TestRemoveCommandRejectsTruncatedOperand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires Unix xargs and rm")
	}
	dir := t.TempDir()
	keep := filepath.Join(dir, "keep")
	if err := os.Mkdir(keep, 0o755); err != nil {
		t.Fatal(err)
	}
	input, err := removeInput(dir, []string{"keep sibling"})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", removeCommand)
	cmd.Stdin = strings.NewReader(input[:len(keep)])
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("expected an error for an incomplete path, got %q", out)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("an incomplete path removed the unselected folder: %v", err)
	}
}
