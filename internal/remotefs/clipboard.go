package remotefs

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/pkg/sftp"
)

// StageClipboardFiles downloads a selection into a private, empty directory.
// It creates empty subdirectories and refuses to overwrite local names.
// The files come several at once, as Download's do.
func StageClipboardFiles(ctx context.Context, c *sftp.Client, srcs []string, dir string, measured func(int64), progress Progress) ([]string, error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	// What to make, in order: every name is checked, and the size known,
	// before the first byte comes.
	type staged struct {
		src, dst string
		info     fs.FileInfo
	}
	var dirs, files []staged
	paths := make([]string, 0, len(srcs))
	for _, src := range srcs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		dst, err := stageClipboardPath(dir, path.Base(src))
		if err != nil {
			return nil, err
		}
		fi, err := c.Stat(src)
		if err != nil {
			return nil, err
		}
		paths = append(paths, dst)
		switch {
		case fi.Mode().IsRegular():
			files = append(files, staged{src, dst, fi})
			continue
		case !fi.IsDir():
			return nil, &UnsupportedFileError{Path: src}
		}
		dirs = append(dirs, staged{src: src, dst: dst})
		subdirs, subfiles, err := listRemote(ctx, c, src)
		if err != nil {
			return nil, err
		}
		under := func(p string) (string, error) {
			rel, ok := strings.CutPrefix(p, src+"/")
			if !ok {
				return "", &UnsafeClipboardNameError{Name: p}
			}
			return stageClipboardPath(dst, rel)
		}
		for _, d := range subdirs {
			target, err := under(d)
			if err != nil {
				return nil, err
			}
			dirs = append(dirs, staged{src: d, dst: target})
		}
		for _, f := range subfiles {
			target, err := under(f.path)
			if err != nil {
				return nil, err
			}
			files = append(files, staged{f.path, target, f.info})
		}
	}
	var total int64
	for _, f := range files {
		total += f.info.Size()
	}
	measured(total)
	for _, d := range dirs {
		if err := stageClipboardConflict(os.Mkdir(d.dst, 0o755), d.src, d.dst); err != nil {
			return nil, err
		}
	}
	cnt := &counter{ctx: ctx, progress: progress}
	err := eachFile(ctx, stop, files,
		func(f staged) string { return f.dst },
		func(f staged) int64 { return f.info.Size() },
		func(f staged) error {
			return stageClipboardConflict(downloadFile(c, f.src, f.dst, f.info, cnt, os.O_EXCL), f.src, f.dst)
		})
	if err != nil {
		return nil, err
	}
	return paths, nil
}

// stageClipboardConflict turns the error of making dst, the local copy of
// src, into a ClipboardNameConflictError when dst was there already.
func stageClipboardConflict(err error, src, dst string) error {
	var localErr *os.PathError
	if errors.Is(err, fs.ErrExist) && errors.As(err, &localErr) && localErr.Path == dst {
		return &ClipboardNameConflictError{Path: src}
	}
	return err
}

func stageClipboardPath(dir, rel string) (string, error) {
	local := filepath.FromSlash(rel)
	if !filepath.IsLocal(local) || rel == "." {
		return "", &UnsafeClipboardNameError{Name: rel}
	}
	if windowsNames {
		for _, part := range strings.Split(rel, "/") {
			if !WindowsNameOK(part) {
				return "", &WindowsNameError{rel}
			}
		}
	}
	return filepath.Join(dir, local), nil
}

// UnsafeClipboardNameError describes a remote name that cannot be staged safely.
type UnsafeClipboardNameError struct{ Name string }

func (e *UnsafeClipboardNameError) Error() string { return "unsafe remote file name: " + e.Name }

// ClipboardNameConflictError describes an entry whose local name is already in use.
type ClipboardNameConflictError struct{ Path string }

func (e *ClipboardNameConflictError) Error() string {
	return "conflicting clipboard file name: " + e.Path
}

// UnsupportedFileError describes a selection that is neither a file nor a folder.
type UnsupportedFileError struct{ Path string }

func (e *UnsupportedFileError) Error() string { return "unsupported remote file: " + e.Path }
