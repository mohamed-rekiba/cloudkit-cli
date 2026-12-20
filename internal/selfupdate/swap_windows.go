//go:build windows

package selfupdate

// swap moves the running ck.exe aside and puts the new binary in its place.
// Windows refuses to overwrite a running executable. See swapAside.
func swap(newPath, exePath string) error { return swapAside(newPath, exePath) }
