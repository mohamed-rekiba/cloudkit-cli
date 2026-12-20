//go:build !windows

package selfupdate

import "os"

// swap renames the new binary over the old one. The rename is atomic, and a
// running process keeps the old file open until it exits.
func swap(newPath, exePath string) error { return os.Rename(newPath, exePath) }
