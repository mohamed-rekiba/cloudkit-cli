package app

import "github.com/mohamed-rekiba/cloudkit-cli/internal/ui"

// These helpers keep the end of a screen in one place. A command draws a rail
// on stderr only when stderr has color. Without a rail it writes the same
// facts as plain lines. Each helper skips the rail part when no rail is
// open, so the plain form does not change.
//
// Data goes to stdout and the rail goes to stderr. A user in a terminal reads
// the result on the rail, so the data goes to stdout only for a reader that
// is not a terminal. EndResult and EndList do this.

// OpenRail starts the rail with the badge and the title. It adds the blank
// line under the title, so each screen looks the same.
func OpenRail(u *ui.UI, badge, title, right string) {
	if u.Begin(badge, title, right) == nil && u.RailOpen() {
		_ = u.Gap()
	}
}

// EndRail closes the rail with a closing line that has no text. It does
// nothing when no rail is open.
func EndRail(u *ui.UI) error {
	if !u.RailOpen() {
		return nil
	}
	return u.End(ui.MarkNone, "", "")
}

// WithRail wraps fn in a rail. After an error the rail stays open, because the
// root command closes it with the error line.
func WithRail(u *ui.UI, badge, title, right string, fn func() error) error {
	OpenRail(u, badge, title, right)
	err := fn()
	if err == nil {
		_ = EndRail(u)
	}
	return err
}

// Note writes one fact. On a rail it is a done line with the rail text.
// Without a rail it is the plain text.
func Note(u *ui.UI, rail, plain string) {
	if u.RailOpen() {
		_ = u.Line(ui.MarkDone, rail)
		return
	}
	u.Info("%s", plain)
}

// PlainOnly writes a line when there is no rail. Use it for a fact that the
// done line of the rail already shows.
func PlainOnly(u *ui.UI, format string, args ...any) {
	if !u.RailOpen() {
		u.Info(format, args...)
	}
}

// RailOnly writes a line when a rail is open. Use it for a detail that the
// plain form does not need.
func RailOnly(u *ui.UI, format string, args ...any) {
	if u.RailOpen() {
		u.Info(format, args...)
	}
}

// EndResult closes the rail of a command that did a job, then writes the data
// to stdout. When a rail shows and stdout has color, the user already read the
// done line, so the data stays out. A pipe still gets it.
func EndResult(u *ui.UI, t ui.Table, data any) error {
	seen := u.RailOpen() && u.Color
	_ = EndRail(u)
	if seen {
		return nil
	}
	return u.Print(t, data)
}

// EndList closes the rail of a list command, then writes the table or the JSON
// to stdout. n is the row count. With no rows, the rail shows empty and one
// line for each note, and a terminal gets no empty table. A pipe still gets
// the table, so a script can read the header.
func EndList(u *ui.UI, n int, empty string, t ui.Table, data any, notes ...string) error {
	none := n == 0 && u.RailOpen()
	if none {
		_ = u.Line(ui.MarkWarn, empty)
		for _, note := range notes {
			_ = u.Line(ui.MarkNote, note)
		}
	}
	_ = EndRail(u)
	if none && u.Color {
		return nil
	}
	return u.Print(t, data)
}
