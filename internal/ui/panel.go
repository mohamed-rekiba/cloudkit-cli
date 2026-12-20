package ui

import (
	"fmt"
	"io"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// This file holds the parts of the look of `ck`: tones, badges, rows, and
// lists. A command builds its screen from these calls and never writes escape
// codes itself.
//
// Every call has a plain form. Without color (a pipe or NO_COLOR) and with
// -o json, a call writes text with no escape codes and no frame. A script can
// read the plain form, and a test can match it.

// The width when the terminal width is unknown, the least width that the
// layout accepts, and the margin of the plain form.
const (
	defaultColumns = 80
	minColumns     = 30
	indent         = "  "
)

// Tone is a role for a piece of text. The tones map to ANSI colors, so the
// terminal theme picks the shades.
type Tone int

// The tones.
const (
	// The tones.
	ToneNone   Tone = iota // no style
	ToneOK                 // green
	ToneWarn               // yellow
	ToneFail               // red
	ToneDim                // gray, for labels, hints, and frames
	ToneAccent             // bold blue, for titles
	ToneBold               // bold
	ToneNote               // cyan, for notes, questions, and names
)

var (
	// accentStyle is the style of titles.
	accentStyle = lipgloss.NewStyle().Foreground(lipgloss.Blue).Bold(true)
	// A badge is a color block with the text of the terminal background, so it
	// reads on a light and on a dark theme. A cloud with no entry gets the gray
	// badge.
	badgeStyles = map[string]lipgloss.Style{
		"AWS": lipgloss.NewStyle().Foreground(lipgloss.Yellow).Bold(true).Reverse(true),
		"GCP": lipgloss.NewStyle().Foreground(lipgloss.Blue).Bold(true).Reverse(true),
	}
	otherBadgeStyle = lipgloss.NewStyle().Foreground(lipgloss.BrightBlack).Bold(true).Reverse(true)
)

// styled reports whether the output may carry escape codes.
func (u *UI) styled() bool { return (u.Color || u.RailOpen()) && !u.JSON }

// railStyled reports whether stderr may carry the rail: it has color, and the
// output is not -o json.
func (u *UI) railStyled() bool { return u.ErrColor && !u.JSON }

// Columns returns the width of the terminal in columns. It is 80 when the
// width is unknown, and never less than 30.
func (u *UI) Columns() int {
	n := 0
	if u.Width != nil {
		n = u.Width()
	}
	if n <= 0 {
		return defaultColumns
	}
	return max(n, minColumns)
}

// Paint returns s in the style of tone. Without color, it returns s.
func (u *UI) Paint(tone Tone, s string) string {
	if !u.styled() || s == "" {
		return s
	}
	return paintTone(tone, s)
}

// paintTone returns s in the style of tone, with no check of the color. Use it
// where the caller has checked already.
func paintTone(tone Tone, s string) string {
	switch tone {
	case ToneOK:
		return greenStyle.Render(s)
	case ToneWarn:
		return yellowStyle.Render(s)
	case ToneFail:
		return redStyle.Render(s)
	case ToneDim:
		return dimStyle.Render(s)
	case ToneAccent:
		return accentStyle.Render(s)
	case ToneBold:
		return boldStyle.Render(s)
	case ToneNote:
		return cyanStyle.Render(s)
	}
	return s
}

// Badge returns the name of a cloud as a small color block, such as " AWS ".
// Without color, it returns the upper case name with no padding.
func (u *UI) Badge(cloud string) string {
	name := strings.ToUpper(cloud)
	if !u.styled() {
		return name
	}
	st, ok := badgeStyles[name]
	if !ok {
		st = otherBadgeStyle
	}
	return st.Render(" " + name + " ")
}

// Section writes a blank line, then the title of a group of rows: bold, in the
// accent color, upper case. On an open rail it is a blank rail line and a bold
// title.
func (u *UI) Section(w io.Writer, title string) error {
	if u.RailOpen() && u.styled() {
		_, err := io.WriteString(w, u.rail("│")+"\n"+u.rail("│")+" "+u.Paint(ToneBold, title)+"\n")
		return err
	}
	_, err := fmt.Fprintf(w, "\n%s%s\n", indent, u.Paint(ToneAccent, strings.ToUpper(title)))
	return err
}

// Row is one line of a list: the result of one check or one step. On the
// rail the mark comes first and then the badge. Outside a rail, the result
// word comes first and then the badge.
type Row struct {
	// Badge is a cloud name such as "AWS", or empty.
	Badge  string // a cloud name such as "AWS", or empty
	Result Result
	Name   string
	// Detail is one line. Rows cuts it to the width of the terminal.
	Detail string // one line. Rows cuts it to the width of the terminal.
	// Hint is the next command or step. It goes on its own line.
	Hint string // the next command or step. It goes on its own line.
	// Block is a text of several lines, such as a host entry. It goes under the
	// row as a dim block, in full: Rows never cuts it.
	Block string
	// Plain, when set, is the whole detail in plain text: Detail, the fix, and
	// the Block. Without color, it takes the place of Detail, Hint, and Block.
	Plain string
}

// plainDetail is the detail of the row without color: Plain, or Detail with
// the Block under it.
func (r Row) plainDetail() string {
	if r.Plain != "" {
		return r.Plain
	}
	if r.Block != "" {
		return r.Detail + "\n" + r.Block
	}
	return r.Detail
}

// MarkOf returns the rail mark of a result. A value that is not one of the
// three results has no mark.
func MarkOf(result Result) Mark {
	switch result {
	case ResultOK:
		return MarkDone
	case ResultWarn:
		return MarkWarn
	case ResultFail:
		return MarkFail
	}
	return MarkNone
}

// Rows writes the rows with their marks, in aligned columns, to w.
//
// On an open rail, a row is "│ ✔  AWS  name  detail": the rail mark, the
// badge, the name, and the detail. A Detail is cut to one line that fits the
// terminal, with … at the cut. A Hint goes on its own line after a dim →, with
// the command in cyan. A Block goes under the row in dim text, in full.
//
// Without a rail, a row is "<result> <badge> <name> <detail>" in aligned
// columns, with the result as a word and no escape code. A Hint is a line that
// starts with "try:" under the detail, unless Plain is set. Nothing is cut, so
// a script gets the whole text.
func (u *UI) Rows(w io.Writer, rows []Row) error {
	if u.RailOpen() && u.styled() {
		return u.railRows(w, rows)
	}
	return u.plainRows(w, rows, true)
}

// plainRows writes the rows as columns with no color. withHint adds the
// "try:" line of a row that has a Hint and no Plain.
func (u *UI) plainRows(w io.Writer, rows []Row, withHint bool) error {
	badges := false
	for _, r := range rows {
		badges = badges || r.Badge != ""
	}
	cells := make([][]string, len(rows))
	for i, r := range rows {
		detail := r.plainDetail()
		if withHint && r.Hint != "" && r.Plain == "" {
			detail += "\ntry: " + r.Hint
			detail = strings.TrimPrefix(detail, "\n")
		}
		cells[i] = []string{string(r.Result)}
		if badges {
			cells[i] = append(cells[i], strings.ToUpper(r.Badge))
		}
		cells[i] = append(cells[i], r.Name, detail)
	}
	return writeCells(w, nil, cells)
}

// railRows writes the rows on the rail. The columns for the badge and the name
// fit the widest cell, so the details line up.
func (u *UI) railRows(w io.Writer, rows []Row) error {
	badgeW, nameW := 0, 0
	for _, r := range rows {
		if r.Badge != "" {
			badgeW = max(badgeW, ansi.StringWidth(u.Badge(r.Badge)))
		}
		nameW = max(nameW, ansi.StringWidth(r.Name))
	}
	limit := u.Columns() - 1
	var b strings.Builder
	for _, r := range rows {
		head := u.gutter(MarkOf(r.Result))
		if badgeW > 0 {
			badge := ""
			if r.Badge != "" {
				badge = u.Badge(r.Badge)
			}
			head += badge + strings.Repeat(" ", badgeW-ansi.StringWidth(badge)+1)
		}
		head += r.Name + strings.Repeat(" ", nameW-ansi.StringWidth(r.Name))
		detail := r.Detail
		if detail != "" {
			if nameW > 0 {
				head += "  "
			}
			detail = ansi.Truncate(detail, max(limit-ansi.StringWidth(head), 4), "…")
			if r.Result == ResultOK {
				detail = u.Paint(ToneDim, detail)
			}
		}
		b.WriteString(ansi.Truncate(strings.TrimRight(head+detail, " "), limit, "…") + "\n")
		if r.Block != "" {
			b.WriteString(u.blockText(r.Block, u.hangLead()+indent))
		}
		if r.Hint != "" {
			hint := u.hangLead() + u.Paint(ToneDim, "→") + " " + u.Paint(ToneNote, r.Hint)
			b.WriteString(ansi.Truncate(hint, limit, "…") + "\n")
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// blockText returns the lines of text, each after lead, in dim text. It cuts
// the indent that all the lines share, so a block from a file keeps its inner
// shape. Blank lines at both ends go.
func (u *UI) blockText(text, lead string) string {
	lines := strings.Split(strings.Trim(text, "\n"), "\n")
	cut := -1
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		n := len(l) - len(strings.TrimLeft(l, " \t"))
		if cut < 0 || n < cut {
			cut = n
		}
	}
	var b strings.Builder
	for _, l := range lines {
		l = strings.TrimRight(l, " \t")
		if len(l) >= max(cut, 0) {
			l = l[max(cut, 0):]
		}
		b.WriteString(strings.TrimRight(lead+u.Paint(ToneDim, l), " ") + "\n")
	}
	return b.String()
}

// Block writes text as an indented dim block. It never cuts or wraps a line,
// so a person can copy the text: the terminal wraps a long line.
func (u *UI) Block(w io.Writer, text string) error {
	_, err := io.WriteString(w, u.blockText(text, indent+indent))
	return err
}

// List writes one line of text for each item, after a dim mark. On an open
// rail the lines hang off it. A long item wraps at the width of the terminal,
// under its first word. Without color, the mark is "-" and nothing wraps.
func (u *UI) List(w io.Writer, items []string) error {
	if u.RailOpen() && u.styled() {
		var b strings.Builder
		for _, it := range items {
			for i, l := range u.wrap(it, max(u.bodyWidth()-2, 10)) {
				lead := u.hangLead() + "  "
				if i == 0 {
					lead = u.hangLead() + u.Paint(ToneDim, "·") + " "
				}
				b.WriteString(lead + l + "\n")
			}
		}
		_, err := io.WriteString(w, b.String())
		return err
	}
	mark := "-"
	if u.styled() {
		mark = u.Paint(ToneDim, "·")
	}
	var b strings.Builder
	for _, it := range items {
		if !u.styled() {
			b.WriteString(indent + mark + " " + it + "\n")
			continue
		}
		wrapped := ansi.Wrap(it, max(u.Columns()-len(indent)-2, 10), "")
		for i, l := range strings.Split(wrapped, "\n") {
			lead := indent + "  "
			if i == 0 {
				lead = indent + mark + " "
			}
			b.WriteString(lead + l + "\n")
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// Field is one label and value of a result box. The value may carry styles
// from Paint, and may be long: Result wraps it.
type Field struct{ Label, Value string }
