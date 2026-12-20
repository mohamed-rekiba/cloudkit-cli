// Package ui draws everything that `ck` shows: the rail, tables, JSON, errors,
// spinners, and questions. It is the only package that reads answers from the
// terminal. Data goes to stdout and everything else goes to stderr, so a pipe
// such as `ck ... -o json | jq` gets clean data. Every drawing function checks
// the color and rail settings of the UI, so callers never test them.
package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"

	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/term"
)

// UI writes data to Out. Progress, warnings, and prompts go to Err. Each
// field is a setting, so a test builds a UI for any terminal.
type UI struct {
	Out io.Writer
	Err io.Writer
	In  io.Reader
	// Terminal is true when a person can answer a prompt: stdin and stderr are
	// a terminal.
	Terminal bool
	// Color is true when stdout can show color. See DetectStreams.
	Color bool
	// ErrColor is true when stderr can show color. The rail follows it: Begin
	// opens a rail only when it is true.
	ErrColor bool
	// Progress is true when stderr is a terminal, so a spinner can redraw.
	Progress bool
	// JSON is true for -o json. It turns off the color forms of errors and
	// warnings, because a script reads the output.
	JSON bool
	// Width returns the columns of the terminal. 0 or a nil Width means
	// unknown, and the UI uses 80.
	Width func() int
	// Clock is the time source of Wait and Spinner. The zero value is the real
	// clock. A test sets a fake one.
	Clock Clock
	// railS says whether a rail is open: from Begin to End. Calls that write
	// messages draw on the rail while it is open. A copy from Copy shares it.
	railS *railState
	// Select replaces the list on the terminal. A test sets it.
	Select func(ctx context.Context, title string, options []string) (int, error)
	// Answer replaces the yes or no question on the terminal. A test sets it.
	Answer func(ctx context.Context, question string) (bool, error)
}

// railState holds the open flag in a pointer, so the copies of a UI that Copy
// makes share it. A rail that one copy opens is open for the others.
type railState struct{ open bool }

// Copy returns a copy of u that shares its rail state. A caller changes the
// copy, for example the stream of its output, and the root UI still closes the
// rail that the copy opened.
func (u *UI) Copy() *UI {
	if u.railS == nil {
		u.railS = &railState{}
	}
	c := *u
	return &c
}

// setRail records that a rail is open or closed. It makes the state on first
// use, so a UI made as a plain struct works.
func (u *UI) setRail(open bool) {
	if u.railS == nil {
		u.railS = &railState{}
	}
	u.railS.open = open
}

// IsTerminal reports whether f is a terminal. It is false for the null
// device and for anything that is not an *os.File.
func IsTerminal(f any) bool {
	file, ok := f.(*os.File)
	if !ok {
		return false
	}
	return term.IsTerminal(file.Fd())
}

// Table is the text form of a result: a header and rows of cells.
type Table struct {
	Header []string
	Rows   [][]string
}

// Print writes data as JSON with -o json, and the table if not. JSON is the
// contract for scripts, so it holds data and never the table text.
func (u *UI) Print(t Table, data any) error {
	if u.JSON {
		// A nil slice becomes an empty list, because a script reads null as a
		// missing value.
		if v := reflect.ValueOf(data); v.Kind() == reflect.Slice && v.IsNil() {
			data = []any{}
		}
		enc := json.NewEncoder(u.Out)
		enc.SetIndent("", "  ")
		return enc.Encode(data)
	}
	return u.writeTable(u.Out, t)
}

// Info writes a progress line to stderr. On an open rail it is a note line.
func (u *UI) Info(format string, args ...any) {
	if u.RailOpen() {
		_ = u.Line(MarkNote, fmt.Sprintf(format, args...))
		return
	}
	_, _ = fmt.Fprintf(u.Err, format+"\n", args...)
}

// Warn writes a warning to stderr. On an open rail it is a warning line.
func (u *UI) Warn(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if u.RailOpen() {
		_ = u.Line(MarkWarn, msg)
		return
	}
	if u.Color && !u.JSON {
		msg = yellowStyle.Render("! " + msg)
	} else {
		msg = "Warning: " + msg
	}
	_, _ = fmt.Fprintln(u.Err, msg)
}

// errDeclinedText is the text of the error for an answer of no.
const errDeclinedText = "stopped: you answered no"

// Confirm asks before a destructive command. yes is the --yes flag. Without
// a terminal, it fails unless yes is set. The answer defaults to no, so an
// enter key by habit does not delete. An answer of no is an error, so the
// command stops. On an open rail, the rail ends with "╰ ▲ stopped: you answered
// no", and the error is marked as shown, so Error writes nothing more. The
// exit code does not change.
func (u *UI) Confirm(ctx context.Context, question string, yes bool) error {
	return u.ConfirmDefault(ctx, question, yes, false)
}

// ConfirmDefault is Confirm with a default answer, as AskDefault has. Use it
// for a question that the person asked for by running the command. An answer
// of no ends the rail the same way, and the error is not printed twice.
func (u *UI) ConfirmDefault(ctx context.Context, question string, yes, defaultYes bool) error {
	ok, err := u.AskDefault(ctx, question, yes, defaultYes)
	if err != nil {
		return err
	}
	if ok {
		return nil
	}
	err = errors.New(errDeclinedText)
	if u.RailOpen() && u.styled() {
		_ = u.End(MarkWarn, errDeclinedText, "")
		return &shown{err: err}
	}
	return err
}

// Ask puts a yes or no question and returns the answer. yes is the --yes
// flag, which answers yes. Without a terminal, it fails unless yes is set.
// The answer defaults to no. Use it when the command can live with a no. On
// an open rail, the question leaves an answer line: see AskDefault.
func (u *UI) Ask(ctx context.Context, question string, yes bool) (bool, error) {
	return u.AskDefault(ctx, question, yes, false)
}

// AskDefault is Ask with a default answer: the one that is lit when the
// question shows, and that enter picks. Use yes for a question that the person
// asked for by running the command. Use no for a destructive command and for
// an offer that nobody asked for.
//
// On an open rail, the question becomes a line after the answer:
// "│ ✔ Stop my-instance? Yes", and "│ ✔ Stop my-instance? Yes (--yes)" when
// the flag answered. An answer of no is a note line.
func (u *UI) AskDefault(ctx context.Context, question string, yes, defaultYes bool) (bool, error) {
	if yes {
		u.answerLine(question, true, " (--yes)")
		return true, nil
	}
	if !u.Terminal {
		return false, fmt.Errorf("%s There is no terminal to ask. Pass --yes to go on", question)
	}
	var ok bool
	if u.Answer != nil {
		var err error
		if ok, err = u.Answer(ctx, question); err != nil {
			return false, err
		}
	} else {
		c := askConfirm(question, defaultYes, &ok)
		if err := u.form(huh.NewGroup(c)).RunWithContext(ctx); err != nil {
			return false, aborted(err)
		}
	}
	u.answerLine(question, ok, "")
	return ok, nil
}

// askConfirm builds the yes or no field. The buttons stay at the left, under
// the question, with the default answer lit.
func askConfirm(question string, defaultYes bool, value *bool) *huh.Confirm {
	*value = defaultYes
	return huh.NewConfirm().Title(question).Affirmative("Yes").Negative("No").
		WithButtonAlignment(lipgloss.Left).Value(value)
}

// answerLine writes the answer to a question on an open rail. It writes
// nothing without a rail, because the prompt itself stays on the screen.
func (u *UI) answerLine(question string, yes bool, suffix string) {
	if !u.RailOpen() || !u.styled() {
		return
	}
	if yes {
		_ = u.Line(MarkDone, question+" Yes"+suffix)
		return
	}
	_ = u.Line(MarkNote, question+" No")
}

// form wraps a group in a form that reads from In and draws on Err, so stdout
// keeps only data.
func (u *UI) form(g *huh.Group) *huh.Form {
	// Prompts go to stderr, so stdout keeps only data.
	f := huh.NewForm(g).WithOutput(u.Err).WithInput(u.In).WithShowHelp(true)
	if u.styled() {
		// The rail look needs color. Without color, the prompt keeps the look of
		// huh.
		f = f.WithTheme(railTheme())
	}
	return f
}

// aborted maps a cancel key of huh to context.Canceled, so a cancelled prompt
// ends the command like Ctrl+C does.
func aborted(err error) error {
	if errors.Is(err, huh.ErrUserAborted) {
		return context.Canceled
	}
	return err
}
