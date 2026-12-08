package remotefs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestStageClipboardNames(t *testing.T) {
	dst := t.TempDir()
	var unsafeName *UnsafeClipboardNameError
	if _, err := stageClipboardPath(dst, "../outside"); !errors.As(err, &unsafeName) {
		t.Fatalf("unsafe name returned %v", err)
	}

	c := newTestClient(t)
	first := filepath.Join(t.TempDir(), "Readme.txt")
	second := filepath.Join(t.TempDir(), "readme.txt")
	writeFile(t, first, []byte("first"))
	writeFile(t, second, []byte("second"))
	paths, err := StageClipboardFiles(context.Background(), c, []string{filepath.ToSlash(first)}, dst, func(int64) {}, nil)
	if err != nil {
		t.Fatal(err)
	}

	var conflict *ClipboardNameConflictError
	if _, err := StageClipboardFiles(context.Background(), c, []string{filepath.ToSlash(first)}, dst, func(int64) {}, nil); !errors.As(err, &conflict) {
		t.Fatalf("duplicate name returned %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst, "readme.txt")); err == nil {
		if _, err := StageClipboardFiles(context.Background(), c, []string{filepath.ToSlash(second)}, dst, func(int64) {}, nil); !errors.As(err, &conflict) {
			t.Fatalf("case collision returned %v", err)
		}
	}
	if data, err := os.ReadFile(paths[0]); err != nil || string(data) != "first" {
		t.Fatalf("the existing staged file contains %q: %v", data, err)
	}
}
