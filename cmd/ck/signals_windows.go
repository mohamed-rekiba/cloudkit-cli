//go:build windows

package main

import "os"

// stopSignals cancel the run. Windows has no SIGTERM. Go maps Ctrl+C and
// Ctrl+Break to os.Interrupt.
var stopSignals = []os.Signal{os.Interrupt}
