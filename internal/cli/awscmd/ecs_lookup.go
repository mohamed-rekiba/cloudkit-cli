package awscmd

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// ecsFlags holds the values of -c and -s, and the command that has them.
type ecsFlags struct {
	cluster string
	service string
	cmd     *cobra.Command
}

func (e *ecsFlags) addCluster(cmd *cobra.Command) {
	e.cmd = cmd
	cmd.Flags().StringVarP(&e.cluster, "cluster", "c", "", "the cluster (default: CK_ECS_CLUSTER, the saved context, then a list; a bare -c shows the list)")
}

func (e *ecsFlags) addService(cmd *cobra.Command) {
	e.cmd = cmd
	cmd.Flags().StringVarP(&e.service, "service", "s", "", "the service (default: CK_ECS_SERVICE, the saved context, then a list; a bare -s shows the list)")
}

// bare says whether the user gave the flag name with no value, to ask for
// the list and skip the defaults.
func (e *ecsFlags) bare(name string) bool { return e.cmd != nil && app.NoValue(e.cmd, name) }

// ecsTarget is the thing an ecs command works on. The lookups fill the
// fields in order, and a command stops at the last field that it needs.
type ecsTarget struct {
	cluster   string
	service   string
	task      aws.Task
	container string
}

// ecsProfile returns the profile that owns the saved context. The context is
// one file for each profile, and the default profile is called default.
func (a *env) ecsProfile(f *awsFlags) string {
	return app.FirstOf(aws.ProfileOf(f.profile, a.Getenv), "default")
}

// place returns the profile and region for a done line. N/A shows when no
// region is known.
func (a *env) place(f *awsFlags, api *aws.API) string {
	return a.ecsProfile(f) + " · " + app.FirstOf(api.Region, aws.RegionOf(f.region, a.Getenv), "N/A")
}

// listInWait runs lk behind a spinner. plural and where fill the done line.
func (a *env) listInWait(ctx context.Context, u *ui.UI, lk job.Lookup, plural, where string) ([]job.Choice, error) {
	var list []job.Choice
	err := u.Wait(ctx, "Finding the "+plural, func(ctx context.Context, p *ui.Progress) error {
		var err error
		if list, err = lk.List(ctx, ""); err != nil {
			return err
		}
		p.Result(fmt.Sprintf("Found %d %s%s", len(list), plural, where))
		return nil
	})
	return list, err
}

// pickECS picks one choice of lk. With fetch, the call runs behind a spinner
// first, so the user sees progress before a list. The rail notes when the
// only choice was taken.
func (a *env) pickECS(ctx context.Context, u *ui.UI, lk job.Lookup, fetch bool, noTerminal func(error) error) (job.Choice, error) {
	if fetch {
		lk.Wait = func(ctx context.Context, label string, fn func(ctx context.Context) error) error {
			return u.Wait(ctx, label, func(ctx context.Context, _ *ui.Progress) error { return fn(ctx) })
		}
	}
	c, only, err := a.autoPick(ctx, u, lk, noTerminal)
	if err != nil {
		return job.Choice{}, err
	}
	if only {
		note := "Using " + lk.What + " " + c.Value
		app.Note(u, note, note)
	}
	return c, nil
}

// chooseClusterService finds the cluster, and with needService the service.
// The order is flag, environment, saved context, the only choice, then a
// list. The order lets a script set the value and a person choose it. A rail
// line tells where a value that was not a flag came from.
func (a *env) chooseClusterService(ctx context.Context, u *ui.UI, f *awsFlags, api *aws.API, e *ecsFlags, needService bool) (ecsTarget, error) {
	var saved aws.ECSContext
	loaded := false
	load := func() (aws.ECSContext, error) {
		if loaded {
			return saved, nil
		}
		path, err := aws.ECSContextFile(a.Getenv, a.ecsProfile(f))
		if err != nil {
			return saved, err
		}
		saved, err = aws.LoadECSContext(path)
		loaded = err == nil
		return saved, err
	}
	var from []string // sources of the values, for usingLine
	var t ecsTarget

	cluster, source, err := a.localCluster(e, load)
	if err != nil {
		return ecsTarget{}, err
	}
	t.cluster = cluster
	if source != "" {
		from = append(from, source)
	}
	finders := a.readyFinder(api)
	setHint := func(err error) error {
		return ui.Hint(fmt.Errorf("%w\nOr set one with -c or -s, or with CK_ECS_CLUSTER or CK_ECS_SERVICE", err), "ck aws ecs use <cluster>")
	}
	if t.cluster == "" {
		c, err := a.pickECS(ctx, u, finders.clusters(), true, setHint)
		if err != nil {
			return ecsTarget{}, err
		}
		t.cluster = c.Value
	}
	if !needService {
		a.usingLine(u, t, from)
		return t, nil
	}

	if !e.bare("service") {
		t.service = app.FirstOf(e.service, a.Getenv("CK_ECS_SERVICE"))
	}
	if t.service != "" && e.service == "" {
		from = append(from, "CK_ECS_SERVICE")
	}
	if t.service == "" && !e.bare("service") {
		s, err := load()
		if err != nil {
			return ecsTarget{}, err
		}
		// The saved service fits the saved cluster only.
		if s.Cluster == t.cluster {
			t.service = s.Service
			if t.service != "" && !slices.Contains(from, "saved context") {
				from = append(from, "saved context")
			}
		}
	}
	if t.service == "" {
		lk := finders.services(func() string { return t.cluster })
		lk.Hint = "ck aws ecs services -c " + t.cluster
		s, err := a.pickECS(ctx, u, lk, true, setHint)
		if err != nil {
			return ecsTarget{}, err
		}
		t.service = s.Value
	}
	a.usingLine(u, t, from)
	return t, nil
}

// localCluster finds the cluster with no cloud call: -c, then CK_ECS_CLUSTER,
// then the saved context that load reads. source names where it came from,
// or is empty for -c. An empty cluster means none of them has one, or a bare
// -c.
func (a *env) localCluster(e *ecsFlags, load func() (aws.ECSContext, error)) (cluster, source string, err error) {
	if e.bare("cluster") {
		return "", "", nil // a bare -c asks for the list
	}
	if e.cluster != "" {
		return e.cluster, "", nil
	}
	if c := a.Getenv("CK_ECS_CLUSTER"); c != "" {
		return c, "CK_ECS_CLUSTER", nil
	}
	s, err := load()
	if err != nil || s.Cluster == "" {
		return "", "", err
	}
	return s.Cluster, "saved context", nil
}

// savedContext returns a reader of the saved context of the profile.
func (a *env) savedContext(f *awsFlags) func() (aws.ECSContext, error) {
	return func() (aws.ECSContext, error) {
		path, err := aws.ECSContextFile(a.Getenv, a.ecsProfile(f))
		if err != nil {
			return aws.ECSContext{}, err
		}
		return aws.LoadECSContext(path)
	}
}

// usingLine shows the target on the rail with its sources, so a value from a
// variable or a file is not a surprise. It writes nothing without a rail.
func (a *env) usingLine(u *ui.UI, t ecsTarget, from []string) {
	if !u.RailOpen() || len(from) == 0 {
		return
	}
	line := "Using cluster " + t.cluster
	if t.service != "" {
		line += ", service " + t.service
	}
	_ = u.Line(ui.MarkDone, line+" ("+strings.Join(from, ", ")+")")
}

// chooseTask finds the task. A taskID names it. Without one, only running
// tasks count, from the service, or from the whole cluster when no service is
// set.
func (a *env) chooseTask(ctx context.Context, u *ui.UI, api *aws.API, t ecsTarget, taskID string) (ecsTarget, error) {
	if taskID != "" {
		var err error
		t.task, err = app.WaitCall(ctx, a.Factory, u, "Finding the task "+taskID, func(ctx context.Context, p *ui.Progress) (aws.Task, error) {
			task, err := aws.DescribeTask(ctx, api.ECS, t.cluster, taskID)
			if err == nil {
				p.Result("Found the task " + taskID)
			}
			return task, err
		})
		return t, err
	}
	var tasks []aws.Task
	lk := a.readyFinder(api).tasks(func() string { return t.cluster }, func() string { return t.service }, func(l []aws.Task) { tasks = l })
	lk.EmptyHint = "ck aws ecs tasks -c " + t.cluster
	c, err := a.pickECS(ctx, u, lk, true, func(err error) error {
		return fmt.Errorf("%w\nOr pass --task with one of the IDs", err)
	})
	if err != nil {
		return ecsTarget{}, err
	}
	i := slices.IndexFunc(tasks, func(k aws.Task) bool { return k.ID == c.Value })
	t.task = tasks[i]
	return t, nil
}

// chooseContainer finds the container of the task: the one that name gives,
// the only one, or a pick.
func (a *env) chooseContainer(ctx context.Context, u *ui.UI, t ecsTarget, name string) (ecsTarget, error) {
	if name != "" {
		if _, ok := t.task.Container(name); !ok {
			return ecsTarget{}, fmt.Errorf("task %s has no container %q. Its containers: %s", t.task.ID, name, strings.Join(t.task.ContainerNames(), ", "))
		}
		t.container = name
		return t, nil
	}
	c, err := a.pickECS(ctx, u, containers(t.task), false, func(err error) error {
		return fmt.Errorf("%w\nOr pass --container with one of the names", err)
	})
	if err != nil {
		return ecsTarget{}, err
	}
	t.container = c.Value
	return t, nil
}

// chooseContainerTarget runs the whole chain of lookups. Three commands need a
// container. The service is not needed when taskID names the task, because a
// task ID holds its own cluster.
func (a *env) chooseContainerTarget(ctx context.Context, u *ui.UI, f *awsFlags, api *aws.API, e *ecsFlags, taskID, container string) (ecsTarget, error) {
	t, err := a.chooseClusterService(ctx, u, f, api, e, taskID == "")
	if err != nil {
		return ecsTarget{}, err
	}
	if t, err = a.chooseTask(ctx, u, api, t, taskID); err != nil {
		return ecsTarget{}, err
	}
	return a.chooseContainer(ctx, u, t, container)
}
