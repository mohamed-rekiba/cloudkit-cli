package job

import "slices"

// Match keeps the choices that ref names, by value or by alias. An empty ref
// keeps all choices. The match is exact, so a lookup never guesses.
func Match(list []Choice, ref string) []Choice {
	if ref == "" {
		return list
	}
	var out []Choice
	for _, c := range list {
		if c.Value == ref || slices.Contains(c.Aliases, ref) {
			out = append(out, c)
		}
	}
	return out
}
