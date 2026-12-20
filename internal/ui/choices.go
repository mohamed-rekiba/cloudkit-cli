package ui

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"charm.land/huh/v2"
)

// Choices is a pick list with columns: a title, an optional header over the
// columns, and one row for each choice. The first cell of a row names the
// choice. Every pick list of `ck` goes through ChooseRow, so each one has the
// same look. A list with more than one column needs a header.
type Choices struct {
	Title  string
	Header []string
	Rows   [][]string
	// Current is the row of the value in use, such as the profile of the
	// session, or -1. The cursor starts on it, and it has a dim mark.
	Current int
}

// pickKeys is the help of a pick list. It sits on the line of the title, so
// the list has no help bar under it.
const pickKeys = "↑↓ move · / filter · enter pick"

// currentMark is the mark at the end of the current row.
const currentMark = "current"

// AlignRows joins the cells of each row. Each column is as wide as its widest
// cell, with two spaces between columns. The last column has no pad, so a line
// has no spaces at its end. Width counts runes, so a name with accents lines up.
func AlignRows(rows [][]string) []string {
	var widths []int
	for _, r := range rows {
		for c, cell := range r {
			if c >= len(widths) {
				widths = append(widths, 0)
			}
			widths[c] = max(widths[c], utf8.RuneCountInString(cell))
		}
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		var b strings.Builder
		for c, cell := range r {
			b.WriteString(cell)
			if c < len(r)-1 {
				b.WriteString(strings.Repeat(" ", widths[c]-utf8.RuneCountInString(cell)+2))
			}
		}
		out[i] = b.String()
	}
	return out
}

// columns returns the most cells in one row.
func (c Choices) columns() int {
	n := 0
	for _, r := range c.Rows {
		n = max(n, len(r))
	}
	return n
}

// lines returns the header and the rows of the list as aligned text. The
// current row gets its mark as one more column, so the other rows align with
// it.
func (c Choices) lines() (header string, rows []string) {
	all := make([][]string, 0, len(c.Rows)+1)
	if len(c.Header) > 0 {
		all = append(all, c.Header)
	}
	for i, r := range c.Rows {
		if i == c.Current {
			r = append(append([]string{}, r...), currentMark)
		}
		all = append(all, r)
	}
	aligned := AlignRows(all)
	if len(c.Header) > 0 {
		return aligned[0], aligned[1:]
	}
	return "", aligned
}

// pickSelect builds the huh field of the list. With color, the keys sit on the
// line of the title and the header sits over the columns, in dim.
func (u *UI) pickSelect(c Choices, choice *int) *huh.Select[int] {
	header, rows := c.lines()
	opts := make([]huh.Option[int], len(rows))
	for i, r := range rows {
		label := r
		if i == c.Current {
			label = strings.TrimSuffix(r, currentMark) + u.Paint(ToneDim, currentMark)
		}
		opts[i] = huh.NewOption(label, i)
	}
	if c.Current >= 0 {
		*choice = c.Current
	}
	title := c.Title
	sel := huh.NewSelect[int]().Options(opts...).Value(choice)
	if u.styled() {
		title += "  " + u.Paint(ToneDim, pickKeys)
		if header != "" {
			// The rows start after the selector and the mark: "> ● ".
			sel = sel.Description("    " + header)
		}
	}
	return sel.Title(title)
}

// ChooseRow shows the pick list and returns the row that a person picks.
// Without a terminal, it fails and names the rows, so a script learns the
// valid names. With color, it writes the answer on the rail after the pick.
func (u *UI) ChooseRow(ctx context.Context, c Choices) (int, error) {
	if len(c.Rows) == 0 {
		return 0, fmt.Errorf("%s: there is nothing to choose from", c.Title)
	}
	if len(c.Header) == 0 && c.columns() > 1 {
		// This is a bug in the caller: a list with columns reads as a table, so it
		// must name its columns. Every test that shows the list finds it.
		return 0, fmt.Errorf("the pick list %q has %d columns and has no header", c.Title, c.columns())
	}
	_, rows := Choices{Rows: c.Rows, Current: -1}.lines()
	if !u.Terminal {
		return 0, fmt.Errorf("%s: no terminal to choose from. Name one of these:\n  %s", c.Title, strings.Join(rows, "\n  "))
	}
	var choice int
	if u.Select != nil {
		// A test hook gets the rows as the list shows them, with the mark on the
		// current row.
		_, marked := Choices{Rows: c.Rows, Current: c.Current}.lines()
		i, err := u.Select(ctx, c.Title, marked)
		if err != nil {
			return 0, err
		}
		choice = i
	} else {
		f := u.form(huh.NewGroup(u.pickSelect(c, &choice)))
		if u.styled() {
			f = f.WithShowHelp(false)
		}
		if err := f.RunWithContext(ctx); err != nil {
			return 0, aborted(err)
		}
	}
	if u.styled() && choice >= 0 && choice < len(c.Rows) && len(c.Rows[choice]) > 0 {
		_ = u.Line(MarkDone, c.Title+" "+u.Paint(ToneAccent, c.Rows[choice][0]))
	}
	return choice, nil
}
