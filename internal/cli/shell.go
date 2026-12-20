package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/shellinit"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

func newShellCmd(a *env) *cobra.Command {
	cmd := app.Group(&cobra.Command{
		Use:   "shell",
		Short: "Load ck in your shell, or remove it",
		Long: `Load ck in your shell. A prompt hook sets the variables and the prompt of
the current shell after a session command, and the shell file adds the
completion. The shell has no function named ck, so "which ck" shows the
binary.`,
	})
	cmd.AddCommand(app.MarkExplainAll(app.ExplainShows, newShellInstallCmd(a), newShellUninstallCmd(a))...)
	return cmd
}

var shellNames = []string{shellinit.Zsh, shellinit.Bash, shellinit.PowerShell}

func newShellInstallCmd(a *env) *cobra.Command {
	var printOnly, aliases, refresh bool
	var rc string
	cmd := &cobra.Command{
		Use:   "install [shell]",
		Short: "Load ck and its completion in your shell",
		Long: `Write the shell file that ck owns, then add one marked line that loads it.
The command names the target file and asks before it writes. --yes skips
the question. Without a terminal and without --yes, it prints what it
would do, and fails. The one exception is a startup file that is a link:
ck then writes the shell file, leaves the link alone, prints the block to
add by hand, and exits 0.

The shell file holds the prompt hook and the completion. The shell is
the argument (zsh, bash, or powershell), else PowerShell on Windows, else the one in SHELL.

The target is, in this order: the file of --rc; a startup file that
loads the shell file already; for PowerShell, the profile of PowerShell;
for zsh, the custom folder of Oh My Zsh; else the startup file of the
shell: $ZDOTDIR/.zshrc or ~/.zshrc for zsh, ~/.bash_profile or ~/.bashrc
for bash on macOS, ~/.bashrc for bash elsewhere. When that file loads a
folder with a glob, such as ~/.zshrc.d, the target is a file in that
folder.

The line sits between the markers "# >>> Cloud Kit >>>" and "# <<< Cloud
Kit <<<". It is added once: when a line in a startup file of your shell
loads the shell file already, with or without the markers, ck adds
nothing and says where the line is. An old "# >>> ck >>>" block becomes
the new block. When the target is a link, ck follows it to the real file
and asks to add the line there, with no as the answer by default. It
asks only for a regular file that you can write and that a tool such as
Nix does not build. --yes answers yes. With no, or with no terminal, ck
leaves the link alone and prints the block to add to your dotfiles. An old line
with "ck shell-init" is removed when you say yes.`,
		Args:      cobra.MaximumNArgs(1),
		ValidArgs: shellNames,
		Example: `  ck shell install
  ck shell install zsh --print
  ck shell install bash --rc ~/.bashrc --yes`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if refresh {
				return a.refreshShell(cmd.Context())
			}
			return a.shellInstall(cmd.Context(), args, rc, aliases, printOnly)
		},
	}
	cmd.Flags().BoolVar(&printOnly, "print", false, "show the target and the line, and change nothing")
	cmd.Flags().StringVar(&rc, "rc", "", "use this file as the target")
	cmd.Flags().BoolVar(&aliases, "aliases", false, "also define the short names: ec2, ecs, gce, and mig")
	cmd.Flags().BoolVar(&refresh, "refresh", false, "write the shell file again if it exists, and nothing else")
	_ = cmd.Flags().MarkHidden("refresh") // cannot fail: the flag is defined above
	return cmd
}

func newShellUninstallCmd(a *env) *cobra.Command {
	var rc string
	cmd := &cobra.Command{
		Use:   "uninstall [shell]",
		Short: "Remove the line and the shell file",
		Long: `Remove the line that loads the shell file from your startup files, and
delete the shell file. The command removes the block with its markers, an
old "# >>> ck >>>" block, and a line with no markers. The command asks
first. --yes skips the question. For a link, it asks to edit the real
file, and --yes answers that question too.`,
		Example: `  ck shell uninstall
  ck shell uninstall zsh --yes`,
		Args:      cobra.MaximumNArgs(1),
		ValidArgs: shellNames,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.shellUninstall(cmd.Context(), args, rc)
		},
	}
	cmd.Flags().StringVar(&rc, "rc", "", "also look for the line in this file")
	return cmd
}

func (a *env) goos() string {
	if a.deps.GOOS != "" {
		return a.deps.GOOS
	}
	return runtime.GOOS
}

// shellEnv gives shellinit what it needs to find the startup file. The
// PowerShell profile path comes from PowerShell itself ($PROFILE). ck tries
// pwsh first, then Windows PowerShell.
func (a *env) shellEnv(ctx context.Context) shellinit.Env {
	return shellinit.Env{
		GOOS:   a.goos(),
		Getenv: a.Getenv,
		PowerShellProfile: func() (string, error) {
			var last error
			for _, name := range []string{"pwsh", "powershell"} {
				out, err := a.Runner().Output(ctx, run.Cmd{Name: name, Args: []string{"-NoProfile", "-Command", "$PROFILE"}})
				if err == nil && strings.TrimSpace(string(out)) != "" {
					return strings.TrimSpace(string(out)), nil
				}
				last = err
			}
			return "", last
		},
	}
}

// shellFor returns the shell named in args, or the shell of the environment.
func (a *env) shellFor(args []string) (string, error) {
	if len(args) == 1 {
		for _, n := range shellNames {
			if args[0] == n {
				return n, nil
			}
		}
		return "", fmt.Errorf("unknown shell %q: use zsh, bash, or powershell", args[0])
	}
	sh, err := shellinit.ShellName(a.goos(), a.Getenv)
	if err != nil {
		return "", ui.Hint(err, "Run: ck shell install zsh")
	}
	return sh, nil
}

// completion returns the completion code for shell. It is the code that
// ck completion prints.
func (a *env) completion(shell string) (string, error) {
	var b bytes.Buffer
	var err error
	switch shell {
	case shellinit.Zsh:
		err = a.root.GenZshCompletion(&b)
	case shellinit.Bash:
		err = a.root.GenBashCompletionV2(&b, true)
	case shellinit.PowerShell:
		err = a.root.GenPowerShellCompletionWithDesc(&b)
	default:
		err = fmt.Errorf("no completion for %q", shell)
	}
	return b.String(), err
}

func (a *env) installOptions(rc string, aliases, removeLegacy bool) shellinit.InstallOptions {
	return shellinit.InstallOptions{
		RC: rc, Aliases: aliases, RemoveLegacy: removeLegacy,
		Version: a.deps.Build.Version, Completion: a.completion,
	}
}

func (a *env) shellInstall(ctx context.Context, args []string, rc string, aliases, printOnly bool) error {
	shell, err := a.shellFor(args)
	if err != nil {
		return err
	}
	env := a.shellEnv(ctx)
	plan, err := shellinit.Detect(ctx, env, shell, rc)
	if err != nil {
		return err
	}
	// --explain is --print: the plan is what install would do.
	if printOnly || a.G.Explain {
		_, err := fmt.Fprint(a.Deps.Stdout, plan.Summary())
		return err
	}
	u := a.UI()
	_ = u.Begin("", "shell install", shell)
	railed := u.RailOpen()
	_ = u.Gap()
	a.showPlan(u, plan)
	canAsk := a.G.Yes || a.Deps.Terminal
	// ADR 0009: with a linked startup file and no terminal, ck asks nothing.
	// It leaves the link alone, writes the shell file, and prints the block.
	if !canAsk && !plan.Symlink {
		return ui.Hint(errors.New("there is no terminal to ask first"), "ck shell install --yes")
	}
	if canAsk {
		question := "Write the shell file and the line?"
		switch {
		case plan.Symlink || plan.Loaded:
			question = "Write the shell file?"
		case plan.HasLegacy():
			question = "Write the shell file and the line, and remove the old shell-init line?"
		}
		if err := a.confirm(ctx, u, question); err != nil {
			return err
		}
	}
	o := a.installOptions(rc, aliases, plan.HasLegacy())
	o.ThroughLink = a.askThroughLink(ctx, u, plan.Link, plan.LinkDest(), plan.Symlink && plan.Editable && plan.Changes, "Add the ck line there?")
	if err := a.applyShellInstall(ctx, u, plan, shell, o); err != nil {
		return err
	}
	load := loadCommand(shell, a.tilde(plan.ShellFile))
	if u.RailOpen() {
		_ = u.End(ui.MarkDone, "done", load)
	} else {
		u.Info("Open a new shell, or run: %s", load)
	}
	a.copyBlock(u, plan, o.ThroughLink, railed)
	return nil
}

func loadCommand(shell, file string) string {
	if shell == shellinit.PowerShell {
		return ". " + file
	}
	return "source " + file
}

// confirm asks for the last word on a change that the person already asked
// for by running the command. The default is yes. --yes answers it. A no stops
// the command and closes the rail with a warning.
func (a *env) confirm(ctx context.Context, u *ui.UI, question string) error {
	return u.ConfirmDefault(ctx, question, a.G.Yes, true)
}

// askThroughLink asks to edit the real file behind a link. Editing a file that
// the person did not name is riskier, so the default is no. need is false when
// the real file does not qualify (for example, a tool such as Nix builds it),
// and then the answer is no even with --yes. Without a terminal, only --yes
// gives a yes.
func (a *env) askThroughLink(ctx context.Context, u *ui.UI, link, dest string, need bool, action string) bool {
	if !need {
		return false
	}
	if a.G.Yes {
		return true
	}
	if !a.Deps.Terminal {
		return false
	}
	q := fmt.Sprintf("`%s` is a link to `%s`. %s", filepath.Base(link), a.tilde(dest), action)
	ok, err := u.AskDefault(ctx, q, false, false)
	return err == nil && ok
}

// say reports a finished step: a done line on the rail, a plain info line
// otherwise.
func say(u *ui.UI, format string, args ...any) {
	if u.RailOpen() {
		_ = u.Line(ui.MarkDone, fmt.Sprintf(format, args...))
		return
	}
	u.Info(format, args...)
}

// showPlan shows the plan before the question, so the person says yes to a
// known change.
func (a *env) showPlan(u *ui.UI, plan shellinit.Plan) {
	if !u.RailOpen() {
		lead := ""
		if !a.G.Yes && !a.Deps.Terminal {
			lead = "ck would do this:\n"
		}
		_, _ = fmt.Fprint(a.Deps.Stderr, lead+plan.Summary())
		return
	}
	_ = u.Line(ui.MarkNote, "ck will do this")
	row := func(verb, text string) { _ = u.Line(ui.MarkNone, fmt.Sprintf("  %-7s %s", verb, text)) }
	row("write", a.tilde(plan.ShellFile))
	switch {
	case plan.Loaded:
		row("keep", "the line in "+a.tilde(plan.Target)+" that loads it")
	case plan.Symlink && !plan.Changes:
		row("keep", "the block in "+a.tilde(plan.Target))
	case plan.Symlink && plan.Editable:
		row("ask", "to add the line to "+a.tilde(plan.Real)+", behind the link "+a.tilde(plan.Link))
	case plan.Symlink:
		row("skip", a.tilde(plan.Target)+": "+plan.NoEdit)
	case plan.OldBlock:
		row("change", "the old ck block in "+a.tilde(plan.Target)+" to the Cloud Kit block")
	case plan.Present:
		row("write", "the block in "+a.tilde(plan.Target)+" again")
	default:
		row("add", "the line that loads it, to "+a.tilde(plan.Target))
	}
	for _, m := range plan.Move {
		row("remove", "the block from "+a.tilde(m))
	}
	for _, l := range plan.Legacy {
		if l.Symlink {
			row("keep", "the old shell-init line in "+a.tilde(l.Path)+" (a link: remove it by hand)")
			continue
		}
		row("remove", "the old shell-init line in "+a.tilde(l.Path))
	}
}

// applyShellInstall writes the files, then reports each case of the plan. The
// report follows the plan that ck made before the write.
func (a *env) applyShellInstall(ctx context.Context, u *ui.UI, plan shellinit.Plan, shell string, o shellinit.InstallOptions) error {
	if _, err := shellinit.Install(ctx, a.shellEnv(ctx), shell, o); err != nil {
		return err
	}
	say(u, "Wrote %s", a.tilde(plan.ShellFile))
	switch {
	case plan.Loaded:
		u.Info("A line in %s loads it already, so ck added nothing.", a.tilde(plan.Target))
	case plan.Symlink && o.ThroughLink && plan.Editable:
		say(u, "Added the line to %s. %s stays a link.", a.tilde(plan.Real), a.tilde(plan.Link))
	case plan.Symlink && !plan.Changes:
		u.Info("The block is in %s already.", a.tilde(plan.Target))
	case plan.Symlink:
		why := plan.NoEdit
		if plan.Editable {
			why = "you did not say yes to the edit of " + a.tilde(plan.Real)
		}
		u.Warn("%s is a link, and ck left it alone: %s. Add this to the source of your dotfiles:", a.tilde(plan.Link), why)
	case plan.OldBlock:
		say(u, "Changed the old ck block in %s to the Cloud Kit block", a.tilde(plan.Target))
	default:
		say(u, "Added the line to %s", a.tilde(plan.Target))
	}
	if o.RemoveLegacy {
		say(u, "Removed the old shell-init line.")
	}
	return nil
}

// copyBlock prints the block for the person to add by hand when ck left a
// link alone. It prints after the rail, so the block is easy to copy.
func (a *env) copyBlock(u *ui.UI, plan shellinit.Plan, through, railed bool) {
	if !plan.Symlink || plan.Loaded || !plan.Changes || (through && plan.Editable) {
		return
	}
	if railed {
		_ = u.Block(a.Deps.Stdout, plan.Block)
		return
	}
	_, _ = fmt.Fprint(a.Deps.Stdout, plan.Block)
}

func (a *env) shellUninstall(ctx context.Context, args []string, rc string) error {
	shell, err := a.shellFor(args)
	if err != nil {
		return err
	}
	r, err := shellinit.FindInstalled(ctx, a.shellEnv(ctx), shell, rc)
	if err != nil {
		return err
	}
	u := a.UI()
	_ = u.Begin("", "shell uninstall", shell)
	_ = u.Gap()
	if r.Empty() {
		u.Info("ck is not loaded by a shell file. Nothing to remove.")
		_ = u.End(ui.MarkNone, "", "")
		return nil
	}
	a.showRemoval(u, r)
	if a.G.Explain {
		return app.Explain(u)
	}
	if err := a.confirm(ctx, u, "Remove ck from your shell?"); err != nil {
		return err
	}
	var left []shellinit.Holder
	for i, t := range r.Targets {
		if !t.Symlink {
			continue
		}
		r.Targets[i].Through = a.askThroughLink(ctx, u, t.Link, t.LinkDest(), t.Editable, "Remove the ck line there?")
		if !r.Targets[i].Through {
			left = append(left, r.Targets[i])
		}
	}
	if err := r.Apply(ctx); err != nil {
		return err
	}
	for _, t := range r.Targets {
		switch {
		case !t.Symlink:
			say(u, "Removed the ck line from %s", a.tilde(t.Path))
		case t.Through && t.Editable:
			say(u, "Removed the ck line from %s. %s stays a link.", a.tilde(t.Real), a.tilde(t.Link))
		}
	}
	for _, t := range left {
		why := t.NoEdit
		if t.Editable {
			why = "you did not say yes to the edit of " + a.tilde(t.Real)
		}
		u.Warn("%s is a link, and ck left it alone: %s. Remove the ck line from the source of your dotfiles by hand.", a.tilde(t.Link), why)
	}
	if r.HasFile {
		say(u, "Deleted %s", a.tilde(r.ShellFile))
	}
	if u.RailOpen() {
		return u.End(ui.MarkDone, "done: open a new shell to finish", "")
	}
	u.Info("Removed ck from your shell. Open a new shell to finish.")
	return nil
}

// showRemoval shows what uninstall will change, before the question.
func (a *env) showRemoval(u *ui.UI, r shellinit.Removal) {
	if u.RailOpen() {
		_ = u.Line(ui.MarkNote, "ck will do this")
		row := func(verb, text string) { _ = u.Line(ui.MarkNone, fmt.Sprintf("  %-7s %s", verb, text)) }
		for _, t := range r.Targets {
			switch {
			case !t.Symlink:
				row("remove", "the ck line from "+a.tilde(t.Path))
			case t.Editable:
				row("ask", "to remove the ck line from "+a.tilde(t.Real)+", behind the link "+a.tilde(t.Link))
			default:
				row("skip", a.tilde(t.Link)+": "+t.NoEdit)
			}
		}
		if r.HasFile {
			row("delete", a.tilde(r.ShellFile))
		}
		return
	}
	var b strings.Builder
	for _, t := range r.Targets {
		switch {
		case !t.Symlink:
			fmt.Fprintf(&b, "  Remove the ck line from %s\n", t.Path)
		case t.Editable:
			fmt.Fprintf(&b, "  %s is a link to %s. ck asks before it edits the real file.\n", t.Link, t.LinkDest())
		default:
			fmt.Fprintf(&b, "  %s is a link: ck does not edit it (%s). Remove the ck line by hand.\n", t.Link, t.NoEdit)
		}
	}
	if r.HasFile {
		fmt.Fprintf(&b, "  Delete %s\n", r.ShellFile)
	}
	_, _ = fmt.Fprint(a.Deps.Stderr, "ck will do this:\n"+b.String())
}

// refreshShell writes the shell file again if it exists, and does nothing
// else. ck update calls it through the new binary, so the shell file matches
// the new code.
func (a *env) refreshShell(ctx context.Context) error {
	_, err := shellinit.Refresh(ctx, a.shellEnv(ctx), a.deps.Build.Version, a.completion)
	return err
}
