package gcpcmd

import (
	"context"
	"fmt"
	"io"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/gcp"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/text"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// migResize is the data of -o json for resize.
type migResize struct {
	Group    string        `json:"group"`
	Scope    gcp.GroupType `json:"scope"`
	Location string        `json:"location"`
	Size     int           `json:"size"`
	Waited   bool          `json:"waited"`
}

func newMIGResizeCmd(a *env, f *gcpFlags, m *migFlags) *cobra.Command {
	var wait bool
	gf := a.groupFinder(f, m)
	cmd := &cobra.Command{
		Use:   "resize [group] <size>",
		Short: "Change the target size of a group",
		Long: `Change the target size of a group. A smaller size deletes instances, in an
order that gcloud picks. The command returns when gcloud accepts the request.
With --wait, it waits until the group is stable.

With one argument, the argument is the size, and Cloud Kit shows a pick list of
the groups in a terminal. Without a terminal, or with -o json, a missing group
fails and names ck gcp mig ls.`,
		Example: `  ck gcp mig resize web-mig 5 --region us-central1 --wait
  ck gcp mig resize 5`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ref, sizeArg := "", args[0]
			if len(args) == 2 {
				ref, sizeArg = args[0], args[1]
			}
			u := a.UI()
			if err := a.needGroup(u, gf, ref); err != nil {
				return err
			}
			size, err := gcp.ParseSize(sizeArg)
			if err != nil {
				return err
			}
			if err := run.Need(a.Runner(), gcp.Tools...); err != nil {
				return err
			}
			return app.WithRail(u, "GCP", "mig resize", text.Join(" ", ref, sizeArg), func() error {
				ctx := cmd.Context()
				grp, err := a.pickGroup(ctx, u, gf, ref)
				if err != nil {
					return err
				}
				change := fmt.Sprintf("to %d %s", size, text.Plural(size, "instance"))
				detail := fmt.Sprintf("%d %s", size, text.Plural(size, "instance"))
				if !grp.SizeUnknown {
					change = fmt.Sprintf("from %d to %d %s", grp.TargetSize, size, text.Plural(size, "instance"))
					detail = fmt.Sprintf("%d → %s", grp.TargetSize, detail)
				}
				err = a.changeGroup(ctx, u, a.gcloud(f), grp, migChange{
					Doing: "Resizing", Past: "Resized", Asked: "Asked gcloud to resize",
					Question: fmt.Sprintf("Resize %s %s?", grp.Label(), change),
					Detail:   detail, Wait: wait,
					Start: func(ctx context.Context, out io.Writer) error {
						return a.gcloud(f).Resize(ctx, out, grp, size)
					},
				})
				if err != nil {
					return err
				}
				res := migResize{Group: grp.Name, Scope: grp.Scope, Location: grp.Location, Size: size, Waited: wait}
				return app.EndResult(u, ui.Table{Header: []string{"GROUP", "LOCATION", "SIZE", "WAITED"}, Rows: [][]string{{res.Group, res.Location, strconv.Itoa(size), strconv.FormatBool(wait)}}}, res)
			})
		},
	}
	cmd.Flags().BoolVar(&wait, "wait", false, "wait until the group is stable")
	job.MarkWrites(cmd)
	gf.lookup().Arg(cmd)
	return cmd
}
