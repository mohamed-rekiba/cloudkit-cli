package ui

import (
	"io"
	"strings"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
)

// The styles use the 16 ANSI colors, so each terminal theme picks the
// shades. lipgloss v2 always writes the codes, so this file calls Render
// only when Color is true.
var (
	// The styles use the 16 ANSI colors, so each terminal theme picks the
	// shades. lipgloss v2 always writes the codes, so this file calls Render only
	// when Color is true.
	boldStyle   = lipgloss.NewStyle().Bold(true)
	greenStyle  = lipgloss.NewStyle().Foreground(lipgloss.Green)
	yellowStyle = lipgloss.NewStyle().Foreground(lipgloss.Yellow)
	redStyle    = lipgloss.NewStyle().Foreground(lipgloss.Red)
	dimStyle    = lipgloss.NewStyle().Foreground(lipgloss.BrightBlack)
	cyanStyle   = lipgloss.NewStyle().Foreground(lipgloss.Cyan)
)

// stateStyles maps the lower case state words to a style: green for a good
// state, yellow for a state that is changing, and red for a bad one.
var stateStyles = func() map[string]lipgloss.Style {
	m := map[string]lipgloss.Style{}
	for _, w := range []string{"running", "ok", "available", "active", "healthy", "stable"} {
		m[w] = greenStyle
	}
	for _, w := range []string{"pending", "starting", "stopping", "provisioning", "warn"} {
		m[w] = yellowStyle
	}
	for _, w := range []string{"stopped", "terminated", "fail", "unhealthy", "error"} {
		m[w] = redStyle
	}
	return m
}()

// cell returns the text of one table cell, with the color of a state word.
// It matches the word after trim and lower case, so "Running" is green too.
func (u *UI) cell(s string) string {
	if !u.Color {
		return s
	}
	if st, ok := stateStyles[strings.ToLower(strings.TrimSpace(s))]; ok {
		return st.Render(s)
	}
	return s
}

// header returns the text of one header cell.
func (u *UI) header(s string) string {
	if !u.Color {
		return s
	}
	return boldStyle.Render(s)
}

// writeTable writes the rows in columns that are two spaces apart, with no
// border. The cells carry their own style, so the padding of lipgloss stays
// plain. lipgloss pads the last column too, so each line loses the spaces at
// its end.
func (u *UI) writeTable(w io.Writer, t Table) error {
	var header []string
	for _, h := range t.Header {
		header = append(header, u.header(h))
	}
	rows := make([][]string, len(t.Rows))
	for i, r := range t.Rows {
		rows[i] = make([]string, len(r))
		for j, c := range r {
			rows[i][j] = u.cell(c)
		}
	}
	return writeCells(w, header, rows)
}

// writeCells draws cells that already carry their style.
func writeCells(w io.Writer, header []string, rows [][]string) error {
	if len(header) == 0 && len(rows) == 0 {
		return nil
	}
	last := len(header) - 1
	if len(header) == 0 {
		last = len(rows[0]) - 1
	}
	tbl := table.New().
		Border(lipgloss.HiddenBorder()).
		BorderTop(false).BorderBottom(false).BorderLeft(false).BorderRight(false).
		BorderHeader(false).BorderColumn(false).BorderRow(false).
		Wrap(true).
		StyleFunc(func(_, col int) lipgloss.Style {
			if col == last {
				return lipgloss.NewStyle()
			}
			return lipgloss.NewStyle().PaddingRight(2)
		})
	if len(header) > 0 {
		tbl.Headers(header...)
	}
	for _, r := range rows {
		tbl.Row(r...)
	}
	lines := strings.Split(tbl.String(), "\n")
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(strings.TrimRight(l, " "))
		b.WriteByte('\n')
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// Error writes the error to stderr, with its hint. errorview.go has the
// look.
func (u *UI) Error(err error) {
	u.writeError(err)
}
