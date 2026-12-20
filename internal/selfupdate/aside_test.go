package selfupdate

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// lockedRemove acts as Windows with a running binary: it refuses to delete
// the files in locked and deletes any other path.
func lockedRemove(locked ...string) func(string) error {
	return func(p string) error {
		for _, l := range locked {
			if p == l {
				return &os.PathError{Op: "remove", Path: p, Err: errors.New("the file is in use")}
			}
		}
		return os.Remove(p)
	}
}

func write(t *testing.T, p, body string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// uniqueOld lists the files that swapAside renamed to exe.old.<number>.
func uniqueOld(t *testing.T, exe string) []string {
	t.Helper()
	files, err := filepath.Glob(exe + ".old.*")
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestSwapAsideMovesALockedOldFileToAUniqueName(t *testing.T) {
	t.Parallel()
	exe := installed(t, "old binary")
	next := filepath.Join(filepath.Dir(exe), "next")
	write(t, next, "new binary")
	// An older `ck`, such as a tunnel, still runs from the .old file, so it
	// cannot be deleted.
	write(t, exe+".old", "running")

	if err := swapAsideWith(lockedRemove(exe+".old"), next, exe); err != nil {
		t.Fatalf("swapAside = %v, want the swap to go on", err)
	}

	if got := readFile(t, exe); got != "new binary" {
		t.Errorf("binary = %q, want the new one", got)
	}
	if got := readFile(t, exe+".old"); got != "old binary" {
		t.Errorf(".old = %q, want the replaced binary", got)
	}
	moved := uniqueOld(t, exe)
	if len(moved) != 1 || readFile(t, moved[0]) != "running" {
		t.Errorf("files named .old.* = %v, want one that holds the locked file", moved)
	}
}

func TestSwapAsideRemovesTheEarlierFilesAndIgnoresTheOnesItCannotRemove(t *testing.T) {
	t.Parallel()
	exe := installed(t, "old binary")
	next := filepath.Join(filepath.Dir(exe), "next")
	write(t, next, "new binary")
	write(t, exe+".old.100", "free")
	write(t, exe+".old.200", "running")
	write(t, exe+".older", "not ours")

	if err := swapAsideWith(lockedRemove(exe+".old.200"), next, exe); err != nil {
		t.Fatal(err)
	}

	files := uniqueOld(t, exe)
	if len(files) != 1 || files[0] != exe+".old.200" {
		t.Errorf("files named .old.* = %v, want only the one that is locked", files)
	}
	if got := readFile(t, exe+".older"); got != "not ours" {
		t.Errorf("a file with another name was changed: %q", got)
	}
}

func TestSwapAsidePutsTheOldBinaryBackWhenTheLastRenameFailsAfterALockedOldFile(t *testing.T) {
	t.Parallel()
	exe := installed(t, "old binary")
	write(t, exe+".old", "running")

	err := swapAsideWith(lockedRemove(exe+".old"), filepath.Join(filepath.Dir(exe), "missing"), exe)

	if err == nil {
		t.Fatal("swapAside = nil, want an error")
	}
	if got := readFile(t, exe); got != "old binary" {
		t.Errorf("binary = %q, want the old one back", got)
	}
}

func TestRemoveEarlierRemovesEveryOldFileThatItCan(t *testing.T) {
	t.Parallel()
	exe := installed(t, "binary")
	write(t, exe+".old", "a")
	write(t, exe+".old.1", "b")
	write(t, exe+".old.2", "running")
	write(t, exe+".keep", "c")

	removeEarlier(lockedRemove(exe+".old.2"), exe)

	for _, gone := range []string{exe + ".old", exe + ".old.1"} {
		if _, err := os.Stat(gone); err == nil {
			t.Errorf("%s is still there", gone)
		}
	}
	for _, kept := range []string{exe, exe + ".old.2", exe + ".keep"} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("%s: %v, want it kept", filepath.Base(kept), err)
		}
	}
}
