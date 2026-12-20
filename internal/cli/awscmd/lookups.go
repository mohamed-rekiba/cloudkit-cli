package awscmd

import (
	"context"
	"errors"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/text"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// The lookups of ck aws. Each one covers a kind of argument or flag, so the
// matching, the completion, and the pick list are written once.

// profileLookup covers every profile of the AWS config files, the same ones
// that the session commands list.
func (a *env) profileLookup() job.Lookup {
	return a.profilesWhere("profile", "Pick a profile", allProfiles)
}

// ssoProfileLookup covers the profiles that sign in with SSO. Only those can
// log in.
func (a *env) ssoProfileLookup() job.Lookup {
	return a.profilesWhere("SSO profile", "Pick an SSO profile", ssoProfiles)
}

// profilesWhere builds a lookup over the profiles that keep returns. The row
// of the profile in AWS_PROFILE is marked as current.
func (a *env) profilesWhere(what, title string, keep func(aws.Profiles) []aws.Profile) job.Lookup {
	var configPath string
	return job.Lookup{
		Kind:      job.KindProfile,
		What:      what,
		Title:     title,
		Hint:      "ck aws switch",
		EmptyHint: "aws configure sso",
		Header:    []string{"PROFILE", "ACCOUNT", "REGION"},
		Current:   func() string { return a.Getenv("AWS_PROFILE") },
		Target: func() string {
			if configPath == "" {
				return ""
			}
			return "in " + configPath
		},
		Find: func(_ context.Context, ref string) ([]job.Choice, error) {
			profiles, path, err := a.loadProfiles()
			if err != nil {
				return nil, err
			}
			configPath = path
			var list []job.Choice
			for _, p := range keep(profiles) {
				list = append(list, job.Choice{
					Value:  p.Name,
					Label:  p.Name,
					Cells:  []string{p.Name, accountLabel(p), app.FirstOf(p.Region, "N/A")},
					Detail: string(p.Kind),
				})
			}
			return job.Match(list, ref), nil
		},
	}
}

// regionLookup covers the fixed list of regions. A region outside the list
// still works when typed in full.
func (a *env) regionLookup() job.Lookup {
	return job.Lookup{
		Kind: job.KindRegion,
		What: "region",
		Hint: "ck aws region us-east-1",
		Find: func(_ context.Context, ref string) ([]job.Choice, error) {
			list := make([]job.Choice, len(awsRegions))
			for i, r := range awsRegions {
				list[i] = job.Choice{Value: r, Label: r}
			}
			return job.Match(list, ref), nil
		},
	}
}

// ecsFinder builds the ECS lookups. It takes the API from a function, because
// a command has the API already while a completion must connect first.
type ecsFinder struct {
	a   *env
	api func(context.Context) (*aws.API, error)
}

// completionFinder connects on the first lookup call.
func (a *env) completionFinder(f *awsFlags) ecsFinder {
	return ecsFinder{a: a, api: func(ctx context.Context) (*aws.API, error) { return a.connect(ctx, f.target()) }}
}

// readyFinder reuses the API of a running command.
func (a *env) readyFinder(api *aws.API) ecsFinder {
	return ecsFinder{a: a, api: func(context.Context) (*aws.API, error) { return api, nil }}
}

func names(list []string) []job.Choice {
	var out []job.Choice
	for _, n := range list {
		out = append(out, job.Choice{Value: n, Label: n})
	}
	return out
}

// clusters covers the ECS clusters.
func (e ecsFinder) clusters() job.Lookup {
	return job.Lookup{
		Kind:    job.KindECSCluster,
		What:    "cluster",
		Hint:    "ck aws ecs clusters",
		Timeout: e.a.Timeout,
		Find: func(ctx context.Context, ref string) ([]job.Choice, error) {
			api, err := e.api(ctx)
			if err != nil {
				return nil, err
			}
			list, err := aws.ListClusters(ctx, api.ECS)
			if err != nil {
				return nil, e.a.TimedOut(err)
			}
			return job.Match(names(list), ref), nil
		},
	}
}

// services covers the services of one cluster. cluster is a function because
// the value may not be known when the lookup is built. An empty cluster gives
// no choices.
func (e ecsFinder) services(cluster func() string) job.Lookup {
	return job.Lookup{
		Kind:    job.KindECSService,
		What:    "service",
		Hint:    "ck aws ecs services",
		Timeout: e.a.Timeout,
		Find: func(ctx context.Context, ref string) ([]job.Choice, error) {
			c := cluster()
			if c == "" {
				return nil, nil
			}
			api, err := e.api(ctx)
			if err != nil {
				return nil, err
			}
			list, err := aws.ListServices(ctx, api.ECS, c)
			if err != nil {
				return nil, e.a.TimedOut(err)
			}
			return job.Match(names(list), ref), nil
		},
	}
}

// tasks covers the running tasks of a cluster, limited to one service when
// service gives a name. keep, when set, receives the tasks that the call
// found, so the caller can use their full data.
func (e ecsFinder) tasks(cluster, service func() string, keep func([]aws.Task)) job.Lookup {
	return job.Lookup{
		Kind:      job.KindECSTask,
		What:      "task",
		Qualifier: "running",
		Hint:      "ck aws ecs tasks",
		Timeout:   e.a.Timeout,
		// Name the service when set, else the cluster.
		Target: func() string {
			if s := service(); s != "" {
				return "in service " + s
			}
			return "in cluster " + cluster()
		},
		Find: func(ctx context.Context, ref string) ([]job.Choice, error) {
			c := cluster()
			if c == "" {
				return nil, nil
			}
			api, err := e.api(ctx)
			if err != nil {
				return nil, err
			}
			list, err := aws.ListTasks(ctx, api.ECS, c, service(), false)
			if err != nil {
				return nil, e.a.TimedOut(err)
			}
			if keep != nil {
				keep(list)
			}
			var out []job.Choice
			for _, t := range list {
				out = append(out, job.Choice{
					Value:  t.ID,
					Label:  t.Label(),
					Detail: text.Join(", ", t.Status, t.Service, strings.Join(t.ContainerNames(), "+")),
				})
			}
			return job.Match(out, ref), nil
		},
	}
}

// containers covers the containers of a task that is already known, so no
// call goes out.
func containers(t aws.Task) job.Lookup {
	return job.Lookup{
		Kind: job.KindECSContainer,
		What: "container",
		Hint: "ck aws ecs task --task " + t.ID,
		Find: func(_ context.Context, ref string) ([]job.Choice, error) {
			return job.Match(names(t.ContainerNames()), ref), nil
		},
	}
}

// completeECS adds completion to -c, -s, --task, and --container wherever a
// command has them, and to the arguments of ecs use. Each of the flags is a
// pick flag: a bare one shows a list. A completion cannot ask the user, so it
// uses the quiet lookup of the cluster.
func (a *env) completeECS(ecsCmd *cobra.Command, f *awsFlags) {
	fn := a.completionFinder(f)
	for _, sub := range ecsCmd.Commands() {
		flagValue := func(name string) func() string {
			return func() string { return app.FlagValue(sub, name) }
		}
		cluster := func() string {
			c, _ := a.quietCluster(f, flagValue("cluster")())
			return c
		}
		if sub.Flags().Lookup("cluster") != nil {
			fn.clusters().MustFlag(sub, "cluster")
			app.MarkPick(sub, "cluster")
		}
		if sub.Flags().Lookup("service") != nil {
			fn.services(cluster).MustFlag(sub, "service")
			app.MarkPick(sub, "service")
		}
		if sub.Flags().Lookup("task") != nil {
			service := func() string {
				if sub.Flags().Lookup("service") == nil {
					return ""
				}
				c, saved := a.quietCluster(f, flagValue("cluster")())
				s := app.FirstOf(flagValue("service")(), a.Getenv("CK_ECS_SERVICE"))
				// The saved service fits the saved cluster only.
				if s == "" && saved.Cluster == c {
					s = saved.Service
				}
				return s
			}
			fn.tasks(cluster, service, nil).MustFlag(sub, "task")
			app.MarkPick(sub, "task")
		}
		if sub.Flags().Lookup("container") != nil {
			fn.taskContainers(cluster, flagValue("task")).MustFlag(sub, "container")
			app.MarkPick(sub, "container")
		}
		if sub.Name() == "use" {
			sub.ValidArgsFunction = a.completeECSUse(fn)
		}
	}
}

// taskContainers covers the containers of the task that task names. An empty
// cluster or task gives no choices.
func (e ecsFinder) taskContainers(cluster, task func() string) job.Lookup {
	return job.Lookup{
		Kind:    job.KindECSContainer,
		What:    "container",
		Hint:    "ck aws ecs task",
		Timeout: e.a.Timeout,
		Find: func(ctx context.Context, ref string) ([]job.Choice, error) {
			c, t := cluster(), task()
			if c == "" || t == "" {
				return nil, nil
			}
			api, err := e.api(ctx)
			if err != nil {
				return nil, err
			}
			tk, err := aws.DescribeTask(ctx, api.ECS, c, t)
			if err != nil {
				return nil, e.a.TimedOut(err)
			}
			return job.Match(names(tk.ContainerNames()), ref), nil
		},
	}
}

// completeECSUse completes the first argument as a cluster and the second as a
// service of that cluster.
func (a *env) completeECSUse(fn ecsFinder) cobra.CompletionFunc {
	return a.Completion.Func(2, func(ctx context.Context, _ *cobra.Command, args []string) ([]cobra.Completion, error) {
		lk := fn.clusters()
		if len(args) == 1 {
			lk = fn.services(func() string { return args[0] })
		}
		list, err := lk.List(ctx, "")
		if err != nil {
			return nil, err
		}
		var out []cobra.Completion
		for _, c := range list {
			if app.Completable(c.Value) {
				out = append(out, c.Value)
			}
		}
		return out, nil
	})
}

// quietCluster finds the cluster with the order of chooseClusterService, but
// stops before any question or list. It also returns the saved context. A
// file that cannot be read counts as no context, because a completion must
// not fail.
func (a *env) quietCluster(f *awsFlags, flag string) (string, aws.ECSContext) {
	var saved aws.ECSContext
	if path, err := aws.ECSContextFile(a.Getenv, a.ecsProfile(f)); err == nil {
		saved, _ = aws.LoadECSContext(path)
	}
	return app.FirstOf(flag, a.Getenv("CK_ECS_CLUSTER"), saved.Cluster), saved
}

// autoPick picks one choice of lk. A list of one item is taken without a
// question, and only is true then. noTerminal, when set, rewrites the error
// of a list that needs a terminal.
func (a *env) autoPick(ctx context.Context, u *ui.UI, lk job.Lookup, noTerminal func(error) error) (c job.Choice, only bool, err error) {
	lk.AutoPick = true
	found := 0
	find := lk.Find
	lk.Find = func(ctx context.Context, ref string) ([]job.Choice, error) {
		list, err := find(ctx, ref)
		found = len(list)
		return list, err
	}
	c, err = job.Pick(ctx, job.NewPrompter(a.Factory, u), lk, "")
	if err != nil {
		// job.Pick names the choices already. The caller adds how to name one
		// without a list.
		var nameErr *job.NameRequiredError
		if !a.Deps.Terminal && errors.As(err, &nameErr) && noTerminal != nil {
			err = noTerminal(err)
		}
		return job.Choice{}, false, err
	}
	return c, found == 1, nil
}
