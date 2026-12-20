package awscmd

import (
	"context"
	"fmt"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

func newECSClustersCmd(a *env, f *awsFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "clusters",
		Short: "List clusters",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			u := a.UI()
			a.open(u, "ecs clusters")
			api, err := a.awsAPI(cmd.Context(), f)
			if err != nil {
				return err
			}
			if a.G.Explain {
				return app.Explain(u, app.NoteStep("would list the clusters with ecs ListClusters"))
			}
			place := a.place(f, api)
			list, err := a.listInWait(cmd.Context(), u, a.readyFinder(api).clusters(), "clusters", " in "+place)
			if err != nil {
				return err
			}
			table, names := nameList("CLUSTER", list)
			return app.EndList(u, len(list), "No clusters in "+place, table, names)
		},
	}
	job.MarkLists(cmd)
	return cmd
}

// nameList makes the table of a list of names, and the bare names for -o json.
func nameList(header string, list []job.Choice) (ui.Table, []string) {
	t := ui.Table{Header: []string{header}}
	var names []string
	for _, c := range list {
		names = append(names, c.Value)
		t.Rows = append(t.Rows, []string{c.Value})
	}
	return t, names
}

func newECSServicesCmd(a *env, f *awsFlags) *cobra.Command {
	e := &ecsFlags{}
	cmd := &cobra.Command{
		Use:   "services",
		Short: "List the services of a cluster",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			u := a.UI()
			a.open(u, "ecs services")
			api, err := a.awsAPI(cmd.Context(), f)
			if err != nil {
				return err
			}
			t, err := a.chooseClusterService(cmd.Context(), u, f, api, e, false)
			if err != nil {
				return err
			}
			if a.G.Explain {
				return app.Explain(u, app.NoteStep("would list the services of %s with ecs ListServices", t.cluster))
			}
			list, err := a.listInWait(cmd.Context(), u, a.readyFinder(api).services(func() string { return t.cluster }), "services", " in "+t.cluster)
			if err != nil {
				return err
			}
			table, names := nameList("SERVICE", list)
			return app.EndList(u, len(list), "No services in "+t.cluster, table, names)
		},
	}
	e.addCluster(cmd)
	job.MarkLists(cmd)
	return cmd
}

func newECSDescribeCmd(a *env, f *awsFlags) *cobra.Command {
	e := &ecsFlags{}
	cmd := &cobra.Command{
		Use:   "describe",
		Short: "Show the status of a service",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			u := a.UI()
			a.open(u, "ecs describe")
			api, err := a.awsAPI(cmd.Context(), f)
			if err != nil {
				return err
			}
			t, err := a.chooseClusterService(cmd.Context(), u, f, api, e, true)
			if err != nil {
				return err
			}
			if a.G.Explain {
				return app.Explain(u, app.NoteStep("would describe the service %s in %s with ecs DescribeServices", t.service, t.cluster))
			}
			s, err := app.WaitCall(cmd.Context(), a.Factory, u, "Finding the service "+t.service, func(ctx context.Context, p *ui.Progress) (aws.ECSService, error) {
				s, err := aws.DescribeService(ctx, api.ECS, t.cluster, t.service)
				if err == nil {
					p.Result("Found the service " + t.service)
				}
				return s, err
			})
			if err != nil {
				return err
			}
			table := ui.Table{
				Header: []string{"SERVICE", "STATUS", "RUNNING", "DESIRED", "TASK DEFINITION", "EXEC"},
				Rows:   [][]string{{s.Name, s.Status, strconv.Itoa(int(s.Running)), strconv.Itoa(int(s.Desired)), s.TaskDefinition, onOff(s.ExecEnabled)}},
			}
			_ = u.Gap()
			fields := []ui.Field{
				{Label: "Status", Value: s.Status},
				{Label: "Running", Value: fmt.Sprintf("%d of %d", s.Running, s.Desired)},
				{Label: "Task definition", Value: s.TaskDefinition},
				{Label: "Exec", Value: onOff(s.ExecEnabled)},
			}
			if err := u.Result("Service "+s.Name, fields, table, s); err != nil {
				return err
			}
			return app.EndRail(u)
		},
	}
	e.addCluster(cmd)
	e.addService(cmd)
	app.MarkCallsCloud(cmd)
	return cmd
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func newECSTasksCmd(a *env, f *awsFlags) *cobra.Command {
	e := &ecsFlags{}
	var all bool
	cmd := &cobra.Command{
		Use:   "tasks",
		Short: "List the tasks of a service",
		Long: `List the running tasks of a service. With --all, the list adds the stopped
tasks that ECS still keeps. Each container of a task has its own row.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			u := a.UI()
			a.open(u, "ecs tasks")
			api, err := a.awsAPI(cmd.Context(), f)
			if err != nil {
				return err
			}
			t, err := a.chooseClusterService(cmd.Context(), u, f, api, e, true)
			if err != nil {
				return err
			}
			if a.G.Explain {
				which := "running"
				if all {
					which = "running and stopped"
				}
				return app.Explain(u, app.NoteStep("would list the %s tasks of %s in %s with ecs ListTasks and DescribeTasks", which, t.service, t.cluster))
			}
			tasks, err := app.WaitCall(cmd.Context(), a.Factory, u, "Finding the tasks", func(ctx context.Context, p *ui.Progress) ([]aws.Task, error) {
				tasks, err := aws.ListTasks(ctx, api.ECS, t.cluster, t.service, all)
				if err == nil {
					p.Result(fmt.Sprintf("Found %d tasks in %s", len(tasks), t.service))
				}
				return tasks, err
			})
			if err != nil {
				return err
			}
			return app.EndList(u, len(tasks), "No tasks in "+t.service, a.taskTable(tasks), tasks)
		},
	}
	e.addCluster(cmd)
	e.addService(cmd)
	cmd.Flags().BoolVar(&all, "all", false, "add the stopped tasks that ECS still keeps")
	job.MarkLists(cmd)
	return cmd
}

func (a *env) taskTable(tasks []aws.Task) ui.Table {
	t := ui.Table{Header: []string{"TASK ID", "STATUS", "DESIRED", "CONTAINER", "CONTAINER STATUS", "EXEC AGENT", "AGE"}}
	for _, task := range tasks {
		ago := app.Age(task.CreatedAt, a.Now())
		if len(task.Containers) == 0 {
			t.Rows = append(t.Rows, []string{task.ID, task.Status, task.DesiredStatus, "-", "-", "-", ago})
		}
		for _, c := range task.Containers {
			t.Rows = append(t.Rows, []string{task.ID, task.Status, task.DesiredStatus, c.Name, app.Dash(c.Status), app.Dash(c.ExecAgent), ago})
		}
	}
	return t
}

func newECSTaskCmd(a *env, f *awsFlags) *cobra.Command {
	e := &ecsFlags{}
	var taskID string
	cmd := &cobra.Command{
		Use:   "task",
		Short: "Show one task",
		Long: `Show one task. With no --task, Cloud Kit lists the running tasks of the
cluster, and shows a list when there is more than one.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			u := a.UI()
			a.open(u, "ecs task")
			api, err := a.awsAPI(cmd.Context(), f)
			if err != nil {
				return err
			}
			t, err := a.chooseClusterService(cmd.Context(), u, f, api, e, false)
			if err != nil {
				return err
			}
			if a.G.Explain && taskID != "" {
				return app.Explain(u, app.NoteStep("would describe the task %s in %s with ecs DescribeTasks", taskID, t.cluster))
			}
			if t, err = a.chooseTask(cmd.Context(), u, api, t, taskID); err != nil {
				return err
			}
			if a.G.Explain {
				// The pick list read the task already, so only the table is left.
				return app.Explain(u, app.NoteStep("would show the task %s in %s", t.task.ID, t.cluster))
			}
			task := t.task
			rows := a.taskRows(task)
			_ = u.Gap()
			if err := u.Result("Task "+task.ID, fieldsOf(rows), ui.Table{Header: []string{"FIELD", "VALUE"}, Rows: rows}, task); err != nil {
				return err
			}
			return app.EndRail(u)
		},
	}
	e.addCluster(cmd)
	cmd.Flags().StringVar(&taskID, "task", "", "the task ID (default: the only running task, else a list)")
	app.MarkCallsCloud(cmd)
	return cmd
}

// taskRows returns the cells that both the task table and the task box show.
func (a *env) taskRows(t aws.Task) [][]string {
	rows := [][]string{
		{"Task ID", t.ID},
		{"Cluster", t.Cluster},
		{"Service", app.Dash(t.Service)},
		{"Status", t.Status},
		{"Desired status", t.DesiredStatus},
		{"Task definition", t.TaskDefinition},
		{"Exec", onOff(t.ExecEnabled)},
		{"Age", app.Age(t.CreatedAt, a.Now())},
	}
	if t.StoppedReason != "" {
		rows = append(rows, []string{"Stopped reason", t.StoppedReason})
	}
	for _, c := range t.Containers {
		rows = append(rows, []string{"Container " + c.Name, fmt.Sprintf("%s, image %s, exec agent %s", app.Dash(c.Status), c.Image, app.Dash(c.ExecAgent))})
	}
	return rows
}
