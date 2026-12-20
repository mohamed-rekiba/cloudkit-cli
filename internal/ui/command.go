package ui

import "strings"

// CommandText lays out the words of one tool call, already quoted for a shell.
// With multi, each flag starts a new line that ends in a backslash, so a
// person reads it and a POSIX shell still takes it as one command. A flag keeps
// the words that follow it up to the next flag, so a value never leaves its
// flag. After a bare --, the rest is one group: the words belong to the remote
// command. A long value stays on its line, because a break would change it.
func CommandText(words []string, multi bool) string {
	if !multi {
		return strings.Join(words, " ")
	}
	var groups [][]string
	rest := false
	for i, w := range words {
		starts := !rest && i > 0 && strings.HasPrefix(w, "-")
		if starts || len(groups) == 0 {
			groups = append(groups, nil)
		}
		rest = rest || (starts && w == "--")
		groups[len(groups)-1] = append(groups[len(groups)-1], w)
	}
	lines := make([]string, len(groups))
	for i, g := range groups {
		lines[i] = strings.Join(g, " ")
		if i > 0 {
			lines[i] = "  " + lines[i]
		}
	}
	return strings.Join(lines, " \\\n")
}
