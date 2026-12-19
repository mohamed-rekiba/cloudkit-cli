package selfupdate

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// oldPath is where the swap keeps the binary that it replaces.
func oldPath(exePath string) string { return exePath + ".old" }

// swapAside renames exePath to exePath.old, then renames newPath to exePath.
// Windows will not overwrite a running binary, but it lets a program rename
// one. When the second rename fails, the old binary goes back, so a failed
// update leaves the old binary in place. The code has no build tag, so a test
// on any system covers it.
//
// An earlier update can leave a .old file that Windows will not delete,
// because an older `ck` still runs from it, for example a tunnel. The swap
// removes each earlier file that it can. A file that stays gets a new name,
// exePath.old.<unix nanoseconds>, which Windows allows for a running binary.
// That frees the name .old.
func swapAside(newPath, exePath string) error {
	return swapAsideWith(os.Remove, newPath, exePath)
}

// swapAsideWith is swapAside with the remove step as a parameter. A test
// passes a remove that fails, to act as Windows with a locked file on any
// system.
func swapAsideWith(remove func(string) error, newPath, exePath string) error {
	removeEarlier(remove, exePath)
	old := oldPath(exePath)
	if _, err := os.Lstat(old); err == nil {
		stale := old + "." + strconv.FormatInt(time.Now().UnixNano(), 10)
		if err := os.Rename(old, stale); err != nil {
			return fmt.Errorf("move the old binary %s aside: %w", old, err)
		}
	}
	if err := os.Rename(exePath, old); err != nil {
		return fmt.Errorf("move %s aside: %w", exePath, err)
	}
	if err := os.Rename(newPath, exePath); err != nil {
		if restoreErr := os.Rename(old, exePath); restoreErr != nil {
			return errors.Join(err, fmt.Errorf("restore %s: %w", exePath, restoreErr))
		}
		return err
	}
	return nil
}

// removeEarlier removes the files that earlier updates left: exePath.old and
// each exePath.old.<number>. It ignores every error. A file that cannot be
// removed is still in use, and a later run removes it.
func removeEarlier(remove func(string) error, exePath string) {
	old := oldPath(exePath)
	_ = remove(old)
	entries, err := os.ReadDir(filepath.Dir(exePath))
	if err != nil {
		return
	}
	prefix := filepath.Base(old) + "."
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), prefix) {
			_ = remove(filepath.Join(filepath.Dir(exePath), e.Name()))
		}
	}
}
