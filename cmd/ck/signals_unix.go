//go:build !windows

package main

import (
	"os"
	"syscall"
)

// stopSignals cancel the run. SIGTERM is what a service manager or `kill`
// sends.
var stopSignals = []os.Signal{os.Interrupt, syscall.SIGTERM}
