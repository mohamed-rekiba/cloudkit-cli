package shellinit

// This file handles the lines of earlier builds of `ck`. A machine that ran
// such a build has a line with `ck shell-init` in its startup file, and that
// command does not exist now. Install finds the line and removes it after a
// yes, so a new shell does not print an error. The `# >>> ck >>>` markers of
// the same builds are in loader.go.

import (
	"regexp"
	"strings"
)

// Legacy is a line that loads `ck` with `ck shell-init`, a command that does
// not exist. Install can remove it.
type Legacy struct {
	Path string
	// Line is the number of the line in the file. The first line is 1.
	Line int
	Text string
	// Symlink is true when the file is a link, so `ck` does not edit it.
	Symlink bool // the file is a symlink, so ck does not edit it
}

// legacyLine matches the old command. The word edge keeps a name such as
// `ck shell-init-x` out.
var legacyLine = regexp.MustCompile(`\bck shell-init\b`)

// legacy finds the old lines in the target and in the startup files. A line
// in a comment does not run, so it does not count.
func (f finder) legacy(target string) ([]Legacy, error) {
	var out []Legacy
	for _, path := range unique(append([]string{target}, f.rcFiles()...)) {
		text, err := readOrEmpty(path)
		if err != nil {
			return nil, err
		}
		link, _ := linkOf(path, f.shell, f.env.nixStore())
		for i, line := range strings.Split(text, "\n") {
			if !isComment(line) && legacyLine.MatchString(line) {
				out = append(out, Legacy{Path: path, Line: i + 1, Text: strings.TrimSpace(line), Symlink: link != ""})
			}
		}
	}
	return out, nil
}

// dropLegacy removes the old lines from text and leaves the rest as it is.
func dropLegacy(text string) string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if !isComment(line) && legacyLine.MatchString(line) {
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}
