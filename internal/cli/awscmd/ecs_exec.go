package awscmd

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/text"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// defaultExecCommand starts bash, or sh when the image has no bash. The test
// runs inside the container, because ck cannot know the image.
const defaultExecCommand = `/bin/sh -c 'command -v bash >/dev/null && exec bash || exec sh'`

// rejectJSON refuses -o json for a command that hands the terminal to a tool.
// The output of the tool is not JSON.
func (a *env) rejectJSON(name string) error {
	if a.G.Output.JSON() {
		return fmt.Errorf("%s has no JSON output: it shows the stream of a system tool. Use -o table", name)
	}
	return nil
}

func newECSExecCmd(a *env, f *awsFlags) *cobra.Command {
	e := &ecsFlags{}
	var taskID, container string
	cmd := &cobra.Command{
		Use:   "exec",
		Short: "Run a shell or command in a container",
		Long: `Run a shell or a command in a container, with ECS Exec. With no command,
Cloud Kit runs bash, and sh when the container has no bash. With no --task and
no --container, it picks the only choice, or shows a list.

Before it connects, Cloud Kit checks that ECS Exec is on for the task, that the
exec agent runs in the container, and that session-manager-plugin is
installed. When a check fails, Cloud Kit prints the fix. It never runs the fix.

A command with one word after -- goes as it is. A command with more words
goes as one word for each argument, quoted for the shell of the container.`,
		Example: `  ck aws ecs exec
  ck aws ecs exec -c my-cluster -s my-service --container app -- ls -la /app
  ck aws ecs exec --task 0123456789abcdef -- 'ps aux | head'`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 && cmd.ArgsLenAtDash() != 0 {
				return ui.Hint(errors.New("put the command after --"), "ck aws ecs exec -- "+strings.Join(args, " "))
			}
			if err := a.rejectJSON("ecs exec"); err != nil {
				return err
			}
			if err := run.Need(a.Runner(), run.AWS); err != nil {
				return err
			}
			ctx := cmd.Context()
			u := a.UI()
			a.open(u, "ecs exec")
			if a.G.Explain && taskID != "" && container != "" {
				// The IDs fill in the command, so --explain needs no lookup.
				cluster, _, err := a.localCluster(e, a.savedContext(f))
				if err != nil {
					return err
				}
				if cluster != "" {
					t := ecsTarget{cluster: cluster, task: aws.Task{ID: taskID}, container: container}
					return app.Explain(u, app.CmdStep(execCmd(f, t, args)))
				}
			}
			api, err := a.awsAPI(ctx, f)
			if err != nil {
				return err
			}
			t, err := a.chooseContainerTarget(ctx, u, f, api, e, taskID, container)
			if err != nil {
				return err
			}
			// The check only says yes or no, so --explain skips it.
			if !a.G.Explain {
				if err := aws.CheckExec(t.task, t.container, f.target()); err != nil {
					return err
				}
			}
			if err := run.Need(a.Runner(), run.SessionManagerPlugin); err != nil {
				return err
			}
			if u.RailOpen() {
				_ = u.Line(ui.MarkDone, fmt.Sprintf("Checked ECS Exec on the task %s, container %s", t.task.ID, t.container))
			}
			what := "bash in " + t.container
			if len(args) > 0 {
				what = "one command in " + t.container
			}
			// The tool draws on the terminal, so the rail must end first.
			if u.RailOpen() && !a.G.Explain {
				_ = u.End(ui.MarkNote, "Running "+what+". Type exit to leave.", "")
			}
			c := execCmd(f, t, args)
			// Foreground gives the terminal to the session until it ends.
			c.Stdin, c.Stdout, c.Stderr, c.Foreground = u.In, a.Deps.Stdout, u.Err, true
			return app.Act(ctx, a.Factory, u, c)
		},
	}
	e.addCluster(cmd)
	e.addService(cmd)
	cmd.Flags().StringVar(&taskID, "task", "", "the task ID (default: the only running task of the service, else a list)")
	cmd.Flags().StringVar(&container, "container", "", "the container name (default: the only container, else a list)")
	job.MarkInteractive(cmd)
	return cmd
}

func newECSPortForwardCmd(a *env, f *awsFlags) *cobra.Command {
	e := &ecsFlags{}
	var taskID, container string
	var remote, local int
	cmd := &cobra.Command{
		Use:   "port-forward",
		Short: "Forward a local port to a container",
		Long: `Forward a local port over SSM to a port of a container. With no --task and
no --container, Cloud Kit picks the only choice, or shows a list. --local
defaults to --remote. The forward starts again when the session ends. Press
Ctrl+C to close it.

Before it connects, Cloud Kit runs the checks of 'ecs exec': ECS Exec is on
for the task, and the exec agent runs in the container. It also needs
session-manager-plugin. When a check fails, Cloud Kit prints the fix. It never
runs the fix.`,
		Example: `  ck aws ecs port-forward --remote 8080
  ck aws ecs port-forward -c my-cluster -s my-service --container app --remote 5432 --local 15432`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := a.rejectJSON("ecs port-forward"); err != nil {
				return err
			}
			if err := app.CheckPort("--remote", remote); err != nil {
				return err
			}
			if local == 0 {
				local = remote
			}
			if err := app.CheckPort("--local", local); err != nil {
				return err
			}
			if err := run.Need(a.Runner(), aws.Tools...); err != nil {
				return err
			}
			ctx := cmd.Context()
			u := a.UI()
			a.open(u, "ecs port-forward")
			api, err := a.awsAPI(ctx, f)
			if err != nil {
				return err
			}
			t, err := a.chooseContainerTarget(ctx, u, f, api, e, taskID, container)
			if err != nil {
				return err
			}
			// Check the runtime ID first. A container that has not started has no
			// exec agent, and this error says it more plainly.
			target, err := aws.SSMTarget(t.task, t.container)
			if err != nil {
				return err
			}
			if a.G.Explain {
				args, err := ssmForwardArgs(f, target, "", remote, local)
				if err != nil {
					return err
				}
				return app.Explain(u, app.Step{Tool: "aws", Args: args})
			}
			if err := aws.CheckExec(t.task, t.container, f.target()); err != nil {
				return err
			}
			if u.RailOpen() {
				_ = u.Line(ui.MarkDone, fmt.Sprintf("Checked ECS Exec on the task %s, container %s", t.task.ID, t.container))
			}
			// The forward draws its own live screen, so the rail ends here.
			_ = app.EndRail(u)
			return a.ecsPortForward(ctx, f, target, t.task.ID+"/"+t.container, remote, local)
		},
	}
	e.addCluster(cmd)
	e.addService(cmd)
	cmd.Flags().StringVar(&taskID, "task", "", "the task ID (default: the only running task of the service, else a list)")
	cmd.Flags().StringVar(&container, "container", "", "the container name (default: the only container, else a list)")
	cmd.Flags().IntVar(&remote, "remote", 0, "the port in the container (required)")
	cmd.Flags().IntVar(&local, "local", 0, "the port on this machine (default: --remote)")
	job.MarkInteractive(cmd)
	return cmd
}

// ecsPortForward forwards a local port to a container. The loop opens the
// session again when it drops. label names the container on screen.
func (a *env) ecsPortForward(ctx context.Context, f *awsFlags, target, label string, remote, local int) error {
	args, err := ssmForwardArgs(f, target, "", remote, local)
	if err != nil {
		return err
	}
	a.UI().Info("Forwarding localhost:%d -> %s:%d. Press Ctrl+C to close.", local, label, remote)
	return a.SSH.ForwardLoop(ctx, cloudKey, "aws", target, fmt.Sprintf(":%d → %s:%d", local, label, remote), args)
}

// execCommand joins args into the one string that ECS Exec takes. A single
// argument is a full command line that the user quoted already, such as
// 'ps aux | head'. Several arguments are words of the shell, so each gets
// quoted to keep its spaces.
func execCommand(args []string) string {
	if len(args) == 1 {
		return args[0]
	}
	quoted := make([]string, len(args))
	for i, s := range args {
		quoted[i] = run.Quote(s)
	}
	return text.Join(" ", quoted...)
}

func newECSLogsCmd(a *env, f *awsFlags) *cobra.Command {
	e := &ecsFlags{}
	var taskID, container string
	var follow bool
	cmd := &cobra.Command{
		Use:   "logs",
		Short: "Show the logs of a container",
		Long: `Show the logs of a container. Cloud Kit reads the awslogs options of the
container from its task definition, then runs 'aws logs tail' on its log
stream. With -f, the command follows the log until Ctrl+C. A container with no
awslogs driver has no logs to read, and Cloud Kit says so.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := a.rejectJSON("ecs logs"); err != nil {
				return err
			}
			if err := run.Need(a.Runner(), run.AWS); err != nil {
				return err
			}
			ctx := cmd.Context()
			u := a.UI()
			a.open(u, "ecs logs")
			api, err := a.awsAPI(ctx, f)
			if err != nil {
				return err
			}
			t, err := a.chooseContainerTarget(ctx, u, f, api, e, taskID, container)
			if err != nil {
				return err
			}
			logs, err := app.WaitCall(ctx, a.Factory, u, "Finding the log group of "+t.container, func(ctx context.Context, p *ui.Progress) (aws.LogSettings, error) {
				logs, err := aws.ContainerLogs(ctx, api.ECS, t.task.TaskDefinitionArn, t.container)
				if err == nil {
					p.Result("Found the log group " + logs.Group)
				}
				return logs, err
			})
			if err != nil {
				return err
			}
			args := []string{"logs", "tail", logs.Group, "--log-stream-name-prefix", logs.LogStreamPrefix(t.container, t.task.ID)}
			if follow {
				args = append(args, "--follow")
			}
			// A log group can live in another region than the task.
			target := &awsFlags{profile: f.profile, region: app.FirstOf(logs.Region, f.region)}
			// The log lines print after the rail, so the rail must end first.
			if u.RailOpen() && !a.G.Explain {
				_ = u.End(ui.MarkNone, "", "")
			}
			return app.Act(ctx, a.Factory, u, run.Cmd{
				Name: "aws", Args: ssmArgs(target, args...),
				Stdin: u.In, Stdout: a.Deps.Stdout, Stderr: u.Err, Foreground: true,
			})
		},
	}
	e.addCluster(cmd)
	e.addService(cmd)
	cmd.Flags().StringVar(&taskID, "task", "", "the task ID (default: the only running task of the service, else a list)")
	cmd.Flags().StringVar(&container, "container", "", "the container name (default: the only container, else a list)")
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "follow the log until Ctrl+C")
	job.MarkInteractive(cmd)
	return cmd
}

// execCmd is the aws command of ecs exec for t. With no args it opens bash.
func execCmd(f *awsFlags, t ecsTarget, args []string) run.Cmd {
	command := defaultExecCommand
	if len(args) > 0 {
		command = execCommand(args)
	}
	return run.Cmd{Name: "aws", Args: ssmArgs(f, "ecs", "execute-command", "--cluster", t.cluster, "--task", t.task.ID, "--container", t.container, "--interactive", "--command", command)}
}
