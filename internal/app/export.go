package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/session"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/shellinit"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// ShellInstallHint is the command that the hints name when the prompt hook
// is not loaded.
const ShellInstallHint = "ck shell install"

// AddExportFlag adds the hidden --export flag. With it, stdout carries only
// shell code for `eval`, and the table moves to stderr. Scripts use it. The
// prompt hook does not, because it reads the pending file.
func AddExportFlag(cmd *cobra.Command, export *bool) {
	cmd.Flags().BoolVar(export, "export", false, "print shell code on stdout, and the table on stderr")
	_ = cmd.Flags().MarkHidden("export") // cannot fail: the flag is defined above
}

// Sessions groups the steps that a session command shares: the store, the end
// of the command, and the shell code that changes the shell.
type Sessions struct{ f *Factory }

// Store returns the store of this terminal. The store finds the terminal with
// CK_SHELL_PID, which the shell file exports.
func (s *Sessions) Store() *session.Store {
	return session.New(session.Env{GOOS: s.f.GOOS(), Getenv: s.f.Getenv, Alive: s.f.Deps.Alive})
}

// Finish ends a command that sets the session. With --export it prints shell
// code and stops. Otherwise it saves sess and queues vars for the prompt hook.
// With no hook, nothing can change the shell, so Finish prints the hint.
func (s *Sessions) Finish(ctx context.Context, u *ui.UI, export bool, sess session.Session, vars []shellinit.Var) error {
	if s.f.G.Explain {
		return s.explain(u, export, vars)
	}
	if export {
		return s.PrintExport(vars)
	}
	changed, err := s.Store().Save(ctx, sess, vars)
	if err != nil {
		return err
	}
	if changed {
		return nil
	}
	return s.ShellHint(ctx, u)
}

// FinishLogout ends a command that clears the session of one cloud. With
// --export it prints shell code. Otherwise it deletes the session and queues
// vars, which unset the variables, for the prompt hook. With no hook it prints
// the hint and returns changed as false, so the caller does not say that the
// variables are gone.
func (s *Sessions) FinishLogout(ctx context.Context, u *ui.UI, cloud string, export bool, vars []shellinit.Var) (changed bool, err error) {
	if s.f.G.Explain {
		return false, s.explain(u, export, vars)
	}
	if export {
		return true, s.PrintExport(vars)
	}
	changed, err = s.Store().Clear(ctx, cloud, vars)
	if err != nil || changed {
		return changed, err
	}
	return false, s.ShellHint(ctx, u)
}

// ErrExplainExport is the error of --explain with --export: the shell runs
// what --export prints, so it would run the explain text.
var ErrExplainExport = errors.New("--explain and --export do not work together: the shell would run what --explain prints")

// explain ends a session command under --explain. It names the variables
// that the command would change, and changes nothing.
func (s *Sessions) explain(u *ui.UI, export bool, vars []shellinit.Var) error {
	if export {
		return ErrExplainExport
	}
	return Explain(u, VarsStep(vars))
}

// PrintExport writes the shell code for vars to stdout, with no other text.
func (s *Sessions) PrintExport(vars []shellinit.Var) error {
	_, err := fmt.Fprint(s.f.Deps.Stdout, s.Export(vars))
	return err
}

// Export returns the shell code for vars, in the syntax of the shell that
// --export-format names.
func (s *Sessions) Export(vars []shellinit.Var) string {
	return shellinit.ExportFor(s.f.G.ExportFormat, vars)
}

// offerDeclinedFile is a marker in the cache folder. Its presence means the
// user said no, so Cloud Kit does not ask again.
const offerDeclinedFile = "shell-offer-declined"

// ShellHint tells the user why the shell did not change, for a session command
// that ran with no prompt hook. In a terminal, if the Factory has an offer and
// the user has not said no, it offers to load the hook. In all other cases it
// prints the hint.
func (s *Sessions) ShellHint(ctx context.Context, u *ui.UI) error {
	f := s.f
	// CK_SHELL is set, so the shell file loaded, but CK_SHELL_PID is not, so the
	// prompt hook did not. An offer to install would not help.
	if f.Getenv("CK_SHELL") != "" {
		u.Info("The shell is unchanged. This shell loaded ck without its prompt hook. Run `%s`, then open a new shell.", ShellInstallHint)
		return nil
	}
	hint := func() error {
		u.Info("The shell is unchanged. Run `%s` to load ck in your shell, then run this command as `ck`.", ShellInstallHint)
		return nil
	}
	dir := f.CacheDir()
	if f.ShellOffer == nil || !f.Deps.Terminal || dir == "" {
		return hint()
	}
	declined := filepath.Join(dir, offerDeclinedFile)
	if _, err := os.Stat(declined); err == nil {
		return hint()
	}
	return f.ShellOffer(ctx, u, func() {
		if os.MkdirAll(dir, 0o700) == nil {
			_ = os.WriteFile(declined, []byte("declined\n"), 0o600)
		}
	}, hint)
}
