package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/cmdtag"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/shellinit"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// Step is one thing that a command would do under --explain: a tool call, or
// a note for a job that starts no tool, such as a call of the AWS SDK. It holds
// plain data, so a cloud part can return it.
type Step struct {
	// Tool and Args are the native command. They are empty for a note.
	Tool string   `json:"tool,omitempty"`
	Args []string `json:"args,omitempty"`
	// Note says what would happen in words, such as "would stop web-1".
	Note string `json:"note,omitempty"`
}

// CmdStep is the step of a tool call. It drops the environment of c on
// purpose: session variables can hold credentials.
func CmdStep(c run.Cmd) Step { return Step{Tool: c.Name, Args: c.Args} }

// NoteStep is the step of a job that has no native command.
func NoteStep(format string, args ...any) Step { return Step{Note: fmt.Sprintf(format, args...)} }

// explained is the JSON of --explain with -o json.
type explainJSON struct {
	Steps []Step `json:"steps"`
}

// Explain shows steps instead of doing them, and closes the rail. The notes go
// to stderr. The commands go to stdout, so `$(ck ... --explain)` gets only
// the commands. A terminal gets each flag on its own line, and a pipe gets one
// line for each command. With -o json, stdout gets every step as JSON.
func Explain(u *ui.UI, steps ...Step) error {
	if u.JSON {
		_ = u.End(ui.MarkNone, "", "")
		return u.Print(ui.Table{}, explainJSON{Steps: steps})
	}
	var cmds []Step
	for _, s := range steps {
		if s.Tool == "" {
			u.Info("%s", s.Note)
			continue
		}
		cmds = append(cmds, s)
	}
	EndExplained(u)
	for _, s := range cmds {
		if _, err := fmt.Fprintln(u.Out, ui.CommandText(shellWords(s), u.Color)); err != nil {
			return err
		}
	}
	return nil
}

// shellWords returns the words of a command step, each quoted for a POSIX shell.
func shellWords(s Step) []string {
	words := []string{run.Quote(s.Tool)}
	for _, a := range s.Args {
		words = append(words, run.Quote(a))
	}
	return words
}

// Act runs c, or with --explain shows it and starts nothing. A command that
// hands the terminal or the job to a tool calls it at the point where it would
// start the tool, so the line it shows is the line it would run.
func Act(ctx context.Context, f *Factory, u *ui.UI, c run.Cmd) error {
	if f.G.Explain {
		return Explain(u, CmdStep(c))
	}
	return f.Runner().Run(ctx, c)
}

// VarsStep is the note of what a session command would change in the
// terminal. A variable with a value is set, and an empty one is cleared.
func VarsStep(vars []shellinit.Var) Step {
	var set, unset []string
	for _, v := range vars {
		if v.Value == "" {
			unset = append(unset, v.Name)
		} else {
			set = append(set, v.Name+"="+v.Value)
		}
	}
	var parts []string
	if len(set) > 0 {
		parts = append(parts, "would set "+strings.Join(set, ", "))
	}
	if len(unset) > 0 {
		parts = append(parts, "would clear "+strings.Join(unset, ", "))
	}
	return NoteStep("%s in this terminal", strings.Join(parts, " and "))
}

// ExplainMode says what a command does under --explain.
type ExplainMode string

const (
	// ExplainShows marks a command that stops where it would act, and shows
	// the native command or a note.
	ExplainShows ExplainMode = "shows"
	// ExplainRuns marks a command that changes nothing and calls no cloud,
	// such as version or host ls. It runs as usual under --explain.
	ExplainRuns ExplainMode = "runs"
)

const explainTag = "ck/explain"

// MarkExplain tags cmd with what it does under --explain. A tree rule needs
// the tag on each command, so a new command cannot forget --explain.
func MarkExplain(cmd *cobra.Command, m ExplainMode) { cmdtag.Set(cmd, explainTag, string(m)) }

// MarkExplainAll tags each of cmds with m, and returns cmds, so a group can tag
// its commands where it adds them.
func MarkExplainAll(m ExplainMode, cmds ...*cobra.Command) []*cobra.Command {
	for _, c := range cmds {
		MarkExplain(c, m)
	}
	return cmds
}

// ExplainOf reads the tag of MarkExplain. ok is false when cmd has none.
func ExplainOf(cmd *cobra.Command) (m ExplainMode, ok bool) {
	v, ok := cmdtag.Get(cmd, explainTag)
	return ExplainMode(v), ok
}

// EndExplained closes an open rail with the line of --explain: nothing ran.
func EndExplained(u *ui.UI) {
	if u.RailOpen() {
		_ = u.End(ui.MarkStop, "explained · nothing ran", "")
	}
}
