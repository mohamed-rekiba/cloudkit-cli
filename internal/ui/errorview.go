package ui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// errorIndent is the width of the badge and its gap. The cause and the hint
// start in this column.
const errorIndent = 10

var (
	// errorBadge is red text on the color of the terminal, reversed. The badge
	// then is a red block, and the terminal theme picks the shade of the letters.
	errorBadge = lipgloss.NewStyle().Foreground(lipgloss.Red).Reverse(true).Bold(true)
	// hintCommand has the color of a command in the help, so a hint reads as
	// something to run.
	hintCommand = lipgloss.NewStyle().Foreground(lipgloss.Cyan)
)

// writeError writes the error to stderr. Plain output is "✗ <cause>", then
// "  try: <hint>" for the hint. With color, a red " ✗ ERROR " badge comes
// before the cause, and a dim "try" before the hint, with the command in the
// color of a command in the help. The color form is off with -o json.
//
// With a rail open, the error closes it with a bare "╰", then a blank line,
// then the block with a " ✘ ERROR " badge. The cause and the hint wrap to the
// width of the terminal, and the hint is cut so the command stays on one line.
// An error that the rail already shows (IsShown) writes nothing.
func (u *UI) writeError(err error) {
	if IsShown(err) {
		return
	}
	cause, hint := err.Error(), HintOf(err)
	colored := (u.Color || u.ErrColor || u.RailOpen()) && !u.JSON
	if !colored {
		_, _ = fmt.Fprintln(u.Err, "✗ "+cause)
		if hint != "" {
			_, _ = fmt.Fprintln(u.Err, "  try: "+hint)
		}
		return
	}
	mark, wrapWidth := "✗", 0
	if u.RailOpen() {
		mark = "✘"
		wrapWidth = max(u.Columns()-1-errorIndent, 10)
		_ = u.End(MarkNone, "", "")
		_, _ = fmt.Fprintln(u.Err)
	}
	var causeLines []string
	if wrapWidth > 0 {
		for _, l := range strings.Split(cause, "\n") {
			causeLines = append(causeLines, u.wrap(l, wrapWidth)...)
		}
	} else {
		causeLines = strings.Split(cause, "\n")
	}
	// Lines after the first of a cause line up under the first.
	cause = strings.Join(causeLines, "\n"+strings.Repeat(" ", errorIndent))
	_, _ = fmt.Fprintln(u.Err, errorBadge.Render(" "+mark+" ERROR ")+" "+cause)
	if hint != "" {
		label := strings.Repeat(" ", errorIndent-5) + dimStyle.Render("try") + "  "
		if wrapWidth > 0 {
			hint = ansi.Truncate(hint, wrapWidth, "…")
		}
		_, _ = fmt.Fprintln(u.Err, label+hintCommand.Render(hint))
	}
}
