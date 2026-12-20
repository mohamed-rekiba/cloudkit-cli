//go:build !windows

package sshrun

import (
	"errors"
	"os"
	"syscall"
)

// lockExclusive takes a flock on f and does not wait. It returns errLocked
// when another process holds the lock.
func lockExclusive(f *os.File) error {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return errLocked
	}
	return err
}

// Release removes the lock file and drops the lock. The file goes first,
// while the lock is still held, so no other process can lock a file that is
// about to go. A process that already opened it finds the mismatch in
// tryAcquire.
func (l *Lock) Release() error {
	rmErr := os.Remove(l.f.Name())
	if errors.Is(rmErr, os.ErrNotExist) {
		rmErr = nil
	}
	return errors.Join(rmErr, l.f.Close())
}
