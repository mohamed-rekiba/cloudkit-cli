//go:build windows

package selfupdate

import "os"

// swap moves the running ck.exe aside and puts the new binary in its place.
// Windows refuses to overwrite a running executable. See swapAside.
func swap(newPath, exePath string) error { return swapAside(newPath, exePath) }

// RemoveOld removes the ck.exe.old files that updates left. An update could
// not remove one while that binary ran. A later run of `ck` removes the ones
// that no longer run.
func RemoveOld(exePath string) { removeEarlier(os.Remove, exePath) }
