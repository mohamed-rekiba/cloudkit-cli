//go:build windows

package session

import (
	"errors"
	"math"
	"syscall"
)

const (
	// processQueryLimitedInformation is the smallest access right that can
	// read the exit code of a process. It works for a process of another user
	// more often than a full query.
	processQueryLimitedInformation = 0x1000
	// stillActive (STILL_ACTIVE) is the exit code that Windows reports for a
	// process that has not ended.
	stillActive = 259
)

// processAlive reports whether a process with the PID runs. The PID check
// guards the cast to uint32.
func processAlive(pid int) bool {
	if pid <= 0 || pid > math.MaxUint32 {
		return false
	}
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		// Access denied means the process belongs to another user, so it exists.
		return errors.Is(err, syscall.ERROR_ACCESS_DENIED)
	}
	defer func() { _ = syscall.CloseHandle(h) }()
	var code uint32
	if err := syscall.GetExitCodeProcess(h, &code); err != nil {
		// The process exists but its code is unknown. Keep its files.
		return true
	}
	return code == stillActive
}
