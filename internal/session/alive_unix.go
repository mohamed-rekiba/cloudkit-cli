//go:build !windows

package session

import (
	"errors"
	"syscall"
)

// processAlive checks that the PID exists. Signal 0 does not reach the
// process: the kernel only checks the PID and the right to send. EPERM
// proves the PID exists, so it counts as alive.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
