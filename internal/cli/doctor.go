package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/doctor"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/shellinit"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

func newDoctorCmd(a *env) *cobra.Command {
	var host string
	var remote, fix bool
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check the system tools and a host entry",
		Long: `Check that the system tools of each cloud are installed, and that its
credentials work. Without --host, a bad credential is a warning.

--host checks one SSH host entry for tunnel and sync. --remote also checks
that rsync is on the instance.

Without --fix, doctor changes nothing: it prints the fix for each problem.
--fix offers each fix that a local change makes, such as the shell file of
ck shell install, and asks before each one. --yes skips the questions.`,
		Example: `  ck doctor
  ck doctor --fix
  ck doctor --host my-host --remote`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if remote && host == "" {
				return errors.New("--remote needs --host")
			}
			if fix && host != "" {
				return errors.New("--fix works without --host only")
			}
			ctx := cmd.Context()
			r := a.Runner()
			u := a.UI()
			_ = u.Begin("", "doctor", host)
			rail := u.RailOpen()
			var checks []doctor.Check
			doctorClouds := make([]doctor.Checker, len(a.clouds))
			for i, c := range a.clouds {
				doctorClouds[i] = c
				checks = append(checks, c.Tools(ctx)...)
			}
			checks = append(checks, sharedToolChecks(r)...)
			checks = append(checks, pathCheck(a, r))
			if rail {
				if err := doctor.Show(u, checks); err != nil {
					return err
				}
			}
			label, done := "Checking the sign-in of "+a.cloudNames(), "Checked the sign-in of "+a.cloudNames()
			if host != "" {
				label, done = "Checking the host entry "+host, "Checked the host entry "+host
			}
			var calls []doctor.Check
			_ = u.Wait(ctx, label, func(ctx context.Context, p *ui.Progress) error {
				if host == "" {
					for _, c := range a.clouds {
						calls = append(calls, c.Credentials(ctx, nil)...)
					}
				} else {
					calls = doctor.HostChecks(ctx, a.Factory, host, remote, doctorClouds)
				}
				p.Result(done)
				return nil
			})
			if host == "" {
				calls = append(calls, shellChecks(ctx, a)...)
			}
			if rail {
				if err := doctor.Show(u, calls); err != nil {
					return err
				}
			}
			checks = append(checks, calls...)
			failed := doctor.Failed(checks)
			if !rail {
				if err := doctor.Report(u, checks); err != nil && failed == nil {
					return err
				}
			}
			switch {
			case fix && a.G.Explain:
				u.Info("--explain makes no fix. The report names the fix of each problem.")
			case fix:
				if err := applyFixes(ctx, u, a.G.Yes, checks); err != nil {
					return err
				}
			}
			if rail {
				if err := doctor.Finish(u, checks); err != nil {
					return err
				}
			}
			return failed
		},
	}
	cmd.Flags().StringVar(&host, "host", "", "check this SSH host entry")
	cmd.Flags().BoolVar(&remote, "remote", false, "with --host, also check that rsync is on the instance")
	cmd.Flags().BoolVar(&fix, "fix", false, "offer each local fix, and ask before each one")
	return cmd
}

// shellChecks turns the checks of the shell file into doctor rows. Each JSON
// name starts with "shell", so a row makes sense without its section.
func shellChecks(ctx context.Context, a *env) []doctor.Check {
	rows := shellinit.Check(ctx, a.shellEnv(ctx), a.deps.Build.Version, a.completion)
	checks := make([]doctor.Check, 0, len(rows))
	for _, r := range rows {
		name := r.Name
		if !strings.HasPrefix(name, "shell") {
			name = "shell " + name
		}
		c := doctor.Check{Check: name, Result: r.Result, Detail: r.Detail, Section: "Shell", FixDesc: r.FixDesc, Fix: r.Fix}
		if r.Result != ui.ResultOK {
			c.Hint = "ck shell install"
		}
		checks = append(checks, c)
	}
	return checks
}

// applyFixes offers the fix of each check that has one, and asks before each.
// A fix runs the code of its own command, so ck doctor --fix and that command
// give the same result.
func applyFixes(ctx context.Context, u *ui.UI, yes bool, checks []doctor.Check) error {
	fixed, offered := 0, 0
	for _, c := range checks {
		if c.Fix == nil {
			continue
		}
		offered++
		ok, err := u.Ask(ctx, "Fix: "+c.FixDesc+"?", yes)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if err := c.Fix(ctx); err != nil {
			return fmt.Errorf("fix %s: %w", c.Check, err)
		}
		fixed++
		u.Info("Fixed: %s", c.FixDesc)
	}
	switch {
	case offered == 0:
		u.Info("No local fix to make.")
	case fixed > 0:
		u.Info("Open a new shell, then run ck doctor again.")
	}
	return nil
}

// cloudNames joins the cloud names for a label, such as "AWS and GCP".
func (a *env) cloudNames() string {
	names := make([]string, len(a.cloudCmds))
	for i, c := range a.cloudCmds {
		names[i] = strings.ToUpper(c.Name())
	}
	switch len(names) {
	case 0:
		return "each cloud"
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// sharedToolChecks covers the tools that tunnel and sync need on every cloud.
// A cloud checks its own tools in Tools.
func sharedToolChecks(r run.Runner) []doctor.Check {
	return []doctor.Check{doctor.ToolCheck(r, run.SSH), doctor.ToolCheck(r, run.Rsync)}
}

// pathCheck compares the first ck on PATH with the running binary. A different
// file usually means an older copy sits earlier in PATH, so the row names both
// paths.
func pathCheck(a *env, r run.Runner) doctor.Check {
	const name = "ck on PATH"
	running, err := a.executablePath()
	if err != nil {
		return doctor.Warn(name, err.Error())
	}
	found, err := r.LookPath("ck")
	if err != nil {
		return doctor.Warn(name, fmt.Sprintf("no ck on PATH. Add the folder of %s to PATH.", running))
	}
	resolved, err := filepath.EvalSymlinks(found)
	if err != nil {
		return doctor.Warn(name, fmt.Sprintf("cannot read %s: %v", found, err))
	}
	if resolved != running {
		return doctor.Warn(name, fmt.Sprintf("the first ck on PATH is %s, but this run is %s. Remove one, or put the folder of %s first in PATH.", resolved, running, running))
	}
	return doctor.OK(name, resolved)
}
