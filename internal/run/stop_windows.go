//go:build windows

package run

import "os"

// stop ends the process. Windows has no SIGTERM, and os.Process.Signal
// accepts only Kill there, so the stop is a kill at once. The WaitDelay of
// the command still bounds the wait for the output pipes.
func stop(p *os.Process) error { return p.Kill() }
