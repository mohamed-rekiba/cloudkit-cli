package awscmd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	ecstypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

const taskDefARN = "arn:aws:ecs:us-east-1:111111111111:task-definition/web:7"

// fakeECS holds clusters, services, and tasks. It applies the filters that ck
// sends, and it records the calls.
type fakeECS struct {
	clusters []string
	services map[string][]string // service names of each cluster
	tasks    []ecstypes.Task
	taskDef  *ecstypes.TaskDefinition
	hang     bool // makes ListClusters wait until its context ends

	described []string // one cluster/service for each DescribeServices call
	stops     []string // one cluster/task:reason for each StopTask call
	listedIn  []string // one cluster/service for each ListTasks call
}

func (f *fakeECS) ListClusters(ctx context.Context, _ *ecs.ListClustersInput, _ ...func(*ecs.Options)) (*ecs.ListClustersOutput, error) {
	if f.hang {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	var arns []string
	for _, c := range f.clusters {
		arns = append(arns, "arn:aws:ecs:us-east-1:111111111111:cluster/"+c)
	}
	return &ecs.ListClustersOutput{ClusterArns: arns}, nil
}

func (f *fakeECS) ListServices(_ context.Context, in *ecs.ListServicesInput, _ ...func(*ecs.Options)) (*ecs.ListServicesOutput, error) {
	var arns []string
	for _, s := range f.services[sdk.ToString(in.Cluster)] {
		arns = append(arns, "arn:aws:ecs:us-east-1:111111111111:service/"+sdk.ToString(in.Cluster)+"/"+s)
	}
	return &ecs.ListServicesOutput{ServiceArns: arns}, nil
}

func (f *fakeECS) ListTasks(_ context.Context, in *ecs.ListTasksInput, _ ...func(*ecs.Options)) (*ecs.ListTasksOutput, error) {
	f.listedIn = append(f.listedIn, sdk.ToString(in.Cluster)+"/"+sdk.ToString(in.ServiceName))
	var arns []string
	for _, t := range f.tasks {
		if sdk.ToString(t.DesiredStatus) != string(in.DesiredStatus) || sdk.ToString(t.ClusterArn) != sdk.ToString(in.Cluster) {
			continue
		}
		if in.ServiceName != nil && sdk.ToString(t.Group) != "service:"+sdk.ToString(in.ServiceName) {
			continue
		}
		arns = append(arns, sdk.ToString(t.TaskArn))
	}
	return &ecs.ListTasksOutput{TaskArns: arns}, nil
}

func (f *fakeECS) DescribeServices(_ context.Context, in *ecs.DescribeServicesInput, _ ...func(*ecs.Options)) (*ecs.DescribeServicesOutput, error) {
	cluster := sdk.ToString(in.Cluster)
	f.described = append(f.described, cluster+"/"+in.Services[0])
	if !slices.Contains(f.services[cluster], in.Services[0]) {
		return &ecs.DescribeServicesOutput{}, nil
	}
	return &ecs.DescribeServicesOutput{Services: []ecstypes.Service{{
		ServiceName: sdk.String(in.Services[0]), Status: sdk.String("ACTIVE"), RunningCount: 2, DesiredCount: 3, PendingCount: 1,
		TaskDefinition: sdk.String(taskDefARN), EnableExecuteCommand: true,
	}}}, nil
}

func (f *fakeECS) DescribeTasks(_ context.Context, in *ecs.DescribeTasksInput, _ ...func(*ecs.Options)) (*ecs.DescribeTasksOutput, error) {
	var out []ecstypes.Task
	for _, t := range f.tasks {
		for _, want := range in.Tasks {
			if sdk.ToString(t.ClusterArn) == sdk.ToString(in.Cluster) && (want == sdk.ToString(t.TaskArn) || strings.HasSuffix(sdk.ToString(t.TaskArn), "/"+want)) {
				out = append(out, t)
			}
		}
	}
	return &ecs.DescribeTasksOutput{Tasks: out}, nil
}

func (f *fakeECS) DescribeTaskDefinition(context.Context, *ecs.DescribeTaskDefinitionInput, ...func(*ecs.Options)) (*ecs.DescribeTaskDefinitionOutput, error) {
	return &ecs.DescribeTaskDefinitionOutput{TaskDefinition: f.taskDef}, nil
}

func (f *fakeECS) StopTask(_ context.Context, in *ecs.StopTaskInput, _ ...func(*ecs.Options)) (*ecs.StopTaskOutput, error) {
	f.stops = append(f.stops, sdk.ToString(in.Cluster)+"/"+sdk.ToString(in.Task)+":"+sdk.ToString(in.Reason))
	for i, t := range f.tasks {
		if strings.HasSuffix(sdk.ToString(t.TaskArn), "/"+sdk.ToString(in.Task)) {
			// ECS reports the task as STOPPED soon after StopTask.
			f.tasks[i].LastStatus = sdk.String("STOPPED")
			f.tasks[i].DesiredStatus = sdk.String("STOPPED")
		}
	}
	return &ecs.StopTaskOutput{Task: &ecstypes.Task{LastStatus: sdk.String("RUNNING")}}, nil
}

func ecsContainer(name, agent string) ecstypes.Container {
	c := ecstypes.Container{Name: sdk.String(name), Image: sdk.String("111111111111.dkr.ecr.us-east-1.amazonaws.com/" + name + ":1"), LastStatus: sdk.String("RUNNING")}
	if agent != "" {
		c.ManagedAgents = []ecstypes.ManagedAgent{{Name: ecstypes.ManagedAgentNameExecuteCommandAgent, LastStatus: sdk.String(agent)}}
	}
	return c
}

// ecsTask makes a RUNNING task of a service in my-cluster, with ECS Exec on.
func ecsTask(id, service string, containers ...ecstypes.Container) ecstypes.Task {
	return ecstypes.Task{
		TaskArn:              sdk.String("arn:aws:ecs:us-east-1:111111111111:task/my-cluster/" + id),
		ClusterArn:           sdk.String("my-cluster"),
		Group:                sdk.String("service:" + service),
		LastStatus:           sdk.String("RUNNING"),
		DesiredStatus:        sdk.String("RUNNING"),
		EnableExecuteCommand: true,
		TaskDefinitionArn:    sdk.String(taskDefARN),
		CreatedAt:            sdk.Time(time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)),
		Containers:           containers,
	}
}

type ecsEnv struct {
	deps   Deps
	ecs    *fakeECS
	runner *run.Fake
	env    map[string]string
	cfg    string // the folder that XDG_CONFIG_HOME names
	picked [][]string
}

// newECSEnv makes one cluster with one service and one task. The task has one container.
func newECSEnv(t *testing.T) *ecsEnv {
	t.Helper()
	e := &ecsEnv{
		ecs: &fakeECS{
			clusters: []string{"my-cluster"},
			services: map[string][]string{"my-cluster": {"web"}},
			tasks:    []ecstypes.Task{ecsTask("t1", "web", ecsContainer("app", "RUNNING"))},
			taskDef: &ecstypes.TaskDefinition{ContainerDefinitions: []ecstypes.ContainerDefinition{{
				Name: sdk.String("app"),
				LogConfiguration: &ecstypes.LogConfiguration{LogDriver: ecstypes.LogDriverAwslogs, Options: map[string]string{
					"awslogs-group": "/ecs/web", "awslogs-stream-prefix": "web",
				}},
			}}},
		},
		runner: &run.Fake{},
		cfg:    t.TempDir(),
	}
	e.env = map[string]string{"XDG_CONFIG_HOME": e.cfg}
	e.deps = Deps{Deps: app.Deps{Runner: e.runner,
		Getenv: func(k string) string { return e.env[k] },
		Now:    func() time.Time { return time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC) },
	},
		AWSConnect: func(context.Context, aws.Target) (*aws.API, error) {
			return &aws.API{STS: okSTS{}, ECS: e.ecs}, nil
		},
	}
	return e
}

// withTerminal makes deps a terminal. Each pick list answers with option pick.
func (e *ecsEnv) withTerminal(pick int) {
	e.deps.Terminal = true
	e.deps.Select = func(_ context.Context, _ string, options []string) (int, error) {
		e.picked = append(e.picked, options)
		return pick, nil
	}
}

func (e *ecsEnv) save(t *testing.T, profile, cluster, service string) {
	t.Helper()
	path, err := aws.ECSContextFile(func(string) string { return e.cfg }, profile)
	if err != nil {
		t.Fatal(err)
	}
	// ECSContextFile reads XDG_CONFIG_HOME through Getenv, so the fake gives it e.cfg.
	if err := aws.SaveECSContext(path, aws.ECSContext{Cluster: cluster, Service: service}); err != nil {
		t.Fatal(err)
	}
}

func awsCalls(r *run.Fake) []run.Cmd {
	var out []run.Cmd
	for _, c := range r.Calls() {
		if c.Name == "aws" {
			out = append(out, c)
		}
	}
	return out
}

func TestECSUseWritesTheContextOfTheProfile(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		args     []string
		env      map[string]string
		wantFile string
		want     aws.ECSContext
	}{
		{"cluster and service, --profile", []string{"--profile", "dev", "ecs", "use", "my-cluster", "web"}, nil, "ecs-dev.json", aws.ECSContext{Cluster: "my-cluster", Service: "web"}},
		{"AWS_PROFILE", []string{"ecs", "use", "my-cluster"}, map[string]string{"AWS_PROFILE": "prod"}, "ecs-prod.json", aws.ECSContext{Cluster: "my-cluster"}},
		{"--profile beats AWS_PROFILE", []string{"--profile", "dev", "ecs", "use", "c"}, map[string]string{"AWS_PROFILE": "prod"}, "ecs-dev.json", aws.ECSContext{Cluster: "c"}},
		{"no profile", []string{"ecs", "use", "my-cluster"}, nil, "ecs-default.json", aws.ECSContext{Cluster: "my-cluster"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newECSEnv(t)
			for k, v := range tt.env {
				e.env[k] = v
			}

			code, _, errOut := runCLI(t, e.deps, append([]string{"aws"}, tt.args...)...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			path := filepath.Join(e.cfg, "cloudkit", tt.wantFile)
			got, err := aws.LoadECSContext(path)
			if err != nil || got != tt.want {
				t.Errorf("%s holds %+v, %v; want %+v", path, got, err, tt.want)
			}
			if entries, _ := os.ReadDir(filepath.Join(e.cfg, "cloudkit")); len(entries) != 1 {
				t.Errorf("the config folder has %d files, want 1", len(entries))
			}
		})
	}
}

func TestECSUseFallsBackToHOME(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	home := t.TempDir()
	e.env = map[string]string{"HOME": home}

	code, _, errOut := runCLI(t, e.deps, "aws", "ecs", "use", "my-cluster")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(home, ".config", "cloudkit", "ecs-default.json")); err != nil {
		t.Errorf("no file under ~/.config/cloudkit: %v", err)
	}
}

func TestECSUsePrintsJSONOnStdoutOnly(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)

	code, out, errOut := runCLI(t, e.deps, "aws", "ecs", "use", "my-cluster", "web", "-o", "json")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	var got map[string]string
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	if got["cluster"] != "my-cluster" || got["service"] != "web" || got["profile"] != "default" {
		t.Errorf("JSON = %v", got)
	}
	if !strings.Contains(errOut, "Saved the context") {
		t.Errorf("stderr = %q, want the progress line", errOut)
	}
}

func TestECSUseNeedsAClusterAndAConfigFolder(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	if code, _, _ := runCLI(t, e.deps, "aws", "ecs", "use"); code != 1 {
		t.Errorf("no cluster: code = %d, want 1", code)
	}
	e.env = nil

	code, _, errOut := runCLI(t, e.deps, "aws", "ecs", "use", "my-cluster")

	if code != 1 || !strings.Contains(errOut, "XDG_CONFIG_HOME or HOME") {
		t.Errorf("no folder: code = %d, stderr = %q", code, errOut)
	}
}

func TestECSLookup(t *testing.T) {
	t.Parallel()
	// Each level has two choices, so only a flag, the environment, the saved
	// context, or a pick list can choose.
	setup := func(t *testing.T) *ecsEnv {
		e := newECSEnv(t)
		e.ecs.clusters = []string{"alpha", "beta"}
		e.ecs.services = map[string][]string{"alpha": {"api", "web"}, "beta": {"api", "web"}}
		return e
	}
	tests := []struct {
		name      string
		args      []string
		env       map[string]string
		saved     [3]string // the saved profile, cluster, and service
		terminal  bool
		pick      int
		want      string // the cluster/service that DescribeServices must get
		wantErr   string
		wantLists int
	}{
		{name: "flags beat everything", args: []string{"-c", "alpha", "-s", "api"}, env: map[string]string{"CK_ECS_CLUSTER": "beta", "CK_ECS_SERVICE": "web"}, saved: [3]string{"default", "beta", "web"}, want: "alpha/api"},
		{name: "long flags", args: []string{"--cluster", "beta", "--service", "web"}, want: "beta/web"},
		{name: "environment beats the saved context", env: map[string]string{"CK_ECS_CLUSTER": "beta", "CK_ECS_SERVICE": "web"}, saved: [3]string{"default", "alpha", "api"}, want: "beta/web"},
		{name: "saved context", saved: [3]string{"default", "alpha", "api"}, want: "alpha/api"},
		{name: "saved context of --profile", args: []string{"--profile", "dev"}, saved: [3]string{"dev", "beta", "api"}, want: "beta/api"},
		{name: "saved context of AWS_PROFILE", env: map[string]string{"AWS_PROFILE": "prod"}, saved: [3]string{"prod", "beta", "api"}, want: "beta/api"},
		{name: "the saved context of another profile is not used", args: []string{"--profile", "dev"}, saved: [3]string{"prod", "beta", "api"}, wantErr: "name the cluster"},
		{name: "a flag for the cluster, the saved service of the same cluster", args: []string{"-c", "alpha"}, saved: [3]string{"default", "alpha", "api"}, want: "alpha/api"},
		{name: "a saved service of another cluster is not used", args: []string{"-c", "beta"}, saved: [3]string{"default", "alpha", "api"}, wantErr: "name the service"},
		{name: "a list for the cluster, then the service", terminal: true, pick: 1, want: "beta/web", wantLists: 2},
		{name: "a list for the service only", args: []string{"-c", "alpha"}, terminal: true, pick: 0, want: "alpha/api", wantLists: 1},
		{name: "no terminal: fail and print the clusters", wantErr: "alpha\n  beta"},
		{name: "no terminal: fail and print the services", args: []string{"-c", "alpha"}, wantErr: "api\n  web"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := setup(t)
			for k, v := range tt.env {
				e.env[k] = v
			}
			if tt.saved != ([3]string{}) {
				e.save(t, tt.saved[0], tt.saved[1], tt.saved[2])
			}
			if tt.terminal {
				e.withTerminal(tt.pick)
			}

			code, _, errOut := runCLI(t, e.deps, append([]string{"aws"}, append(tt.args, "ecs", "describe")...)...)

			if tt.wantErr != "" {
				if code != 1 || !strings.Contains(errOut, tt.wantErr) {
					t.Errorf("code = %d, stderr = %q; want 1 and %q", code, errOut, tt.wantErr)
				}
				if len(e.ecs.described) != 0 {
					t.Errorf("describe ran after a lookup failure: %v", e.ecs.described)
				}
				return
			}
			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			if !slices.Equal(e.ecs.described, []string{tt.want}) {
				t.Errorf("described = %v, want %s", e.ecs.described, tt.want)
			}
			if len(e.picked) != tt.wantLists {
				t.Errorf("lists shown = %d, want %d", len(e.picked), tt.wantLists)
			}
		})
	}
}

func TestECSLookupUsesTheOnlyChoice(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t) // one choice at each level, and no terminal

	code, out, errOut := runCLI(t, e.deps, "aws", "ecs", "describe")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if !slices.Equal(e.ecs.described, []string{"my-cluster/web"}) {
		t.Errorf("described = %v", e.ecs.described)
	}
	if !strings.Contains(errOut, "Using cluster my-cluster") || !strings.Contains(errOut, "Using service web") {
		t.Errorf("stderr = %q, want the choice said", errOut)
	}
	if strings.Contains(out, "Using") {
		t.Errorf("stdout = %q, the notice belongs on stderr", out)
	}
}

func TestECSLookupFailsWhenThereIsNothingToPick(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	e.ecs.clusters = nil

	code, _, errOut := runCLI(t, e.deps, "aws", "ecs", "describe")

	if code != 1 || !strings.Contains(errOut, "no cluster found") {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
}

func TestECSLookupFailsOnABadSavedContext(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	_ = os.MkdirAll(filepath.Join(e.cfg, "cloudkit"), 0o700)
	_ = os.WriteFile(filepath.Join(e.cfg, "cloudkit", "ecs-default.json"), []byte("{oops"), 0o600)

	code, _, errOut := runCLI(t, e.deps, "aws", "ecs", "describe")

	if code != 1 || !strings.Contains(errOut, "ck aws ecs use") {
		t.Errorf("code = %d, stderr = %q; want the fix named", code, errOut)
	}
}

func TestECSFlagsSkipTheSavedContext(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	_ = os.MkdirAll(filepath.Join(e.cfg, "cloudkit"), 0o700)
	_ = os.WriteFile(filepath.Join(e.cfg, "cloudkit", "ecs-default.json"), []byte("{oops"), 0o600)

	code, _, errOut := runCLI(t, e.deps, "aws", "ecs", "describe", "-c", "my-cluster", "-s", "web")

	if code != 0 {
		t.Errorf("a bad saved context broke a command that has its flags: code = %d\n%s", code, errOut)
	}
}

func TestECSClustersAndServices(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	e.ecs.clusters = []string{"zeta", "my-cluster"}
	e.ecs.services = map[string][]string{"my-cluster": {"web", "api"}}

	code, out, errOut := runCLI(t, e.deps, "aws", "ecs", "clusters")
	if code != 0 || out != "CLUSTER\nmy-cluster\nzeta\n" {
		t.Errorf("clusters: code = %d, stdout = %q\n%s", code, out, errOut)
	}

	code, out, errOut = runCLI(t, e.deps, "aws", "ecs", "services", "-c", "my-cluster")
	if code != 0 || out != "SERVICE\napi\nweb\n" {
		t.Errorf("services: code = %d, stdout = %q\n%s", code, out, errOut)
	}

	code, out, _ = runCLI(t, e.deps, "aws", "ecs", "services", "-c", "my-cluster", "-o", "json")
	var names []string
	if err := json.Unmarshal([]byte(out), &names); code != 0 || err != nil || !slices.Equal(names, []string{"api", "web"}) {
		t.Errorf("services -o json: code = %d, stdout = %q, err = %v", code, out, err)
	}
}

func TestECSDescribeShowsTheCountsAndTheTaskDefinition(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)

	code, out, errOut := runCLI(t, e.deps, "aws", "ecs", "describe", "-c", "my-cluster", "-s", "web")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 {
		t.Fatalf("stdout:\n%s", out)
	}
	for _, col := range []string{"SERVICE", "STATUS", "RUNNING", "DESIRED", "TASK DEFINITION"} {
		if !strings.Contains(lines[0], col) {
			t.Errorf("header %q has no %s", lines[0], col)
		}
	}
	if f := strings.Fields(lines[1]); !slices.Equal(f[:5], []string{"web", "ACTIVE", "2", "3", "web:7"}) {
		t.Errorf("row = %q", lines[1])
	}

	_, out, _ = runCLI(t, e.deps, "aws", "ecs", "describe", "-c", "my-cluster", "-s", "web", "-o", "json")
	var got aws.ECSService
	if err := json.Unmarshal([]byte(out), &got); err != nil || got.Running != 2 || got.Desired != 3 || got.Pending != 1 || got.TaskDefinition != "web:7" {
		t.Errorf("JSON = %+v, %v", got, err)
	}
}

func TestECSDescribeOfAnUnknownServiceFails(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)

	code, _, errOut := runCLI(t, e.deps, "aws", "ecs", "describe", "-c", "my-cluster", "-s", "nope")

	if code != 1 || !strings.Contains(errOut, `no service "nope"`) {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
}

func TestECSTasksShowEveryContainer(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	e.ecs.tasks = []ecstypes.Task{
		ecsTask("t1", "web", ecsContainer("app", "RUNNING"), ecsContainer("proxy", "")),
		ecsTask("t2", "other", ecsContainer("app", "RUNNING")),
	}

	code, out, errOut := runCLI(t, e.deps, "aws", "ecs", "tasks", "-c", "my-cluster", "-s", "web")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 {
		t.Fatalf("want a header and 2 container rows (the other service is out):\n%s", out)
	}
	if !strings.Contains(lines[1], "app") || !strings.Contains(lines[1], "RUNNING") || !strings.Contains(lines[1], "1d") ||
		!strings.Contains(lines[2], "proxy") || strings.Contains(lines[2], "t2") {
		t.Errorf("rows:\n%s", out)
	}
	if !slices.Contains(e.ecs.listedIn, "my-cluster/web") {
		t.Errorf("ListTasks calls = %v, want the service filter", e.ecs.listedIn)
	}
}

func TestECSTasksAll(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	stopped := ecsTask("t0", "web", ecsContainer("app", ""))
	stopped.LastStatus, stopped.DesiredStatus = sdk.String("STOPPED"), sdk.String("STOPPED")
	e.ecs.tasks = append(e.ecs.tasks, stopped)

	_, out, _ := runCLI(t, e.deps, "aws", "ecs", "tasks", "-c", "my-cluster", "-s", "web")
	if strings.Contains(out, "t0") {
		t.Errorf("a stopped task shows without --all:\n%s", out)
	}

	code, out, errOut := runCLI(t, e.deps, "aws", "ecs", "tasks", "-c", "my-cluster", "-s", "web", "--all", "-o", "json")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	var got []aws.Task
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	if len(got) != 2 || got[0].ID != "t0" || got[0].Status != "STOPPED" || got[1].Containers[0].ExecAgent != "RUNNING" {
		t.Errorf("tasks = %+v", got)
	}
}

func TestECSTaskShowsOneTask(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	e.ecs.tasks = append(e.ecs.tasks, ecsTask("t2", "web", ecsContainer("app", "RUNNING")))

	code, out, errOut := runCLI(t, e.deps, "aws", "ecs", "task", "-c", "my-cluster", "--task", "t2")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	for _, want := range []string{"t2", "web:7", "Container app", "exec agent RUNNING", "Exec"} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "t1") {
		t.Errorf("stdout shows another task:\n%s", out)
	}
}

func TestECSTaskWithoutTaskPicksFromTheClusterTasks(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		tasks    []ecstypes.Task
		terminal bool
		wantCode int
		wantText string
	}{
		{"the only task", []ecstypes.Task{ecsTask("t1", "web", ecsContainer("app", ""))}, false, 0, "t1"},
		{"a list with a terminal", []ecstypes.Task{ecsTask("t1", "web", ecsContainer("app", "")), ecsTask("t2", "api", ecsContainer("app", ""))}, true, 0, "t2"},
		{"two tasks, no terminal", []ecstypes.Task{ecsTask("t1", "web", ecsContainer("app", "")), ecsTask("t2", "api", ecsContainer("app", ""))}, false, 1, "--task"},
		{"no task", nil, false, 1, "no running task in cluster my-cluster"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newECSEnv(t)
			e.ecs.tasks = tt.tasks
			if tt.terminal {
				e.withTerminal(1)
			}

			code, out, errOut := runCLI(t, e.deps, "aws", "ecs", "task", "-c", "my-cluster")

			if code != tt.wantCode || !strings.Contains(out+errOut, tt.wantText) {
				t.Errorf("code = %d, stdout = %q, stderr = %q; want %d and %q", code, out, errOut, tt.wantCode, tt.wantText)
			}
		})
	}
}

func TestECSTaskOfAnUnknownIDFails(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)

	code, _, errOut := runCLI(t, e.deps, "aws", "ecs", "task", "-c", "my-cluster", "--task", "nope")

	if code != 1 || !strings.Contains(errOut, `no task "nope"`) {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
}

func TestECSExecRunsTheSessionInTheForeground(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want []string // the arguments that follow "aws"
	}{
		{"the default command", []string{"-c", "my-cluster", "-s", "web"},
			[]string{"ecs", "execute-command", "--cluster", "my-cluster", "--task", "t1", "--container", "app", "--interactive", "--command", defaultExecCommand}},
		{"one word after --", []string{"-c", "my-cluster", "-s", "web", "--", "ps aux | head"},
			[]string{"ecs", "execute-command", "--cluster", "my-cluster", "--task", "t1", "--container", "app", "--interactive", "--command", "ps aux | head"}},
		{"words after --, quoted", []string{"-c", "my-cluster", "-s", "web", "--", "ls", "-la", "/my dir"},
			[]string{"ecs", "execute-command", "--cluster", "my-cluster", "--task", "t1", "--container", "app", "--interactive", "--command", "ls -la '/my dir'"}},
		{"--task needs no service", []string{"-c", "my-cluster", "--task", "t1", "--container", "app"},
			[]string{"ecs", "execute-command", "--cluster", "my-cluster", "--task", "t1", "--container", "app", "--interactive", "--command", defaultExecCommand}},
		{"the target flags", []string{"-c", "my-cluster", "-s", "web", "--profile", "dev", "--region", "eu-west-1"},
			[]string{"ecs", "execute-command", "--cluster", "my-cluster", "--task", "t1", "--container", "app", "--interactive", "--command", defaultExecCommand, "--profile", "dev", "--region", "eu-west-1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newECSEnv(t)
			// With two services, a service lookup would need a pick, so --task must skip it.
			e.ecs.services = map[string][]string{"my-cluster": {"web", "api"}}

			code, _, errOut := runCLI(t, e.deps, append([]string{"aws", "ecs", "exec"}, tt.args...)...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			calls := awsCalls(e.runner)
			if len(calls) != 1 {
				t.Fatalf("aws calls = %v, want 1", calls)
			}
			if !slices.Equal(calls[0].Args, tt.want) {
				t.Errorf("args = %q\nwant   %q", calls[0].Args, tt.want)
			}
			if !calls[0].Foreground {
				t.Error("the session does not run in the foreground")
			}
		})
	}
}

func TestECSExecPicksTheTaskAndTheContainer(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	e.ecs.tasks = []ecstypes.Task{
		ecsTask("t1", "web", ecsContainer("app", "RUNNING"), ecsContainer("proxy", "RUNNING")),
		ecsTask("t2", "web", ecsContainer("app", "RUNNING"), ecsContainer("proxy", "RUNNING")),
	}
	e.withTerminal(1)

	code, _, errOut := runCLI(t, e.deps, "aws", "ecs", "exec", "-c", "my-cluster", "-s", "web")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if len(e.picked) != 2 {
		t.Fatalf("lists shown = %v, want one for the task and one for the container", e.picked)
	}
	args := awsCalls(e.runner)[0].Args
	if args[5] != "t2" || args[7] != "proxy" {
		t.Errorf("args = %q, want task t2 and container proxy", args)
	}
}

func TestECSExecWithTwoTasksAndNoTerminalFailsAndPrintsTheChoices(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	e.ecs.tasks = []ecstypes.Task{ecsTask("t1", "web", ecsContainer("app", "RUNNING")), ecsTask("t2", "web", ecsContainer("app", "RUNNING"))}

	code, _, errOut := runCLI(t, e.deps, "aws", "ecs", "exec", "-c", "my-cluster", "-s", "web")

	if code != 1 || !strings.Contains(errOut, "t1 (RUNNING") || !strings.Contains(errOut, "t2 (RUNNING") {
		t.Errorf("code = %d, stderr = %q; want both tasks named", code, errOut)
	}
	if len(awsCalls(e.runner)) != 0 {
		t.Error("aws ran with no task chosen")
	}
}

func TestECSExecWithTwoContainersAndNoTerminalFails(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	e.ecs.tasks = []ecstypes.Task{ecsTask("t1", "web", ecsContainer("app", "RUNNING"), ecsContainer("proxy", "RUNNING"))}

	code, _, errOut := runCLI(t, e.deps, "aws", "ecs", "exec", "-c", "my-cluster", "-s", "web")

	if code != 1 || !strings.Contains(errOut, "app") || !strings.Contains(errOut, "proxy") || !strings.Contains(errOut, "--container") {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
}

// Each check runs before the session starts. A failed check starts no session.
func TestECSExecChecks(t *testing.T) {
	t.Parallel()
	off := ecsTask("t1", "web", ecsContainer("app", "RUNNING"))
	off.EnableExecuteCommand = false
	agentDown := ecsTask("t1", "web", ecsContainer("app", "STOPPED"))
	noAgent := ecsTask("t1", "web", ecsContainer("app", ""))
	tests := []struct {
		name    string
		task    ecstypes.Task
		missing []string
		args    []string
		want    []string
	}{
		{"exec is off", off, nil, nil, []string{
			"ECS Exec is off for task t1",
			"aws ecs update-service --cluster my-cluster --service web --enable-execute-command --force-new-deployment",
		}},
		{"exec is off, with --profile", off, nil, []string{"--profile", "dev"}, []string{
			"--force-new-deployment --profile dev",
		}},
		{"the agent is stopped", agentDown, nil, nil, []string{"exec agent is not running in container app", "STOPPED", "not be running yet", "ssmmessages"}},
		{"the container has no agent", noAgent, nil, nil, []string{"status: none", "ssmmessages"}},
		{"the plugin is missing", ecsTask("t1", "web", ecsContainer("app", "RUNNING")), []string{"session-manager-plugin"}, nil, []string{"session-manager-plugin is not installed", "brew install --cask session-manager-plugin"}},
		{"the aws tool is missing", ecsTask("t1", "web", ecsContainer("app", "RUNNING")), []string{"aws"}, nil, []string{"aws is not installed"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wantECSFailure(t, newECSEnv, tt.task, tt.missing, []string{"aws", "ecs", "exec", "-c", "my-cluster", "-s", "web"}, tt.args, tt.want)
		})
	}
}

func TestECSExecNeverRunsTheFix(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	off := ecsTask("t1", "web", ecsContainer("app", "RUNNING"))
	off.EnableExecuteCommand = false
	e.ecs.tasks = []ecstypes.Task{off}

	runCLI(t, e.deps, "aws", "ecs", "exec", "-c", "my-cluster", "-s", "web", "--yes")

	for _, c := range e.runner.Calls() {
		if strings.Contains(c.String(), "update-service") {
			t.Errorf("Cloud Kit ran %s", c)
		}
	}
}

func TestECSExecUsageErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"a command without --", []string{"-c", "my-cluster", "-s", "web", "ls"}, "after --"},
		{"an unknown container", []string{"-c", "my-cluster", "-s", "web", "--container", "nope"}, `no container "nope"`},
		{"-o json", []string{"-c", "my-cluster", "-s", "web", "-o", "json"}, "no JSON output"},
		{"no running task", []string{"-c", "my-cluster", "-s", "none"}, "no running task in service none"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newECSEnv(t)

			code, _, errOut := runCLI(t, e.deps, append([]string{"aws", "ecs", "exec"}, tt.args...)...)

			if code != 1 || !strings.Contains(errOut, tt.want) {
				t.Errorf("code = %d, stderr = %q; want 1 and %q", code, errOut, tt.want)
			}
			if len(awsCalls(e.runner)) != 0 {
				t.Error("aws ran after a usage error")
			}
		})
	}
}

func TestECSLogs(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{"tail", nil, []string{"logs", "tail", "/ecs/web", "--log-stream-name-prefix", "web/app/t1"}},
		{"follow", []string{"-f"}, []string{"logs", "tail", "/ecs/web", "--log-stream-name-prefix", "web/app/t1", "--follow"}},
		{"long follow flag", []string{"--follow"}, []string{"logs", "tail", "/ecs/web", "--log-stream-name-prefix", "web/app/t1", "--follow"}},
		{"the target flags", []string{"--profile", "dev", "--region", "eu-west-1"}, []string{"logs", "tail", "/ecs/web", "--log-stream-name-prefix", "web/app/t1", "--profile", "dev", "--region", "eu-west-1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newECSEnv(t)

			code, _, errOut := runCLI(t, e.deps, append([]string{"aws", "ecs", "logs", "-c", "my-cluster", "-s", "web"}, tt.args...)...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			calls := awsCalls(e.runner)
			if len(calls) != 1 || !slices.Equal(calls[0].Args, tt.want) || !calls[0].Foreground {
				t.Errorf("calls = %v\nwant args %q in the foreground", calls, tt.want)
			}
		})
	}
}

func TestECSLogsReadsTheLogRegionOfTheContainer(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	e.ecs.taskDef.ContainerDefinitions[0].LogConfiguration.Options["awslogs-region"] = "eu-west-1"

	code, _, errOut := runCLI(t, e.deps, "aws", "ecs", "logs", "-c", "my-cluster", "-s", "web", "--region", "us-east-1")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	args := awsCalls(e.runner)[0].Args
	if got := args[len(args)-2:]; !slices.Equal(got, []string{"--region", "eu-west-1"}) {
		t.Errorf("args = %q, want the awslogs-region", args)
	}
}

func TestECSLogsPicksTheContainerWithAFlag(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	e.ecs.tasks = []ecstypes.Task{ecsTask("t1", "web", ecsContainer("app", ""), ecsContainer("proxy", ""))}
	e.ecs.taskDef.ContainerDefinitions = append(e.ecs.taskDef.ContainerDefinitions, ecstypes.ContainerDefinition{
		Name: sdk.String("proxy"),
		LogConfiguration: &ecstypes.LogConfiguration{LogDriver: ecstypes.LogDriverAwslogs, Options: map[string]string{
			"awslogs-group": "/ecs/proxy", "awslogs-stream-prefix": "px",
		}},
	})

	code, _, errOut := runCLI(t, e.deps, "aws", "ecs", "logs", "-c", "my-cluster", "-s", "web", "--container", "proxy")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if got := awsCalls(e.runner)[0].Args; got[2] != "/ecs/proxy" || got[4] != "px/proxy/t1" {
		t.Errorf("args = %q", got)
	}
}

func TestECSLogsFailsClearly(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		setup func(e *ecsEnv)
		args  []string
		want  string
	}{
		{"a container with no awslogs driver", func(e *ecsEnv) {
			e.ecs.taskDef.ContainerDefinitions[0].LogConfiguration = &ecstypes.LogConfiguration{LogDriver: ecstypes.LogDriverSplunk}
		}, nil, `uses the "splunk" log driver`},
		{"a container with no log configuration", func(e *ecsEnv) { e.ecs.taskDef.ContainerDefinitions[0].LogConfiguration = nil }, nil, "no log configuration"},
		{"no stream prefix", func(e *ecsEnv) {
			delete(e.ecs.taskDef.ContainerDefinitions[0].LogConfiguration.Options, "awslogs-stream-prefix")
		}, nil, "no awslogs-stream-prefix"},
		{"-o json", func(*ecsEnv) {}, []string{"-o", "json"}, "no JSON output"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newECSEnv(t)
			tt.setup(e)

			code, _, errOut := runCLI(t, e.deps, append([]string{"aws", "ecs", "logs", "-c", "my-cluster", "-s", "web"}, tt.args...)...)

			if code != 1 || !strings.Contains(errOut, tt.want) {
				t.Errorf("code = %d, stderr = %q; want 1 and %q", code, errOut, tt.want)
			}
			if len(awsCalls(e.runner)) != 0 {
				t.Error("aws ran after the error")
			}
		})
	}
}

func TestECSStopWithoutATerminalOrYesChangesNothing(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)

	code, _, errOut := runCLI(t, e.deps, "aws", "ecs", "stop", "-c", "my-cluster", "--task", "t1")

	if code != 1 || !strings.Contains(errOut, "--yes") {
		t.Errorf("code = %d, stderr = %q; want 1 and --yes named", code, errOut)
	}
	if len(e.ecs.stops) != 0 {
		t.Errorf("stops = %v, want none", e.ecs.stops)
	}
}

func TestECSStopWithYes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"the default reason", nil, "my-cluster/t1:Stopped via CLI"},
		{"a reason", []string{"--reason", "deploy gone wrong"}, "my-cluster/t1:deploy gone wrong"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newECSEnv(t)

			code, out, errOut := runCLI(t, e.deps, append([]string{"aws", "ecs", "stop", "-c", "my-cluster", "--task", "t1", "--yes"}, tt.args...)...)

			if code != 0 || !slices.Equal(e.ecs.stops, []string{tt.want}) {
				t.Errorf("code = %d, stops = %v, want %s\n%s", code, e.ecs.stops, tt.want, errOut)
			}
			if !strings.Contains(out, "t1") || !strings.Contains(out, "RUNNING") {
				t.Errorf("stdout = %q, want the task and its status", out)
			}
		})
	}
}

func TestECSStopPicksFromTheListWithATerminalAndYes(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	e.ecs.tasks = []ecstypes.Task{ecsTask("t1", "web", ecsContainer("app", "")), ecsTask("t2", "api", ecsContainer("app", ""))}
	e.withTerminal(1)

	code, _, errOut := runCLI(t, e.deps, "aws", "ecs", "stop", "-c", "my-cluster", "--yes")

	if code != 0 || !slices.Equal(e.ecs.stops, []string{"my-cluster/t2:Stopped via CLI"}) {
		t.Errorf("code = %d, stops = %v\n%s", code, e.ecs.stops, errOut)
	}
	if len(e.picked) != 1 || !strings.Contains(e.picked[0][1], "service api") {
		t.Errorf("list = %v, want the service in each label", e.picked)
	}
}

func TestECSStopWaitShowsTheEndState(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)

	code, out, errOut := runCLI(t, e.deps, "aws", "ecs", "stop", "-c", "my-cluster", "--task", "t1", "--yes", "--wait", "-o", "json")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	var got aws.StopResult
	if err := json.Unmarshal([]byte(out), &got); err != nil || got.Status != "STOPPED" || got.ID != "t1" {
		t.Errorf("stdout = %q, %v", out, err)
	}
}

func TestECSStopOfAnUnknownTaskStopsNothing(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)

	code, _, errOut := runCLI(t, e.deps, "aws", "ecs", "stop", "-c", "my-cluster", "--task", "nope", "--yes")

	if code != 1 || !strings.Contains(errOut, `no task "nope"`) || len(e.ecs.stops) != 0 {
		t.Errorf("code = %d, stderr = %q, stops = %v", code, errOut, e.ecs.stops)
	}
}

func TestECSCallsEndAtTheTimeout(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	e.ecs.hang = true

	code, out, errOut := runCLI(t, e.deps, "aws", "ecs", "clusters", "--timeout", "20ms")

	if code != 1 || !strings.Contains(errOut, "timed out after 20ms") || !strings.Contains(errOut, "--timeout") {
		t.Errorf("code = %d, stderr = %q; want the timeout named", code, errOut)
	}
	if out != "" {
		t.Errorf("stdout = %q, want nothing", out)
	}
}

func TestECSJSONGoesOnlyToStdout(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"clusters"}, {"services"}, {"describe"}, {"tasks"}, {"task"},
	} {
		t.Run(args[0], func(t *testing.T) {
			t.Parallel()
			e := newECSEnv(t) // each lookup has one choice: ck takes it and prints a notice on stderr

			code, out, errOut := runCLI(t, e.deps, append(append([]string{"aws", "ecs"}, args...), "-o", "json")...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			var v any
			if err := json.Unmarshal([]byte(out), &v); err != nil {
				t.Errorf("stdout is not only JSON: %v\n%s", err, out)
			}
			if args[0] != "clusters" && !strings.Contains(errOut, "Using") {
				t.Errorf("stderr = %q, want the notice there", errOut)
			}
		})
	}
}

// wantECSFailure runs an ecs command on a task with some tools missing. It
// expects exit code 1, every text of want on stderr, an empty stdout, and no
// call to aws.
func wantECSFailure(t *testing.T, newEnv func(*testing.T) *ecsEnv, task ecstypes.Task, missing, command, args, want []string) {
	t.Helper()
	t.Parallel()
	e := newEnv(t)
	e.ecs.tasks = []ecstypes.Task{task}
	e.runner.Missing = missing
	code, out, errOut := runCLI(t, e.deps, append(append([]string{}, command...), args...)...)

	if code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	for _, w := range want {
		if !strings.Contains(errOut, w) {
			t.Errorf("stderr lacks %q:\n%s", w, errOut)
		}
	}
	if out != "" {
		t.Errorf("stdout = %q, want nothing", out)
	}
	if len(awsCalls(e.runner)) != 0 {
		t.Errorf("aws ran after a failed check: %v", awsCalls(e.runner))
	}
}
