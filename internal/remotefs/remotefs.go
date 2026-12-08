// Package remotefs lists, uploads, downloads, renames, creates and
// deletes files over SFTP.
package remotefs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// NewClient starts SFTP on an SSH connection, with transfers that send and
// fetch several chunks at once, which is what makes them fast on links
// with a long round trip.
func NewClient(client *ssh.Client) (*sftp.Client, error) {
	return sftp.NewClient(client, sftp.UseConcurrentWrites(true), sftp.UseConcurrentReads(true))
}

// Entry is a file or directory on the server.
type Entry struct {
	Name string
	// Size is the size of the file, or of the file a link points to.
	Size    int64
	Mode    fs.FileMode // of the target, for a link to a directory
	ModTime time.Time
	UID     uint32
	GID     uint32
	Link    bool
	// Target is where a link points, as readlink gives it: relative or
	// absolute, not resolved. Empty when it can't be read.
	Target string
	// Broken is a link whose target is not there, or a loop of links. A
	// target the user may not look at is not broken.
	Broken bool
}

func (e Entry) IsDir() bool { return e.Mode.IsDir() }

// linkWorkers is how many links ReadDir resolves at once. Each takes two
// round trips, and SFTP answers requests in parallel, so a directory with
// hundreds of links doesn't wait for them one after another.
const linkWorkers = 16

// ReadDir lists dir, directories first, then by name.
func ReadDir(c *sftp.Client, dir string) ([]Entry, error) {
	infos, err := c.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	entries := make([]Entry, 0, len(infos))
	var links []int
	for _, fi := range infos {
		e := Entry{Name: fi.Name(), Size: fi.Size(), Mode: fi.Mode(), ModTime: fi.ModTime()}
		if st, ok := fi.Sys().(*sftp.FileStat); ok {
			e.UID, e.GID = st.UID, st.GID
		}
		if fi.Mode()&fs.ModeSymlink != 0 {
			e.Link = true
			links = append(links, len(entries))
		}
		entries = append(entries, e)
	}
	jobs := make(chan *Entry)
	var wg sync.WaitGroup
	for range min(linkWorkers, len(links)) {
		wg.Go(func() {
			for e := range jobs {
				resolveLink(c, path.Join(dir, e.Name), e)
			}
		})
	}
	for _, i := range links {
		jobs <- &entries[i]
	}
	close(jobs)
	wg.Wait()
	slices.SortFunc(entries, func(x, y Entry) int {
		if x.IsDir() != y.IsDir() {
			if x.IsDir() {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
	})
	return entries, nil
}

// resolveLink fills in where the link e at p points, and what is there.
func resolveLink(c *sftp.Client, p string, e *Entry) {
	if target, err := c.ReadLink(p); err == nil {
		e.Target = target
	}
	target, err := c.Stat(p)
	switch {
	case err != nil:
		e.Broken = !errors.Is(err, fs.ErrPermission)
	case target.IsDir():
		e.Mode = target.Mode()
	default:
		e.Size = target.Size()
	}
}

// RemoteExisting returns which of names are in the remote directory dir.
func RemoteExisting(c *sftp.Client, dir string, names []string) []string {
	var found []string
	for _, n := range names {
		if _, err := c.Lstat(path.Join(dir, n)); err == nil {
			found = append(found, n)
		}
	}
	return found
}

// LocalExisting returns which of names are in the local directory dir.
func LocalExisting(dir string, names []string) []string {
	var found []string
	for _, n := range names {
		if _, err := os.Lstat(filepath.Join(dir, n)); err == nil {
			found = append(found, n)
		}
	}
	return found
}

// RemoteSize is the number of bytes of the files in p, a file or a
// directory, as Download would fetch them.
func RemoteSize(c *sftp.Client, p string) (int64, error) {
	return remoteSize(context.Background(), c, p)
}

func remoteSize(ctx context.Context, c *sftp.Client, p string) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	fi, err := c.Stat(p)
	if err != nil {
		return 0, err
	}
	if !fi.IsDir() {
		return fi.Size(), nil
	}
	_, files, err := listRemote(ctx, c, p)
	return sizeOf(files), err
}

// remoteFile is a regular file of a remote tree, or one a link points to.
type remoteFile struct {
	path string
	info fs.FileInfo
}

func sizeOf(files []remoteFile) int64 {
	var total int64
	for _, f := range files {
		total += f.info.Size()
	}
	return total
}

// The files of a folder go several at once: a small file is a few round
// trips and hardly any bytes, so on a link with a long round trip a folder
// of thousands takes as long as the waiting, not the bytes. SFTP answers
// requests in parallel, which fileWorkers files at a time make use of. A
// file of largeFile bytes or more sends or fetches many chunks at once
// already, each in a buffer of its own, so only largeWorkers of them run
// at a time, beside the small ones (eachFile).
const (
	fileWorkers  = 64
	largeFile    = 1 << 20
	largeWorkers = 4
)

// each calls do for every item, up to workers at once, in order as far as
// they start. The first error stops the others through stop, which cancels
// ctx, and is the one returned: what the others then fail with is only
// that they were stopped.
func each[T any](ctx context.Context, stop context.CancelFunc, workers int, items []T, do func(T) error) error {
	var (
		mu    sync.Mutex
		first error
		wg    sync.WaitGroup
	)
	jobs := make(chan T)
	for range min(workers, len(items)) {
		wg.Go(func() {
			for item := range jobs {
				if ctx.Err() != nil {
					continue
				}
				if err := do(item); err != nil {
					mu.Lock()
					if first == nil {
						first = err
					}
					mu.Unlock()
					stop()
				}
			}
		})
	}
send:
	for _, item := range items {
		select {
		case jobs <- item:
		case <-ctx.Done():
			break send
		}
	}
	close(jobs)
	wg.Wait()
	if first != nil {
		return first
	}
	return ctx.Err()
}

// alike groups the items whose names, as name gives them, may be one file
// where they go: on a file system that ignores case, as those of macOS and
// Windows mostly do, or keeps accents in one form. The items of a group go
// one after another, in order, so that the last replaces the others whole,
// as when every file went one after another; at once, they would write
// into the same file. Nearly every group is of one.
func alike[T any](items []T, name func(T) string) [][]T {
	fold := cases.Fold()
	groups := make([][]T, 0, len(items))
	at := make(map[string]int, len(items))
	for _, item := range items {
		key := fold.String(norm.NFC.String(name(item)))
		i, ok := at[key]
		if !ok {
			i = len(groups)
			at[key] = i
			groups = append(groups, nil)
		}
		groups[i] = append(groups[i], item)
	}
	return groups
}

// eachFile is each for the files of a transfer: fileWorkers at once, and
// of those of largeFile bytes or more, which size tells, largeWorkers,
// with workers of their own, so that many large files don't keep the
// small ones waiting. Those alike, which name tells, go in turn.
func eachFile[T any](ctx context.Context, stop context.CancelFunc, files []T, name func(T) string, size func(T) int64, do func(T) error) error {
	var small, large [][]T
	for _, group := range alike(files, name) {
		if slices.ContainsFunc(group, func(f T) bool { return size(f) >= largeFile }) {
			large = append(large, group)
		} else {
			small = append(small, group)
		}
	}
	inTurn := func(group []T) error {
		for _, f := range group {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := do(f); err != nil {
				return err
			}
		}
		return nil
	}
	var largeErr error
	done := make(chan struct{})
	go func() {
		largeErr = each(ctx, stop, largeWorkers, large, inTurn)
		close(done)
	}()
	err := each(ctx, stop, fileWorkers, small, inTurn)
	<-done
	// The one that failed, not the one it stopped.
	if err == nil || (IsCanceled(err) && largeErr != nil && !IsCanceled(largeErr)) {
		err = largeErr
	}
	return err
}

// listRemote lists the tree under dir: its folders, each after the one it
// is in, and its regular files, those links point to included. Links to
// directories are skipped to avoid recursion cycles. It reads a level of
// the tree at a time, up to fileWorkers folders at once, so many folders
// don't wait for each other's round trips.
func listRemote(ctx context.Context, c *sftp.Client, dir string) (dirs []string, files []remoteFile, err error) {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	type listing struct {
		dirs  []string
		files []remoteFile
	}
	level := []string{dir}
	for len(level) > 0 {
		found := make([]listing, len(level))
		indexes := make([]int, len(level))
		for i := range indexes {
			indexes[i] = i
		}
		err := each(ctx, stop, fileWorkers, indexes, func(i int) error {
			infos, err := c.ReadDirContext(ctx, level[i])
			if err != nil {
				return err
			}
			l := &found[i]
			for _, fi := range infos {
				p := path.Join(level[i], fi.Name())
				if fi.Mode()&fs.ModeSymlink != 0 {
					target, err := c.Stat(p)
					if err != nil || target.IsDir() {
						continue
					}
					fi = target
				}
				switch {
				case fi.IsDir():
					l.dirs = append(l.dirs, p)
				case fi.Mode().IsRegular():
					l.files = append(l.files, remoteFile{p, fi})
				}
			}
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
		level = nil
		for _, l := range found {
			level = append(level, l.dirs...)
			files = append(files, l.files...)
		}
		dirs = append(dirs, level...)
	}
	return dirs, files, nil
}

// Progress is told the bytes copied so far, by one goroutine at a time.
type Progress func(done int64)

// counter counts the bytes of a transfer, whose files may go several at
// once.
type counter struct {
	ctx      context.Context
	progress Progress

	mu   sync.Mutex
	done int64
}

func (c *counter) add(n int) error {
	c.mu.Lock()
	c.done += int64(n)
	if c.progress != nil {
		c.progress(c.done)
	}
	c.mu.Unlock()
	return c.ctx.Err()
}

// countingReader counts what is read, and stops when the context ends.
// Its Size lets sftp write several chunks at once.
type countingReader struct {
	r    io.Reader
	size int64
	*counter
}

func (r *countingReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.r.Read(p)
	if cerr := r.add(n); cerr != nil && err == nil {
		err = cerr
	}
	return n, err
}

func (r *countingReader) Size() int64 { return r.size }

type countingWriter struct {
	w io.Writer
	*counter
}

func (w *countingWriter) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := w.w.Write(p)
	if cerr := w.add(n); cerr != nil && err == nil {
		err = cerr
	}
	return n, err
}

// Upload copies the local file or directory src into the remote directory
// dstDir, as dstDir/<name of src>, replacing files that are there. The
// files of a directory go several at once (fileWorkers).
func Upload(ctx context.Context, c *sftp.Client, src, dstDir string, measured func(int64), progress Progress) error {
	entries, total, err := planUpload(ctx, src, path.Join(dstDir, filepath.Base(src)))
	if err != nil {
		return err
	}
	if measured != nil {
		measured(total)
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	cnt := &counter{ctx: ctx, progress: progress}
	// The folders first, a level of the tree at a time, as each needs the
	// one it is in.
	var levels [][]uploadEntry
	var files []uploadEntry
	base := strings.Count(path.Join(dstDir, filepath.Base(src)), "/")
	for _, entry := range entries {
		if !entry.info.IsDir() {
			files = append(files, entry)
			continue
		}
		depth := strings.Count(entry.dst, "/") - base
		for len(levels) <= depth {
			levels = append(levels, nil)
		}
		levels[depth] = append(levels[depth], entry)
	}
	for _, level := range levels {
		err := each(ctx, stop, fileWorkers, level, func(entry uploadEntry) error {
			if _, err := os.Stat(entry.src); err != nil {
				return err
			}
			return mkdir(c, entry.dst)
		})
		if err != nil {
			return err
		}
	}
	return eachFile(ctx, stop, files,
		func(entry uploadEntry) string { return entry.dst },
		func(entry uploadEntry) int64 { return entry.info.Size() },
		func(entry uploadEntry) error { return uploadFile(c, entry.src, entry.dst, entry.info, cnt) })
}

// mkdir makes the remote folder p, which may be there already. It asks
// for it in one round trip where the folder it is in exists, as those of
// an upload do, and makes the ones above it otherwise.
func mkdir(c *sftp.Client, p string) error {
	if c.Mkdir(p) == nil {
		return nil
	}
	return c.MkdirAll(p)
}

type uploadEntry struct {
	src, dst string
	info     fs.FileInfo
}

// planUpload measures the same entries Upload will send. The upload can
// then report a missing source even in a directory it has yet to reach.
func planUpload(ctx context.Context, src, dst string) ([]uploadEntry, int64, error) {
	fi, err := os.Stat(src)
	if err != nil {
		return nil, 0, err
	}
	if !fi.IsDir() {
		return []uploadEntry{{src, dst, fi}}, fi.Size(), nil
	}
	var entries []uploadEntry
	var total int64
	err = filepath.WalkDir(src, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(src, name)
		if err != nil {
			return err
		}
		fi, err := os.Stat(name)
		if err != nil {
			if d.Type()&fs.ModeSymlink != 0 {
				if _, linkErr := os.Lstat(name); linkErr == nil {
					return nil // a link whose target cannot be opened
				}
			}
			return err
		}
		if fi.Mode().IsRegular() {
			total += fi.Size()
		} else if !d.IsDir() {
			return nil // a device or a link to a directory
		}
		entries = append(entries, uploadEntry{name, path.Join(dst, filepath.ToSlash(rel)), fi})
		return nil
	})
	return entries, total, err
}

func uploadFile(c *sftp.Client, src, dst string, fi fs.FileInfo, cnt *counter) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := c.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return fmt.Errorf("%s: %w", dst, err)
	}
	defer func() {
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			c.Remove(dst) // what was written is a part of the file
		}
	}()
	if whole, moded, err := writeSmall(in, out, fi, cnt); whole || err != nil {
		if err == nil && !moded {
			defer c.Chmod(dst, fi.Mode().Perm()) // once closed, by its name
		}
		return err
	}
	if _, err = out.ReadFrom(&countingReader{r: in, size: fi.Size(), counter: cnt}); err != nil {
		return err
	}
	c.Chmod(dst, fi.Mode().Perm()) // best effort: some servers refuse it
	return nil
}

// writeSmall sends a local file that fits one request, as fi says, in one
// round trip: its bytes and its mode at once, the mode on the open file,
// in place of a round trip for each. whole is false, with in back at its
// start for the caller to send the file the long way, when it is not such
// a file, or is no longer as long as fi says. moded is false when the
// server refused the mode on the open file, as some do that take it by
// name.
func writeSmall(in *os.File, out *sftp.File, fi fs.FileInfo, cnt *counter) (whole, moded bool, err error) {
	size := fi.Size()
	if !fi.Mode().IsRegular() || size > smallFile {
		return false, false, nil
	}
	data := make([]byte, size+1)
	n, err := io.ReadFull(in, data)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return false, false, err
	}
	if int64(n) != size { // longer or shorter than it was
		_, err := in.Seek(0, io.SeekStart)
		return false, false, err
	}
	if err = cnt.ctx.Err(); err != nil {
		return false, false, err
	}
	mode := make(chan error, 1)
	go func() { mode <- out.Chmod(fi.Mode().Perm()) }()
	if size > 0 {
		_, err = out.WriteAt(data[:size], 0)
	}
	moded = <-mode == nil
	if err != nil {
		return false, false, err
	}
	return true, moded, cnt.add(n)
}

// Download copies the remote file or directory src into the local
// directory dstDir, as dstDir/<name of src>, replacing files that are
// there, and returns the local path. It tells measured, when not nil, how
// many bytes it will fetch, once it has listed a directory's tree, whose
// files then come several at once (fileWorkers).
func Download(ctx context.Context, c *sftp.Client, src, dstDir string, measured func(int64), progress Progress) (string, error) {
	src = path.Clean(src) // as the listing's paths are, which start with it
	fi, err := c.Stat(src)
	if err != nil {
		return "", err
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	cnt := &counter{ctx: ctx, progress: progress}
	dst := filepath.Join(dstDir, path.Base(src))
	if !fi.IsDir() {
		if measured != nil {
			measured(fi.Size())
		}
		return dst, downloadFile(c, src, dst, fi, cnt, os.O_TRUNC)
	}
	dirs, files, err := listRemote(ctx, c, src)
	if err != nil {
		return "", err
	}
	if measured != nil {
		measured(sizeOf(files))
	}
	// Where the entry at p goes: inside dst, whatever name the server
	// sent.
	local := func(p string) (string, error) {
		rel := strings.TrimPrefix(p, strings.TrimSuffix(src, "/")+"/")
		target := filepath.Join(dst, filepath.FromSlash(rel))
		if !isInside(dst, target) {
			return "", fmt.Errorf("unsafe name %q", rel)
		}
		return target, nil
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return dst, err
	}
	for _, d := range dirs {
		target, err := local(d)
		if err == nil {
			err = os.MkdirAll(target, 0o755)
		}
		if err != nil {
			return dst, err
		}
	}
	return dst, eachFile(ctx, stop, files,
		func(f remoteFile) string { return f.path },
		func(f remoteFile) int64 { return f.info.Size() },
		func(f remoteFile) error {
			target, err := local(f.path)
			if err != nil {
				return err
			}
			return downloadFile(c, f.path, target, f.info, cnt, os.O_TRUNC)
		})
}

// isInside reports whether p is in dir, as a name the server sends must
// be, so that it cannot write elsewhere.
func isInside(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func downloadFile(c *sftp.Client, src, dst string, fi fs.FileInfo, cnt *counter, flags int) (err error) {
	in, err := c.Open(src)
	if err != nil {
		return fmt.Errorf("%s: %w", src, err)
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|flags, 0o644)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(dst)
		}
	}()
	w := &countingWriter{w: out, counter: cnt}
	data, whole, err := readSmall(in, fi)
	switch {
	case err != nil:
		return err
	case whole:
		_, err = w.Write(data)
	default:
		_, err = in.WriteTo(w)
	}
	if err != nil {
		return err
	}
	if perm := fi.Mode().Perm(); perm&0o111 != 0 {
		os.Chmod(dst, 0o755) // keep scripts and programs runnable
	}
	return nil
}

// smallFile is the most a server sends in answer to one read.
const smallFile = 32 << 10

// readSmall reads a regular file that fits one answer, as fi says, in one
// round trip: it asks for the bytes and for what follows them at once, in
// place of the stat, the read and the read that finds the end that
// File.WriteTo takes. whole is false, for the caller to read the file the
// long way, when it is not such a file, or is no longer as long as fi
// says.
func readSmall(f *sftp.File, fi fs.FileInfo) (data []byte, whole bool, err error) {
	size := fi.Size()
	if !fi.Mode().IsRegular() || size > smallFile {
		return nil, false, nil
	}
	ended := make(chan bool, 1)
	go func() {
		n, err := f.ReadAt(make([]byte, 1), size)
		ended <- n == 0 && err == io.EOF
	}()
	data = make([]byte, size)
	var n int
	if size > 0 {
		n, err = f.ReadAt(data, 0)
	}
	if !<-ended || n != len(data) {
		if err == io.EOF {
			err = nil // shorter than it was
		}
		return nil, false, err
	}
	if err == io.EOF {
		err = nil
	}
	return data, err == nil, err
}

// IsCanceled reports whether err is a transfer stopped by its context.
func IsCanceled(err error) bool { return errors.Is(err, context.Canceled) }
