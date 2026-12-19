package sshsetup

import "strings"

// Option is one line of a host entry: a key and its value.
type Option struct {
	Key   string
	Value string
}

// Entry is a Host block of the cloudkit SSH file. The caller fills Options in
// the order that ssh needs, because ssh takes the first value of an option.
type Entry struct {
	Host    string
	Options []Option
}

// String is the text of the block. It ends with a newline and indents each
// option with four spaces.
func (e Entry) String() string {
	var b strings.Builder
	b.WriteString("Host " + e.Host + "\n")
	for _, o := range e.Options {
		b.WriteString("    " + o.Key + " " + o.Value + "\n")
	}
	return b.String()
}

// block is a Host block as it stands in a file, with the text that the file
// holds. Setup keeps the lines as they are, so a block that a user edited by
// hand survives.
type block struct {
	host  string // the one name of the Host line. It is empty for a list or a pattern, which `ck` did not write.
	lines []string
}

// parse splits the text of a config file into the lines before the first
// Host line and the Host blocks. It turns CRLF into LF and drops blank lines
// at the end of each part, because render puts back one blank line between
// parts.
func parse(text string) (preamble []string, blocks []block) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return nil, nil
	}
	for _, line := range strings.Split(text, "\n") {
		if fields := strings.Fields(line); len(fields) > 0 && strings.EqualFold(fields[0], "host") {
			b := block{}
			if len(fields) == 2 {
				b.host = fields[1]
			}
			blocks = append(blocks, b)
		}
		if len(blocks) == 0 {
			preamble = append(preamble, line)
			continue
		}
		last := &blocks[len(blocks)-1]
		last.lines = append(last.lines, line)
	}
	for i := range blocks {
		for n := len(blocks[i].lines); n > 0 && strings.TrimSpace(blocks[i].lines[n-1]) == ""; n-- {
			blocks[i].lines = blocks[i].lines[:n-1]
		}
	}
	for n := len(preamble); n > 0 && strings.TrimSpace(preamble[n-1]) == ""; n-- {
		preamble = preamble[:n-1]
	}
	return preamble, blocks
}

// render is the inverse of parse. It puts one blank line between parts and a
// newline at the end.
func render(preamble []string, blocks []block) string {
	var parts []string
	if len(preamble) > 0 {
		parts = append(parts, strings.Join(preamble, "\n"))
	}
	for _, b := range blocks {
		parts = append(parts, strings.Join(b.lines, "\n"))
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "\n\n") + "\n"
}
