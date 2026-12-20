//go:build !windows

package run

import (
	"os"
	"syscall"
)

// stop asks the process to end. SIGTERM lets ssh and rsync close the link
// and clean up. The WaitDelay of the command kills the process later when it
// ignores the signal.
func stop(p *os.Process) error { return p.Signal(syscall.SIGTERM) }
