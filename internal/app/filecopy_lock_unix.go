//go:build unix

package app

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

// lockClipboardRoot creates the lock file and holds an exclusive flock on
// it. The kernel drops the lock when the process exits, even on a crash.
func lockClipboardRoot(name string) (*os.File, error) {
	f, err := os.OpenFile(name, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// clipboardRootInUse reports whether a running process holds the lock file.
// A missing lock file means no one does; any other doubt counts as in use.
func clipboardRootInUse(name string) bool {
	f, err := os.Open(name)
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	defer f.Close()
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil
}

// heldLockIntact reports whether name is still the file held as lock, not
// deleted or replaced.
func heldLockIntact(lock *os.File, name string) bool {
	held, err := lock.Stat()
	if err != nil {
		return false
	}
	current, err := os.Lstat(name)
	return err == nil && os.SameFile(held, current)
}
