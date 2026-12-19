//go:build windows

package sshrun

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

// lockOffset is where the locked byte is. A lock on Windows blocks reads of
// the locked bytes through other handles. A process that is refused the lock
// must still read the pid in the first bytes. So the lock sits far past the
// end of the file, which Windows allows.
const lockOffset = 1 << 30

// lockExclusive takes a LockFileEx lock on one byte of f and does not wait.
// It returns errLocked when another process holds the lock.
func lockExclusive(f *os.File) error {
	ol := &windows.Overlapped{Offset: lockOffset}
	err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, ol)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return errLocked
	}
	return err
}

// Release drops the lock and removes the lock file. Windows cannot remove a
// file that a handle holds open, so the close goes first. Another process
// can open the file before the remove. Its handle then makes the remove
// fail, and the file stays for that process. That is the right result, so
// the sharing error is not an error.
func (l *Lock) Release() error {
	closeErr := l.f.Close()
	rmErr := os.Remove(l.f.Name())
	if errors.Is(rmErr, os.ErrNotExist) || errors.Is(rmErr, windows.ERROR_SHARING_VIOLATION) || errors.Is(rmErr, windows.ERROR_ACCESS_DENIED) {
		rmErr = nil
	}
	return errors.Join(closeErr, rmErr)
}
