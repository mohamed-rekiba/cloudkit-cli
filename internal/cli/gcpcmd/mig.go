package gcpcmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/gcp"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/text"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// migFlags holds the flag that only mig has. A regional group needs --region.
// A zonal group uses --zone, which ck gcp already has.
type migFlags struct {
	region string
}

func newMIGCmd(a *env, f *gcpFlags) *cobra.Command {
	m := &migFlags{}
	cmd := &cobra.Command{
		Use:   "mig",
		Short: "Managed instance groups",
		Long: `Managed instance groups, regional and zonal. Without --region or --zone,
Cloud Kit finds the location from the name of the group. When two locations
hold a group of that name, Cloud Kit shows a list.`,
	}
	cmd.PersistentFlags().StringVar(&m.region, "region", "", "Region (default: found from the name)")
	app.AddGroup(cmd, "Browse", app.MarkExplainAll(app.ExplainShows, newMIGLsCmd(a, f, m), newMIGDescribeCmd(a, f, m), newMIGInstancesCmd(a, f, m))...)
	app.AddGroup(cmd, "Change", app.MarkExplainAll(app.ExplainShows,
		newMIGActionCmd(a, f, m, recreateWords()),
		newMIGActionCmd(a, f, m, restartWords()),
		newMIGResizeCmd(a, f, m),
	)...)
	return app.Group(cmd)
}

func newMIGLsCmd(a *env, f *gcpFlags, m *migFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ls",
		Short: "List managed instance groups",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := run.Need(a.Runner(), gcp.Tools...); err != nil {
				return err
			}
			u := a.UI()
			return app.WithRail(u, "GCP", "mig ls", "", func() error {
				if a.G.Explain {
					c, err := a.gcloud(f).ListGroupsCmd(m.region, f.zone)
					if err != nil {
						return err
					}
					return app.Explain(u, app.CmdStep(c))
				}
				list, err := app.WaitCall(cmd.Context(), a.Factory, u, "Finding the groups", func(ctx context.Context, p *ui.Progress) ([]gcp.Group, error) {
					list, err := a.gcloud(f).ListGroups(ctx, m.region, f.zone)
					if err == nil && len(list) > 0 {
						p.Result(job.FoundText("group", len(list), "", "", app.JoinDots(f.project, m.region, f.zone)))
					}
					return list, err
				})
				if err != nil {
					return err
				}
				t := ui.Table{Header: []string{"NAME", "LOCATION", "SCOPE", "TARGET SIZE", "TEMPLATE", "STABLE"}}
				for _, g := range list {
					t.Rows = append(t.Rows, []string{g.Name, g.Location, g.Scope.String(), strconv.Itoa(g.TargetSize), app.Dash(g.Template), strconv.FormatBool(g.Stable)})
				}
				return app.EndList(u, len(list), "No groups"+inPlace(app.JoinDots(f.project, m.region, f.zone)), t, list)
			})
		},
	}
	job.MarkLists(cmd)
	return cmd
}

// groupArgText is the help text that every command with a group argument
// shares.
const groupArgText = `With no group, Cloud Kit shows a pick list of the groups in a terminal.
Without a terminal, or with -o json, it fails and names ck gcp mig ls.`

func newMIGDescribeCmd(a *env, f *gcpFlags, m *migFlags) *cobra.Command {
	gf := a.groupFinder(f, m)
	cmd := &cobra.Command{
		Use:   "describe [group]",
		Short: "Show a group",
		Long:  "Show a managed instance group. With -o json, the output is the whole gcloud description.\n\n" + groupArgText,
		Example: `  ck gcp mig describe my-group
  ck gcp mig describe my-group -o json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref := app.FirstArg(args)
			u := a.UI()
			if err := a.needGroup(u, gf, ref); err != nil {
				return err
			}
			if err := run.Need(a.Runner(), gcp.Tools...); err != nil {
				return err
			}
			return app.WithRail(u, "GCP", "mig describe", ref, func() error {
				grp, err := a.pickGroup(cmd.Context(), u, gf, ref)
				if err != nil {
					return err
				}
				if a.G.Explain {
					return app.Explain(u, app.CmdStep(a.gcloud(f).DescribeCmd(grp)))
				}
				d, err := app.WaitCall(cmd.Context(), a.Factory, u, "Reading "+grp.Name, func(ctx context.Context, p *ui.Progress) (describedGroup, error) {
					g, full, err := a.gcloud(f).Describe(ctx, grp)
					if err != nil {
						return describedGroup{}, err
					}
					p.Result("Read the group " + g.Name)
					return describedGroup{group: g, full: full}, nil
				})
				if err != nil {
					return err
				}
				g, full := d.group, d.full
				rows := [][]string{
					{"NAME", g.Name},
					{"LOCATION", g.Location},
					{"SCOPE", g.Scope.String()},
					{"TARGET SIZE", strconv.Itoa(g.TargetSize)},
					{"TEMPLATE", app.Dash(g.Template)},
					{"BASE INSTANCE NAME", app.Dash(g.BaseName)},
					{"STABLE", strconv.FormatBool(g.Stable)},
				}
				fields := []ui.Field{
					{Label: "Location", Value: g.Location},
					{Label: "Scope", Value: g.Scope.String()},
					{Label: "Target size", Value: strconv.Itoa(g.TargetSize)},
					{Label: "Template", Value: app.Dash(g.Template)},
					{Label: "Base name", Value: app.Dash(g.BaseName)},
					{Label: "Stable", Value: strconv.FormatBool(g.Stable)},
				}
				if err := u.Result("Group "+g.Name, fields, ui.Table{Rows: rows}, full); err != nil {
					return err
				}
				return u.End(ui.MarkNone, "", "")
			})
		},
	}
	gf.lookup().Arg(cmd)
	return cmd
}

// describedGroup keeps the raw gcloud JSON beside the parsed group, because
// -o json prints the raw form.
type describedGroup struct {
	group gcp.Group
	full  json.RawMessage
}

// migAction is the data of -o json for recreate and restart.
type migAction struct {
	Group    string        `json:"group"`
	Scope    gcp.GroupType `json:"scope"`
	Location string        `json:"location"`
	Action   string        `json:"action"`
	Waited   bool          `json:"waited"`
}

// migChange describes one change of a group. The words differ for each
// command, so the caller sets them.
type migChange struct {
	// Doing and Past are the words of the spinner and of the done line. Asked
	// is the done line when gcloud only accepted the request.
	Doing, Past, Asked string
	// Question is the text that ck asks before it calls gcloud.
	Question string
	// Detail is the extra fact in the done line, such as "2 → 3 instances".
	Detail string
	// Cmd is the gcloud call that starts the change.
	Cmd  run.Cmd
	Wait bool
}

// explainGroup shows the gcloud calls of a change: the start, and with --wait
// the wait until the group is stable.
func explainGroup(u *ui.UI, g *gcp.GCloud, grp gcp.Group, start run.Cmd, wait bool) error {
	steps := []app.Step{app.CmdStep(start)}
	if wait {
		steps = append(steps, app.CmdStep(g.WaitStableCmd(grp)))
	}
	return app.Explain(u, steps...)
}

// changeGroup asks, starts the change, and with --wait waits for the group to
// settle.
//
// It does not use app.WaitCallErr, for two reasons. That helper puts the whole
// Wait under --timeout, but --wait must end only on Ctrl+C. Two Waits would
// also give two done lines and two buffers for the gcloud output. One Wait
// gives one spinner, one done line, and one buffer. Only the start call gets
// the --timeout limit.
func (a *env) changeGroup(ctx context.Context, u *ui.UI, g *gcp.GCloud, grp gcp.Group, ch migChange) error {
	if err := u.Confirm(ctx, ch.Question, a.G.Yes); err != nil {
		return err
	}
	var held *ui.Held
	var prog *ui.Progress
	err := u.Wait(ctx, ch.Doing+" "+grp.Name, func(ctx context.Context, p *ui.Progress) error {
		prog = p
		held = p.Output(a.G.Verbose)
		err := app.CallErr(ctx, a.Factory, func(ctx context.Context) error { return g.Apply(ctx, held, ch.Cmd) })
		if err != nil {
			return toolError(err, held)
		}
		if !ch.Wait {
			p.Result(text.Join("  ", ch.Asked+" "+grp.Name, ch.Detail))
			return nil
		}
		app.PlainOnly(u, "Waiting until %s is stable. Press Ctrl+C to stop waiting.", grp.Name)
		p.Label("Waiting until " + grp.Name + " is stable")
		// No time limit here on purpose: a rollout can take a long time.
		if err := g.WaitStable(ctx, held, grp); err != nil {
			return toolError(err, held)
		}
		p.Result(text.Join("  ", ch.Past+" "+grp.Name, text.Join(", ", ch.Detail, "stable")))
		return nil
	})
	showTool(u, prog, held, a.G.Verbose)
	if errors.Is(err, context.Canceled) && u.RailOpen() {
		_ = u.End(ui.MarkWarn, "stopped waiting. The group may still change", "")
	}
	return err
}

// migActionWords holds the words of one rolling action, so recreate and restart
// share one command builder.
type migActionWords struct {
	Action   rollingAction
	Rolling  string // the name of the action in gcloud
	Asked    string // the done line when gcloud accepts the request
	Short    string
	Long     string
	Question string // the verb that opens the question
	Doing    string
	Past     string
}

// rollingAction is a change that gcloud applies to a group in batches.
type rollingAction string

// The two rolling actions of ck gcp mig.
const (
	actionRecreate rollingAction = "recreate"
	actionRestart  rollingAction = "restart"
)

// recreateWords: the command says recreate, but gcloud calls the action
// replace.
func recreateWords() migActionWords {
	return migActionWords{
		Action: actionRecreate, Rolling: "replace", Asked: "Asked gcloud to recreate",
		Short: "Replace the instances, batch by batch",
		Long:  "Replace the instances of a group, one batch at a time", Question: "Recreate", Doing: "Recreating", Past: "Recreated",
	}
}

func restartWords() migActionWords {
	return migActionWords{
		Action: actionRestart, Rolling: "restart", Asked: "Asked gcloud to restart",
		Short: "Restart the instances, batch by batch",
		Long:  "Restart the instances of a group, one batch at a time", Question: "Restart", Doing: "Restarting", Past: "Restarted",
	}
}

func newMIGActionCmd(a *env, f *gcpFlags, m *migFlags, words migActionWords) *cobra.Command {
	var wait bool
	gf := a.groupFinder(f, m)
	action := string(words.Action)
	cmd := &cobra.Command{
		Use:   action + " [group]",
		Short: words.Short,
		Long: words.Long + `. The command returns when
gcloud accepts the request. With --wait, it waits until the group is stable.

` + groupArgText,
		Example: "  ck gcp mig " + action + " my-group --wait",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref := app.FirstArg(args)
			u := a.UI()
			if err := a.needGroup(u, gf, ref); err != nil {
				return err
			}
			if err := run.Need(a.Runner(), gcp.Tools...); err != nil {
				return err
			}
			return app.WithRail(u, "GCP", "mig "+action, ref, func() error {
				ctx := cmd.Context()
				grp, err := a.pickGroup(ctx, u, gf, ref)
				if err != nil {
					return err
				}
				what := "every instance"
				detail := ""
				if !grp.SizeUnknown {
					what = fmt.Sprintf("%d %s", grp.TargetSize, text.Plural(grp.TargetSize, "instance"))
					detail = what
				}
				g := a.gcloud(f)
				start := g.RollingActionCmd(words.Rolling, grp)
				if a.G.Explain {
					return explainGroup(u, g, grp, start, wait)
				}
				err = a.changeGroup(ctx, u, g, grp, migChange{
					Doing: words.Doing, Past: words.Past, Asked: words.Asked,
					Question: fmt.Sprintf("%s %s of %s?", words.Question, what, grp.Label()),
					Detail:   detail, Wait: wait, Cmd: start,
				})
				if err != nil {
					return err
				}
				res := migAction{Group: grp.Name, Scope: grp.Scope, Location: grp.Location, Action: action, Waited: wait}
				return app.EndResult(u, ui.Table{Header: []string{"GROUP", "LOCATION", "ACTION", "WAITED"}, Rows: [][]string{{res.Group, res.Location, res.Action, strconv.FormatBool(wait)}}}, res)
			})
		},
	}
	cmd.Flags().BoolVar(&wait, "wait", false, "wait until the group is stable")
	job.MarkWrites(cmd)
	gf.lookup().Arg(cmd)
	return cmd
}
