package app

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/cmdtag"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/session"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/shellinit"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// NoSessionText is the message for a command that needs a session and the
// terminal has none for that cloud.
const NoSessionText = "No session in this terminal."

// PassThrough is the part of the pass-through that depends on the cloud: the
// tool, the session variables, and the completer. The code for all clouds is
// shared, so a cloud only fills in this struct.
type PassThrough struct {
	// Cloud is the key for the session file: session.AWS or session.GCP.
	Cloud string
	// Tool runs the commands that `ck` does not have itself.
	Tool run.Tool
	// SessionHint is the command that the error names when there is no
	// session, such as "ck aws session".
	SessionHint string
	// Vars maps a session to the variables that the tool reads. The tool does
	// not get a variable with an empty value.
	Vars func(session.Session) []shellinit.Var
	// Complete builds the call that asks the tool to complete the words that
	// follow "ck <cloud>". When nil, completion is off.
	Complete func(words []string) run.Cmd
}

// MarkCallsCloud tags a command that calls the cloud and has no other tag that
// shows it, such as whoami. The check for a session needs the tag.
func MarkCallsCloud(cmd *cobra.Command) { cmdtag.Set(cmd, callsCloudTag, cmdtag.On) }

// CallsCloud reads the tag of MarkCallsCloud.
func CallsCloud(cmd *cobra.Command) bool { return cmdtag.IsOn(cmd, callsCloudTag) }

const callsCloudTag = "ck/calls-cloud"

// PassThroughs is the shared code of the pass-through commands: the session
// check, and the run of a tool with the session variables.
type PassThroughs struct{ f *Factory }

// HasSession says whether the terminal has a session of this cloud. Without
// CK_SHELL_PID there is no hook, so the cloud tool reads its own variables and
// the answer is yes. With CK_SHELL_PID the session file must hold an entry
// with a name. A variable that the terminal merely inherited does not count.
func (t *PassThroughs) HasSession(ctx context.Context, p PassThrough) (bool, error) {
	if t.f.Getenv("CK_SHELL_PID") == "" {
		return true, nil
	}
	sess, err := t.f.Sessions.Store().Load(ctx, p.Cloud)
	if err != nil {
		return false, err
	}
	return sess.Name != "", nil
}

// RequireSession returns an error with a hint when HasSession is false. A
// command calls it first, before any call to the cloud.
func (t *PassThroughs) RequireSession(ctx context.Context, p PassThrough) error {
	ok, err := t.HasSession(ctx, p)
	if err != nil {
		return err
	}
	if !ok {
		return ui.Hint(errors.New(NoSessionText), p.SessionHint) //nolint:staticcheck // ST1005: the text is a full sentence, and it ends with a period
	}
	return nil
}

// sessionEnv returns the session variables as KEY=value lines for a child
// process. It leaves out empty values, because an empty variable can change
// how a tool behaves.
func (t *PassThroughs) sessionEnv(ctx context.Context, p PassThrough) ([]string, error) {
	sess, err := t.f.Sessions.Store().Load(ctx, p.Cloud)
	if err != nil || sess.Name == "" {
		return nil, err
	}
	var env []string
	for _, v := range p.Vars(sess) {
		if v.Value != "" {
			env = append(env, v.Name+"="+v.Value)
		}
	}
	return env, nil
}

// Add turns cmd, the group of a cloud, into a pass-through. A word that is not
// a child command goes to the cloud tool. A child command of `ck` wins on a
// name, because cobra looks for a child before it runs cmd. The tool gets
// each word as typed, so cmd parses no flag. Add also adds "exec".
func (t *PassThroughs) Add(cmd *cobra.Command, p PassThrough) {
	f := t.f
	cmd.Args = cobra.ArbitraryArgs
	cmd.DisableFlagParsing = true
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		args = t.takeExplain(args)
		if len(args) == 0 || isHelp(args[0]) {
			return cmd.Help()
		}
		// The session check only says yes or no, so --explain skips it.
		if !f.G.Explain {
			if err := t.RequireSession(cmd.Context(), p); err != nil {
				return err
			}
		}
		if err := run.Need(f.Runner(), p.Tool); err != nil {
			return err
		}
		return t.runWithSession(cmd.Context(), p, p.Tool.Name, args)
	}
	cmd.ValidArgsFunction = func(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
		return t.complete(cmd.Context(), p, append(append([]string{}, args...), toComplete))
	}
	MarkExplain(cmd, ExplainShows)
	AddGroup(cmd, "Programs", MarkExplainAll(ExplainShows, t.newExecCmd(cmd, p))...)
}

// takeExplain reads --explain at the start of args. cmd parses no flag, so
// cobra leaves "ck --explain aws s3 ls" as the words "--explain s3 ls". The
// cloud tools have no --explain, so a leading one is for ck. A later one goes
// to the tool as typed.
func (t *PassThroughs) takeExplain(args []string) []string {
	for len(args) > 0 && args[0] == "--explain" {
		t.f.G.Explain = true
		args = args[1:]
	}
	return args
}

func isHelp(s string) bool { return s == "-h" || s == "--help" }

// newExecCmd builds "exec", which runs any program with the session variables.
// The program comes after --, as in aws-vault, so its flags cannot clash with
// the flags of `ck`.
func (t *PassThroughs) newExecCmd(parent *cobra.Command, p PassThrough) *cobra.Command {
	f := t.f
	use := "ck " + parent.Name() + " exec -- <program> [args]"
	cmd := &cobra.Command{
		Use:     "exec <program>",
		Short:   "Run a program with the session variables",
		Long:    "Run any program with the variables of the session of this terminal, such as\nTerraform or a script. The exit code is the one of the program.",
		Example: "  " + strings.Replace(use, "<program> [args]", "terraform plan", 1),
		// The program brings its own flags, so cobra must not read any.
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			args = t.takeExplain(args)
			if len(args) == 1 && isHelp(args[0]) {
				return cmd.Help()
			}
			if len(args) < 2 || args[0] != "--" {
				return ui.Hint(errors.New("put the program after --"), use)
			}
			if !f.G.Explain {
				if err := t.RequireSession(cmd.Context(), p); err != nil {
					return err
				}
			}
			prog := args[1]
			if err := run.Need(f.Runner(), run.Tool{Name: prog, Hint: "Check the name, and that the folder of the program is on PATH"}); err != nil {
				return err
			}
			return t.runWithSession(cmd.Context(), p, prog, args[2:])
		},
	}
	return cmd
}

// runWithSession runs the program in the foreground with the session
// variables. A non-zero exit passes its code on. `ck` adds no message for it,
// because the program has printed its own.
func (t *PassThroughs) runWithSession(ctx context.Context, p PassThrough, name string, args []string) error {
	f := t.f
	if f.G.Explain {
		// The command never carries the session variables, so none can leak.
		return Explain(f.UI(), Step{Tool: name, Args: args})
	}
	env, err := t.sessionEnv(ctx, p)
	if err != nil {
		return err
	}
	err = f.Runner().Run(ctx, run.Cmd{
		Name: name, Args: args, Env: env,
		Stdin: f.Deps.Stdin, Stdout: f.Deps.Stdout, Stderr: f.Deps.Stderr,
		Foreground: true,
	})
	// The message "<tool> exited with code N" would repeat what the tool
	// printed. Other errors, such as a tool that did not start, still show.
	if _, ok := errors.AsType[*run.ExitError](err); ok {
		return ui.Shown(err)
	}
	return err
}

// complete asks the tool for completions. An error must not reach the shell,
// so every failure gives no values.
func (t *PassThroughs) complete(ctx context.Context, p PassThrough, words []string) ([]cobra.Completion, cobra.ShellCompDirective) {
	f := t.f
	if p.Complete == nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, f.completionTimeout())
	defer cancel()
	env, _ := t.sessionEnv(ctx, p)
	c := p.Complete(words)
	c.Env = append(c.Env, env...)
	out, err := f.Deps.Runner.Output(ctx, c)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var items []cobra.Completion
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			items = append(items, l)
		}
	}
	return items, cobra.ShellCompDirectiveNoFileComp
}

// CompleteLine returns the COMP_LINE and COMP_POINT pair that the completers
// of the cloud tools read. The line is the tool name and the words. The point
// is the end of the line.
func CompleteLine(tool string, words []string) (line string, point string) {
	line = tool + " " + strings.Join(words, " ")
	return line, strconv.Itoa(len(line))
}
