package app

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"finallyshell/internal/remotefs"
	"finallyshell/locales"

	"github.com/egoist/mygo/transfer"
)

const gnomeCopiedFiles transfer.Format = "x-special/gnome-copied-files"
const clipboardTempPrefix = "finallyshell-clipboard-"

// clipboardLockName is the file inside a staging root that its instance
// holds locked for as long as it runs (filecopy_lock_*.go).
const clipboardLockName = ".lock"

// clipboardRootGrace keeps cleanup away from a root another instance has
// just created and has yet to lock.
const clipboardRootGrace = time.Minute

// CleanClipboardCopies removes staging roots left by instances that have
// exited. Other instances can be running (a development build and the
// installed app hold different single-instance locks), so roots whose lock
// is held, or that were changed in the last minute, are kept.
func CleanClipboardCopies() {
	cleanClipboardCopies(os.TempDir(), time.Now())
}

func cleanClipboardCopies(tmp string, now time.Time) {
	entries, _ := os.ReadDir(tmp)
	for _, entry := range entries {
		// ReadDir does not follow symbolic links: only real directories.
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), clipboardTempPrefix) {
			continue
		}
		root := filepath.Join(tmp, entry.Name())
		info, err := os.Lstat(root)
		if err != nil || !info.IsDir() || now.Sub(info.ModTime()) < clipboardRootGrace {
			continue
		}
		if clipboardRootInUse(filepath.Join(root, clipboardLockName)) {
			continue
		}
		_ = os.RemoveAll(root)
	}
}

func (a *App) copyRemoteFiles(s *Session, names []string) {
	if s.sftp == nil || s.files.cwd == "" || len(names) == 0 {
		return
	}
	srcs := make([]string, len(names))
	for i, name := range names {
		if path.Base(name) != name || filepath.Base(name) != name || !filepath.IsLocal(name) || name == "." {
			a.notify(locales.BadFileName())
			return
		}
		srcs[i] = path.Join(s.files.cwd, name)
	}
	a.enqueue(&transferJob{
		sess: s, sftp: s.sftp, dir: download, src: srcs[0], srcs: srcs,
		copyID: a.transfers.nextClipboardCopy(),
	})
}

func (q *transferQueue) nextClipboardCopy() uint64 {
	for _, t := range q.jobs {
		if t.copyID != 0 && !t.finished() {
			q.stop(t)
		}
	}
	q.clipboardID++
	return q.clipboardID
}

// newClipboardDir makes a directory for one copy attempt inside this run's
// staging root. It creates the root, and locks it, on first use and again
// whenever the root or its lock file has gone, e.g. to a temp cleaner.
func (q *transferQueue) newClipboardDir() (string, error) {
	if q.clipboardRoot != "" && !q.clipboardRootIntact() {
		q.dropClipboardRoot()
	}
	if q.clipboardRoot == "" {
		root, err := os.MkdirTemp("", clipboardTempPrefix)
		if err != nil {
			return "", err
		}
		lock, err := lockClipboardRoot(filepath.Join(root, clipboardLockName))
		if err != nil {
			_ = os.RemoveAll(root)
			return "", err
		}
		q.clipboardRoot, q.clipboardLock = root, lock
	}
	return os.MkdirTemp(q.clipboardRoot, "")
}

// clipboardRootIntact reports whether the lock file this run holds is
// still the one in its staging root.
func (q *transferQueue) clipboardRootIntact() bool {
	return heldLockIntact(q.clipboardLock, filepath.Join(q.clipboardRoot, clipboardLockName))
}

// dropClipboardRoot releases the lock and forgets the staging root,
// leaving its files in place.
func (q *transferQueue) dropClipboardRoot() {
	if q.clipboardLock != nil {
		_ = q.clipboardLock.Close()
	}
	q.clipboardRoot, q.clipboardLock = "", nil
}

func (a *App) stageClipboardCopy(ctx context.Context, t *transferJob, report remotefs.ArchiveProgress) ([]string, error) {
	return remotefs.StageClipboardFiles(ctx, t.sftp, t.srcs, t.copyDir, func(total int64) {
		a.post(func() {
			t.total = total
			a.showTransfers()
		})
	}, func(done int64) {
		report(done, "")
	})
}

type clipboardWriteError struct{ err error }

func (e clipboardWriteError) Error() string { return e.err.Error() }
func (e clipboardWriteError) Unwrap() error { return e.err }

// finishClipboardCopy runs on the UI thread, which also assigns copy IDs.
// Publishing and replacing the staged directory are one queue transition.
func (a *App) finishClipboardCopy(ctx context.Context, t *transferJob, paths []string, err error) error {
	q := &a.transfers
	dir := t.copyDir
	t.copyDir = ""
	if ctx.Err() != nil || t.copyID != q.clipboardID {
		err = context.Canceled
	}
	if err == nil {
		data, writeErr := fileClipboardData(paths, runtime.GOOS)
		if writeErr == nil {
			writeErr = a.plat.WriteClipboardData(data)
		}
		if writeErr != nil {
			err = clipboardWriteError{writeErr}
		}
	}
	if err != nil {
		q.removeClipboardDir(dir)
		return err
	}
	q.retainClipboardDir(dir)
	q.releaseClipboardDir(q.clipboardDir)
	q.clipboardDir = dir
	return nil
}

// clipboardSource finds staging directories that supply local uploads.
func (q *transferQueue) clipboardSource(src string) string {
	dir := filepath.Dir(src)
	if q.clipboardRefs[dir] > 0 {
		return dir
	}
	// A platform clipboard can return a different spelling of the same path.
	for staged := range q.clipboardRefs {
		if filepath.Base(staged) != filepath.Base(dir) {
			continue
		}
		current, err := os.Stat(staged)
		if err == nil {
			if offered, err := os.Stat(dir); err == nil && os.SameFile(current, offered) {
				return staged
			}
		}
	}
	return ""
}

func (q *transferQueue) retainClipboardDir(dir string) {
	if dir != "" {
		q.clipboardRefs[dir]++
	}
}

func (q *transferQueue) releaseClipboardDir(dir string) {
	switch q.clipboardRefs[dir] {
	case 0:
	case 1:
		delete(q.clipboardRefs, dir)
		q.removeClipboardDir(dir)
	default:
		q.clipboardRefs[dir]--
	}
}

func (q *transferQueue) removeClipboardDir(dir string) {
	if dir == "" {
		return
	}
	q.clipboardIO.Go(func() { _ = os.RemoveAll(dir) })
}

// closeClipboardCopies runs after the sessions and their SFTP clients
// have been closed. It also covers jobs whose completion has yet to run.
func (a *App) closeClipboardCopies() {
	q := &a.transfers
	q.nextClipboardCopy()
	q.clipboardIO.Wait()
	root := q.clipboardRoot
	q.dropClipboardRoot() // Windows removes no file that is still open
	if root != "" {
		_ = os.RemoveAll(root)
	}
	q.clipboardDir = ""
	clear(q.clipboardRefs)
	for _, t := range q.jobs {
		t.copyDir = ""
	}
}

func fileClipboardData(paths []string, goos string) (transfer.Data, error) {
	data, err := transfer.FileData(paths...)
	if err != nil || goos != "linux" || len(paths) == 0 {
		return data, err
	}
	// GNOME Files expects a copy action followed by the file URIs.
	uris, err := data.URLs()
	if err != nil {
		return transfer.Data{}, err
	}
	items := data.Items()
	items[0] = transfer.NewItem(
		transfer.Bytes(transfer.FileList, []byte(uris[0])),
		transfer.Bytes(transfer.URIList, []byte(uris[0])),
		transfer.Bytes(gnomeCopiedFiles, []byte("copy\n"+strings.Join(uris, "\n"))),
	)
	return transfer.New(items...), nil
}
