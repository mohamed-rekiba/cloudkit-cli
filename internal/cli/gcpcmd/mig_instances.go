package gcpcmd

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/gcp"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/text"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

func newMIGInstancesCmd(a *env, f *gcpFlags, m *migFlags) *cobra.Command {
	gf := a.groupFinder(f, m)
	cmd := &cobra.Command{
		Use:   "instances [group]",
		Short: "List the instances of a group",
		Long:  "List the instances of a managed instance group.\n\n" + groupArgText,
		Example: `  ck gcp mig instances my-group
  ck gcp mig instances my-group -o json`,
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
			return app.WithRail(u, "GCP", "mig instances", ref, func() error {
				grp, err := a.pickGroup(cmd.Context(), u, gf, ref)
				if err != nil {
					return err
				}
				if a.G.Explain {
					return app.Explain(u, app.CmdStep(a.gcloud(f).GroupInstancesCmd(grp)))
				}
				list, err := app.WaitCall(cmd.Context(), a.Factory, u, "Finding the instances of "+grp.Name, func(ctx context.Context, p *ui.Progress) ([]gcp.GroupInstance, error) {
					list, err := a.gcloud(f).GroupInstances(ctx, grp)
					if err == nil && len(list) > 0 {
						p.Result(fmt.Sprintf("Found %d %s in %s", len(list), text.Plural(len(list), "instance"), grp.Name))
					}
					return list, err
				})
				if err != nil {
					return err
				}
				if len(list) == 0 && u.RailOpen() {
					_ = u.Line(ui.MarkWarn, "No instances in "+grp.Name)
					return nil
				}
				t := ui.Table{Header: []string{"NAME", "STATUS", "HEALTH", "ACTION", "TEMPLATE"}}
				for _, i := range list {
					t.Rows = append(t.Rows, []string{i.Name, app.Dash(i.Status), app.Dash(i.Health), app.Dash(i.Action), app.Dash(i.Template)})
				}
				_ = u.End(ui.MarkNone, "", "")
				return u.Print(t, list)
			})
		},
	}
	job.MarkLists(cmd)
	gf.lookup().Arg(cmd)
	return cmd
}
