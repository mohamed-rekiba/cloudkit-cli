package gcpcmd

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/gcp"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/session"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/shellinit"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/text"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// gcpSessionInfo is one session. The table, -o json, and the shell variables
// all read it.
type gcpSessionInfo struct {
	Configuration string `json:"configuration"`
	Account       string `json:"account"`
	Project       string `json:"project"`
	Region        string `json:"region,omitempty"`
	Zone          string `json:"zone,omitempty"`
}

func newGCPSessionCmd(a *env) *cobra.Command {
	return newGCPPickCmd(a, "session", true, "Pick a gcloud configuration and log in",
		`Pick a gcloud configuration from a list, activate it, log in when the
login has expired, and show the account and the project.`,
		"  # Pick a configuration from a list\n  ck gcp session\n  # Use one configuration\n  ck gcp session my-config")
}

func newGCPSwitchCmd(a *env) *cobra.Command {
	return newGCPPickCmd(a, "switch", false, "Change to another configuration",
		`Pick a gcloud configuration from a list, activate it, and show the account
and the project. It does not log in: run "ck gcp session" for that.`,
		"  # Pick a configuration from a list\n  ck gcp switch\n  # Use one configuration\n  ck gcp switch my-config")
}

// newGCPPickCmd builds session and switch. They share the pick and the shell
// code. Only session checks the login.
func newGCPPickCmd(a *env, name string, login bool, short, long, example string) *cobra.Command {
	var export bool
	cmd := &cobra.Command{
		Use:   name + " [configuration]",
		Short: short,
		Long: long + `

Run "ck shell install" once. Then this command sets the variables and the
prompt of the current terminal, before the next prompt.`,
		Example: example,
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.gcpSession(cmd.Context(), name, export, login, args)
		},
	}
	a.configFinder(&ui.UI{}).lookup().Arg(cmd)
	app.AddExportFlag(cmd, &export)
	return cmd
}

func newGCPLogoutCmd(a *env) *cobra.Command {
	var export bool
	cmd := &cobra.Command{
		Use:   "logout",
		Short: "Clear the gcloud variables",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			u := a.ScreenUI(export)
			return app.WithRail(u, "GCP", "logout", "", func() error {
				changed, err := a.Sessions.FinishLogout(cmd.Context(), u, session.GCP, export, gcpVars(gcpSessionInfo{}))
				if err != nil || !changed {
					return err
				}
				app.Note(u, "The gcloud variables are cleared", "Logged out. The gcloud variables are cleared.")
				return nil
			})
		},
	}
	app.AddExportFlag(cmd, &export)
	return cmd
}

// gcpVars returns the variables of a session, and an empty value clears each.
// CLOUDSDK_ACTIVE_CONFIG_NAME is the one that matters: it ties gcloud in this
// terminal to one configuration, even when another terminal activates a
// different one on the same machine.
func gcpVars(s gcpSessionInfo) []shellinit.Var {
	return []shellinit.Var{
		{Name: gcp.ActiveConfigVar, Value: s.Configuration},
		{Name: "GCLOUD_ACTIVE_CONFIG", Value: s.Configuration},
		{Name: "GCLOUD_ACCOUNT", Value: s.Account},
		{Name: "GCLOUD_PROJECT", Value: s.Project},
	}
}

// gcpSession is the body of session and switch.
func (a *env) gcpSession(ctx context.Context, title string, export, login bool, args []string) error {
	if export && a.G.Explain {
		return app.ErrExplainExport
	}
	if err := run.Need(a.Runner(), gcp.Tools...); err != nil {
		return err
	}
	u := a.ScreenUI(export)
	return app.WithRail(u, "GCP", title, app.FirstArg(args), func() error {
		g := &gcp.GCloud{Runner: a.Runner()}
		cf := a.configFinder(u)
		chosen, err := a.pickConfiguration(ctx, u, cf, app.FirstArg(args))
		if err != nil {
			return err
		}
		if a.G.Explain {
			return a.explainSession(ctx, u, g, chosen, login)
		}
		err = app.WaitCallErr(ctx, a.Factory, u, "Activating "+chosen.Name, func(ctx context.Context, p *ui.Progress) error {
			if err := g.Activate(ctx, chosen.Name); err != nil {
				return err
			}
			p.Result("Activated " + chosen.Name)
			return nil
		})
		if err != nil {
			return err
		}
		app.PlainOnly(u, "Activated the configuration %s.", chosen.Name)

		if login {
			loggedIn, err := a.gcpEnsureLogin(ctx, u, g, chosen)
			if err != nil {
				return err
			}
			if loggedIn {
				// A new login can add the account, so read the configuration again.
				if chosen, err = a.readConfiguration(ctx, u, cf, chosen.Name); err != nil {
					return err
				}
			}
			if chosen.Account == "" {
				return fmt.Errorf("failed to authenticate with gcloud: the configuration %q has no account after the login", chosen.Name)
			}
		}

		info := gcpSessionInfo{Configuration: chosen.Name, Account: chosen.Account, Project: chosen.Project, Region: chosen.Region, Zone: chosen.Zone}
		if err := u.Result("Session", info.fields(), info.table(), info); err != nil {
			return err
		}
		sess := session.Session{Cloud: session.GCP, Name: info.Configuration, Region: info.Region, Account: info.Account, Project: info.Project}
		return a.Sessions.Finish(ctx, u, export, sess, gcpVars(info))
	})
}

// explainSession prints what session and switch would do with cfg, and
// changes nothing. It checks the token, a read, to tell if session would log
// in.
func (a *env) explainSession(ctx context.Context, u *ui.UI, g *gcp.GCloud, cfg gcp.Configuration, login bool) error {
	steps := []app.Step{app.CmdStep(gcp.ActivateCmd(cfg.Name))}
	if login && g.CheckToken(ctx, cfg.Name) != nil {
		steps = append(steps, app.CmdStep(gcp.LoginCmd(cfg.Name)))
	}
	info := gcpSessionInfo{Configuration: cfg.Name, Account: cfg.Account, Project: cfg.Project}
	return app.Explain(u, append(steps, app.VarsStep(gcpVars(info)))...)
}

// readConfiguration reads the configuration again after a login changed it.
func (a *env) readConfiguration(ctx context.Context, u *ui.UI, cf *configFinder, name string) (gcp.Configuration, error) {
	err := app.WaitCallErr(ctx, a.Factory, u, "Reading the configuration "+name, func(ctx context.Context, _ *ui.Progress) error {
		_, err := cf.list(ctx)
		return err
	})
	if err != nil {
		return gcp.Configuration{}, err
	}
	return cf.config(job.Choice{Value: name}), nil
}

// gcpEnsureLogin tests the token and, in a terminal, runs gcloud auth login
// when the token fails. It reports whether it ran the login. The login prompts
// the user, so it needs the terminal for itself: the rail closes before it and
// opens again after it.
func (a *env) gcpEnsureLogin(ctx context.Context, u *ui.UI, g *gcp.GCloud, cfg gcp.Configuration) (bool, error) {
	check := func() error {
		return app.WaitCallErr(ctx, a.Factory, u, "Checking the credentials of "+cfg.Name, func(ctx context.Context, p *ui.Progress) error {
			if err := g.CheckToken(ctx, cfg.Name); err != nil {
				return err
			}
			p.Result(text.Join("  ", "Checked the credentials", cfg.Project))
			return nil
		})
	}
	err := check()
	if err == nil {
		app.PlainOnly(u, "The gcloud credentials are valid.")
		return false, nil
	}
	if !u.Terminal {
		return false, ui.Hint(fmt.Errorf("the gcloud credentials of %q are not valid: %w", cfg.Name, err), "gcloud auth login")
	}
	u.Warn("The gcloud credentials have expired or are missing. Logging in...")
	reopen := u.RailOpen()
	if reopen {
		_ = u.End(ui.MarkNone, "", "")
	}
	if err := g.Login(ctx, cfg.Name, u.In, u.Err); err != nil {
		return true, err
	}
	if reopen {
		_ = u.Begin("GCP", "session", cfg.Name)
		_ = u.Gap()
	}
	if err := check(); err != nil {
		return true, fmt.Errorf("failed to authenticate with gcloud after the login: %w", err)
	}
	return true, nil
}

// table leaves out region and zone when they are empty, so a row never shows
// a blank value.
func (s gcpSessionInfo) table() ui.Table {
	rows := [][]string{
		{"Configuration", s.Configuration},
		{"Account", app.FirstOf(s.Account, "N/A")},
		{"Project", app.FirstOf(s.Project, "(unset)")},
	}
	if s.Region != "" {
		rows = append(rows, []string{"Region", s.Region})
	}
	if s.Zone != "" {
		rows = append(rows, []string{"Zone", s.Zone})
	}
	return ui.Table{Header: []string{"INFO", "VALUE"}, Rows: rows}
}

// fields reuses the rows of table, so the box and the table never differ.
func (s gcpSessionInfo) fields() []ui.Field {
	rows := s.table().Rows
	out := make([]ui.Field, len(rows))
	for i, r := range rows {
		out[i] = ui.Field{Label: r[0], Value: r[1]}
	}
	return out
}
