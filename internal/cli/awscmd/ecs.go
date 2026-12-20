package awscmd

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

func newECSCmd(a *env, f *awsFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ecs",
		Short: "Clusters, services, tasks, and logs",
		Long: `ECS clusters, services, and tasks. A command finds its cluster and its
service in this order: the flags (-c and -s), the environment (CK_ECS_CLUSTER
and CK_ECS_SERVICE), the context that 'ecs use' saved for the AWS profile, the
only choice, then a list. Without a terminal there is no list: the command
fails and prints the choices.`,
	}
	app.AddGroup(cmd, "Browse", app.MarkExplainAll(app.ExplainShows,
		newECSClustersCmd(a, f),
		newECSServicesCmd(a, f),
		newECSDescribeCmd(a, f),
		newECSTasksCmd(a, f),
		newECSTaskCmd(a, f),
		newECSLogsCmd(a, f),
	)...)
	app.AddGroup(cmd, "Connect", app.MarkExplainAll(app.ExplainShows, newECSExecCmd(a, f), newECSPortForwardCmd(a, f))...)
	app.AddGroup(cmd, "Change", app.MarkExplainAll(app.ExplainShows, newECSUseCmd(a, f), newECSStopCmd(a, f))...)
	a.completeECS(cmd, f)
	return app.Group(cmd)
}

func newECSUseCmd(a *env, f *awsFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "use [cluster] [service]",
		Short: "Save the cluster and service to use",
		Long: `Save the cluster, and the service, for the current AWS profile. The other
ecs commands use them when the flags and the environment give no value. The
profile is --profile, else AWS_PROFILE, else "default". The file is
ecs-<profile>.json under $XDG_CONFIG_HOME/cloudkit, else ~/.config/cloudkit.

With no cluster, Cloud Kit shows a pick list of the clusters in a terminal.
Without a terminal, or with -o json, it fails and names ck aws ecs clusters.`,
		Example: `  ck aws ecs use my-cluster my-service
  ck aws ecs use my-cluster
  ck aws ecs use`,
		Args: cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := job.NeedName(job.NewPrompter(a.Factory, a.UI()), "cluster", "ck aws ecs clusters", app.FirstArg(args)); err != nil {
				return err
			}
			u := a.UI()
			profile := a.ecsProfile(f)
			path, err := aws.ECSContextFile(a.Getenv, profile)
			if err != nil {
				return err
			}
			c := aws.ECSContext{Cluster: app.FirstArg(args)}
			if len(args) == 2 {
				c.Service = args[1]
			}
			if c.Cluster == "" {
				// A pick list calls the cloud, so the rail must be open first.
				a.open(u, "ecs use")
				api, err := a.awsAPI(cmd.Context(), f)
				if err != nil {
					return err
				}
				pick, err := a.pickECS(cmd.Context(), u, a.readyFinder(api).clusters(), true, nil)
				if err != nil {
					return err
				}
				c.Cluster = pick.Value
			}
			if a.G.Explain {
				what := "the cluster " + c.Cluster
				if c.Service != "" {
					what += " and the service " + c.Service
				}
				return app.Explain(u, app.NoteStep("would save %s to %s", what, path))
			}
			if err := aws.SaveECSContext(path, c); err != nil {
				return err
			}
			a.saved(u, profile, path, c)
			_ = app.EndRail(u)
			out := struct {
				Profile string `json:"profile"`
				aws.ECSContext
			}{profile, c}
			return u.Print(ui.Table{Header: []string{"PROFILE", "CLUSTER", "SERVICE"}, Rows: [][]string{{profile, c.Cluster, app.Dash(c.Service)}}}, out)
		},
	}
	job.MarkArg(cmd, job.KindECSCluster)
	return cmd
}

// saved tells the user that the context file is written. The form follows
// the screen: a rail line, a line with a check mark, or a plain line with the
// path for logs and pipes.
func (a *env) saved(u *ui.UI, profile, path string, c aws.ECSContext) {
	what := c.Cluster
	if c.Service != "" {
		what += ", " + c.Service
	}
	switch {
	case u.RailOpen():
		_ = u.Line(ui.MarkDone, fmt.Sprintf("Saved the context for %s: %s", profile, what))
	case u.ErrColor && !u.JSON:
		_, _ = fmt.Fprintf(u.Err, "%s Saved the context for %s: %s\n", u.Paint(ui.ToneOK, "✔"), profile, what)
	default:
		u.Info("Saved the context for profile %s in %s", profile, path)
	}
}

func newECSStopCmd(a *env, f *awsFlags) *cobra.Command {
	e := &ecsFlags{}
	var taskID, reason string
	var wait bool
	cmd := &cobra.Command{
		Use:   "stop",
		Short: "Stop a task",
		Long: `Stop a task. A service starts a new task to replace it. Cloud Kit asks first;
--yes skips the question. With no --task, Cloud Kit lists the running tasks of
the cluster, and shows a list when there is more than one. With --wait, it
waits until the task is STOPPED.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			u := a.UI()
			a.open(u, "ecs stop")
			if a.G.Explain && taskID != "" {
				// A task ID and a cluster fill in the call, so --explain needs no lookup.
				cluster, _, err := a.localCluster(e, a.savedContext(f))
				if err != nil {
					return err
				}
				if cluster != "" {
					return app.Explain(u, app.NoteStep("%s", stopNote(taskID, cluster, reason, wait)))
				}
			}
			api, err := a.awsAPI(ctx, f)
			if err != nil {
				return err
			}
			t, err := a.chooseClusterService(ctx, u, f, api, e, false)
			if err != nil {
				return err
			}
			if t, err = a.chooseTask(ctx, u, api, t, taskID); err != nil {
				return err
			}
			task := t.task
			if a.G.Explain {
				return app.Explain(u, app.NoteStep("%s", stopNote(task.ID, t.cluster, reason, wait)))
			}
			if err := u.Confirm(ctx, fmt.Sprintf("Stop task %s?", task.Label()), a.G.Yes); err != nil {
				return err
			}
			// With --wait the task may take long, so only Ctrl+C ends the call. Without
			// it, --timeout limits the call.
			callCtx := ctx
			if !wait {
				var cancel context.CancelFunc
				callCtx, cancel = a.Short(ctx)
				defer cancel()
			}
			label, result := "Stopping task "+task.ID, "Asked ECS to stop task "+task.ID
			if wait {
				label, result = "Waiting until the task is STOPPED", "Stopped task "+task.ID
			}
			var res aws.StopResult
			err = u.Wait(callCtx, label, func(ctx context.Context, p *ui.Progress) error {
				var err error
				if res, err = aws.StopTask(ctx, api.ECS, t.cluster, task.ID, reason, wait, 0); err != nil {
					return a.TimedOut(err)
				}
				p.Result(result)
				return nil
			})
			if err != nil {
				return err
			}
			return app.EndResult(u, ui.Table{Header: []string{"TASK ID", "CLUSTER", "STATUS", "REASON"}, Rows: [][]string{{res.ID, res.Cluster, res.Status, res.Reason}}}, res)
		},
	}
	e.addCluster(cmd)
	cmd.Flags().StringVar(&taskID, "task", "", "the task ID (default: the only running task of the cluster, else a list)")
	cmd.Flags().StringVar(&reason, "reason", "Stopped via CLI", "the reason that ECS records for the stop")
	cmd.Flags().BoolVar(&wait, "wait", false, "wait until the task is STOPPED")
	job.MarkWrites(cmd)
	return cmd
}

// stopNote is the --explain note of ecs stop.
func stopNote(task, cluster, reason string, wait bool) string {
	note := fmt.Sprintf("would stop the task %s in %s with ecs StopTask, reason %q", task, cluster, reason)
	if wait {
		note += ", then wait until it is STOPPED"
	}
	return note
}
