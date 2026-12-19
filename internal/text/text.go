// Package text holds small helpers for words and paths. It imports only the
// standard library, so a package in any layer can use it.
package text

import (
	"errors"
	"path/filepath"
	"strings"
)

// Plural returns one when n is 1, and one with an s added otherwise. It
// fits regular nouns only. The caller prints the count. It takes an int64 as
// well, because a count that rsync prints can pass the range of an int on a
// 32-bit build, and a narrowing conversion could turn it into 1.
func Plural[N ~int | ~int64](n N, one string) string {
	if n == 1 {
		return one
	}
	return one + "s"
}

// Join joins the parts with sep and skips the empty ones, so a missing part
// leaves no stray separator.
func Join(sep string, parts ...string) string {
	var kept []string
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, sep)
}

// Indent puts two spaces before each line of s. It drops the trailing
// newlines, so the caller adds its own.
func Indent(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i := range lines {
		lines[i] = "  " + lines[i]
	}
	return strings.Join(lines, "\n")
}

// ExpandHome turns a leading ~/ or ~\ into home. OpenSSH for Windows runs a
// ProxyCommand with no shell, so no shell expands the tilde there. A path
// with no such start comes back as it is, and then home may be empty. The
// form ~user is not expanded.
func ExpandHome(home, path string) (string, error) {
	rest, ok := strings.CutPrefix(path, "~/")
	if !ok {
		rest, ok = strings.CutPrefix(path, `~\`)
	}
	if !ok {
		return path, nil
	}
	if home == "" {
		return "", errors.New("cannot find the home folder: set HOME (USERPROFILE on Windows)")
	}
	return filepath.Join(home, rest), nil
}
