package aws

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	ecstypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// ecsFake serves canned ECS answers and keeps a log of the requests, so a test
// can check both the result and what the code asked for.
type ecsFake struct {
	running  []string // the ARNs that ListTasks gives for the status RUNNING
	stopped  []string // the ARNs that ListTasks gives for the status STOPPED
	tasks    map[string]ecstypes.Task
	taskDef  *ecstypes.TaskDefinition
	statuses []string // the LastStatus that each DescribeTasks call returns, in order
	listed   []ecstypes.DesiredStatus
	chunks   []int
	stopIn   *ecs.StopTaskInput
}

func (f *ecsFake) ListClusters(context.Context, *ecs.ListClustersInput, ...func(*ecs.Options)) (*ecs.ListClustersOutput, error) {
	return &ecs.ListClustersOutput{ClusterArns: []string{"arn:aws:ecs:us-east-1:111111111111:cluster/zeta", "arn:aws:ecs:us-east-1:111111111111:cluster/alpha"}}, nil
}

func (f *ecsFake) ListServices(context.Context, *ecs.ListServicesInput, ...func(*ecs.Options)) (*ecs.ListServicesOutput, error) {
	return &ecs.ListServicesOutput{ServiceArns: []string{"arn:aws:ecs:us-east-1:111111111111:service/my-cluster/web", "arn:aws:ecs:us-east-1:111111111111:service/my-cluster/api"}}, nil
}

func (f *ecsFake) ListTasks(_ context.Context, in *ecs.ListTasksInput, _ ...func(*ecs.Options)) (*ecs.ListTasksOutput, error) {
	f.listed = append(f.listed, in.DesiredStatus)
	if in.DesiredStatus == ecstypes.DesiredStatusStopped {
		return &ecs.ListTasksOutput{TaskArns: f.stopped}, nil
	}
	return &ecs.ListTasksOutput{TaskArns: f.running}, nil
}

func (f *ecsFake) DescribeServices(context.Context, *ecs.DescribeServicesInput, ...func(*ecs.Options)) (*ecs.DescribeServicesOutput, error) {
	return &ecs.DescribeServicesOutput{}, nil
}

func (f *ecsFake) DescribeTasks(_ context.Context, in *ecs.DescribeTasksInput, _ ...func(*ecs.Options)) (*ecs.DescribeTasksOutput, error) {
	f.chunks = append(f.chunks, len(in.Tasks))
	var out []ecstypes.Task
	for _, arn := range in.Tasks {
		t := f.tasks[arn]
		if len(f.statuses) > 0 {
			t.LastStatus = sdk.String(f.statuses[0])
			if len(f.statuses) > 1 {
				f.statuses = f.statuses[1:]
			}
		}
		out = append(out, t)
	}
	return &ecs.DescribeTasksOutput{Tasks: out}, nil
}

func (f *ecsFake) DescribeTaskDefinition(context.Context, *ecs.DescribeTaskDefinitionInput, ...func(*ecs.Options)) (*ecs.DescribeTaskDefinitionOutput, error) {
	return &ecs.DescribeTaskDefinitionOutput{TaskDefinition: f.taskDef}, nil
}

func (f *ecsFake) StopTask(_ context.Context, in *ecs.StopTaskInput, _ ...func(*ecs.Options)) (*ecs.StopTaskOutput, error) {
	f.stopIn = in
	return &ecs.StopTaskOutput{Task: &ecstypes.Task{LastStatus: sdk.String("RUNNING")}}, nil
}

func taskARN(id string) string {
	return "arn:aws:ecs:us-east-1:111111111111:task/my-cluster/" + id
}

func TestECSContextFile(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		env     map[string]string
		profile string
		want    string
		wantErr string
	}{
		{"XDG_CONFIG_HOME wins", map[string]string{"XDG_CONFIG_HOME": "/xdg", "HOME": "/home/me"}, "dev", "/xdg/cloudkit/ecs-dev.json", ""},
		{"HOME is the fallback", map[string]string{"HOME": "/home/me"}, "dev", "/home/me/.config/cloudkit/ecs-dev.json", ""},
		{"a profile name cannot leave the folder", map[string]string{"HOME": "/h"}, "../x/y", "/h/.config/cloudkit/ecs-..%2Fx%2Fy.json", ""},
		{"USERPROFILE is the fallback on Windows", map[string]string{"USERPROFILE": "/users/me"}, "dev", "/users/me/.config/cloudkit/ecs-dev.json", ""},
		{"no folder", nil, "dev", "", "XDG_CONFIG_HOME or HOME"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := ECSContextFile(func(k string) string { return tt.env[k] }, tt.profile)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if want := filepath.FromSlash(tt.want); err != nil || got != want {
				t.Errorf("got %q, %v; want %q", got, err, want)
			}
		})
	}
}

func TestECSContextRoundTrip(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "cloudkit", "ecs-dev.json")

	empty, err := LoadECSContext(path)
	if err != nil || empty != (ECSContext{}) {
		t.Fatalf("a missing file gave %+v, %v; want an empty context", empty, err)
	}
	if err := SaveECSContext(path, ECSContext{Cluster: "my-cluster", Service: "my-service"}); err != nil {
		t.Fatal(err)
	}
	got, err := LoadECSContext(path)
	if err != nil || got != (ECSContext{Cluster: "my-cluster", Service: "my-service"}) {
		t.Errorf("got %+v, %v", got, err)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("the folder has %d files, want only the context file", len(entries))
	}
	info, _ := os.Stat(path)
	// Windows has no Unix modes: Stat always reports 0666 for a file there.
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestLoadECSContextRejectsBadJSON(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "ecs-dev.json")
	_ = os.WriteFile(path, []byte("{not json"), 0o600)

	_, err := LoadECSContext(path)

	if err == nil || ui.HintOf(err) != "ck aws ecs use <cluster>" {
		t.Errorf("err = %v, want the fix named", err)
	}
}

func TestListClustersSortsByName(t *testing.T) {
	t.Parallel()

	got, err := ListClusters(context.Background(), &ecsFake{})

	if err != nil || !slices.Equal(got, []string{"alpha", "zeta"}) {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestListTasks(t *testing.T) {
	t.Parallel()
	tasks := map[string]ecstypes.Task{
		taskARN("bbb"): {TaskArn: sdk.String(taskARN("bbb")), LastStatus: sdk.String("RUNNING")},
		taskARN("aaa"): {TaskArn: sdk.String(taskARN("aaa")), LastStatus: sdk.String("STOPPED")},
	}
	tests := []struct {
		name       string
		all        bool
		wantListed []ecstypes.DesiredStatus
		wantIDs    []string
	}{
		{"running only", false, []ecstypes.DesiredStatus{ecstypes.DesiredStatusRunning}, []string{"bbb"}},
		{"all adds the stopped tasks, sorted by ID", true, []ecstypes.DesiredStatus{ecstypes.DesiredStatusRunning, ecstypes.DesiredStatusStopped}, []string{"aaa", "bbb"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := &ecsFake{running: []string{taskARN("bbb")}, stopped: []string{taskARN("aaa")}, tasks: tasks}

			got, err := ListTasks(context.Background(), f, "my-cluster", "", tt.all)

			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(f.listed, tt.wantListed) {
				t.Errorf("listed statuses = %v, want %v", f.listed, tt.wantListed)
			}
			var ids []string
			for _, task := range got {
				ids = append(ids, task.ID)
			}
			if !slices.Equal(ids, tt.wantIDs) {
				t.Errorf("IDs = %v, want %v", ids, tt.wantIDs)
			}
		})
	}
}

func TestListTasksDescribesAtMost100TasksPerCall(t *testing.T) {
	t.Parallel()
	f := &ecsFake{tasks: map[string]ecstypes.Task{}}
	for i := range 250 {
		arn := taskARN(fmt.Sprintf("t%03d", i))
		f.running = append(f.running, arn)
		f.tasks[arn] = ecstypes.Task{TaskArn: sdk.String(arn)}
	}

	got, err := ListTasks(context.Background(), f, "my-cluster", "", false)

	if err != nil || len(got) != 250 {
		t.Fatalf("got %d tasks, %v; want 250", len(got), err)
	}
	if !slices.Equal(f.chunks, []int{100, 100, 50}) {
		t.Errorf("DescribeTasks sizes = %v, want [100 100 50]", f.chunks)
	}
}

func TestToTaskReadsTheServiceAndTheExecAgent(t *testing.T) {
	t.Parallel()
	in := ecstypes.Task{
		TaskArn: sdk.String(taskARN("abc")), Group: sdk.String("service:my-service"),
		TaskDefinitionArn: sdk.String("arn:aws:ecs:us-east-1:111111111111:task-definition/web:7"),
		Containers: []ecstypes.Container{{
			Name: sdk.String("app"), LastStatus: sdk.String("RUNNING"), RuntimeId: sdk.String("abc-123"),
			ManagedAgents: []ecstypes.ManagedAgent{{Name: ecstypes.ManagedAgentNameExecuteCommandAgent, LastStatus: sdk.String("RUNNING")}},
		}},
	}

	got := toTask("my-cluster", in)

	if got.ID != "abc" || got.Service != "my-service" || got.TaskDefinition != "web:7" || got.Containers[0].ExecAgent != "RUNNING" || got.Containers[0].RuntimeID != "abc-123" {
		t.Errorf("got %+v", got)
	}
}

func TestCheckExec(t *testing.T) {
	t.Parallel()
	ok := Task{ID: "abc", Cluster: "my-cluster", Service: "my-service", Status: "RUNNING", ExecEnabled: true,
		Containers: []Container{{Name: "app", ExecAgent: "RUNNING"}, {Name: "side", ExecAgent: "STOPPED"}, {Name: "none"}}}
	off := ok
	off.ExecEnabled = false
	standalone := off
	standalone.Service = ""
	pending := ok
	pending.Status = "PENDING"

	tests := []struct {
		name      string
		task      Task
		container string
		target    Target
		want      []string // text that the error must hold, all of it; nil means success
	}{
		{"everything is on", ok, "app", Target{}, nil},
		{"exec is off", off, "app", Target{}, []string{
			"ECS Exec is off for task abc",
			"aws ecs update-service --cluster my-cluster --service my-service --enable-execute-command --force-new-deployment",
		}},
		{"exec is off, with the target flags", off, "app", Target{Profile: "dev", Region: "eu-west-1"}, []string{
			"--force-new-deployment --profile dev --region eu-west-1",
		}},
		{"exec is off for a task with no service", standalone, "app", Target{}, []string{"not part of a service", "run-task --enable-execute-command"}},
		{"the agent is stopped", ok, "side", Target{}, []string{"exec agent is not running in container side", "status: STOPPED", "not be running yet", "ssmmessages"}},
		{"the container has no agent", ok, "none", Target{}, []string{"status: none", "ssmmessages"}},
		{"no such container", ok, "nope", Target{}, []string{`no container "nope"`, "app, side, none"}},
		{"the task is not running", pending, "app", Target{}, []string{"PENDING", "not RUNNING"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := CheckExec(tt.task, tt.container, tt.target)
			if tt.want == nil {
				if err != nil {
					t.Fatalf("err = %v, want none", err)
				}
				return
			}
			if err == nil {
				t.Fatal("no error")
			}
			// The fix for the user is in the hint, not in the message.
			text := err.Error() + "\n" + ui.HintOf(err)
			for _, w := range tt.want {
				if !strings.Contains(text, w) {
					t.Errorf("error %q with hint %q lacks %q", err, ui.HintOf(err), w)
				}
			}
		})
	}
}

func TestContainerLogs(t *testing.T) {
	t.Parallel()
	def := func(c ecstypes.ContainerDefinition) *ecstypes.TaskDefinition {
		c.Name = sdk.String("app")
		return &ecstypes.TaskDefinition{ContainerDefinitions: []ecstypes.ContainerDefinition{c}}
	}
	awslogs := func(opts map[string]string) ecstypes.ContainerDefinition {
		return ecstypes.ContainerDefinition{LogConfiguration: &ecstypes.LogConfiguration{LogDriver: ecstypes.LogDriverAwslogs, Options: opts}}
	}
	tests := []struct {
		name    string
		def     *ecstypes.TaskDefinition
		want    LogSettings
		wantErr string
	}{
		{"awslogs", def(awslogs(map[string]string{"awslogs-group": "/ecs/web", "awslogs-stream-prefix": "web", "awslogs-region": "eu-west-1"})),
			LogSettings{Group: "/ecs/web", StreamPrefix: "web", Region: "eu-west-1"}, ""},
		{"another driver", def(ecstypes.ContainerDefinition{LogConfiguration: &ecstypes.LogConfiguration{LogDriver: ecstypes.LogDriverFluentd}}),
			LogSettings{}, `uses the "fluentd" log driver`},
		{"no log configuration", def(ecstypes.ContainerDefinition{}), LogSettings{}, "no log configuration"},
		{"no group", def(awslogs(map[string]string{"awslogs-stream-prefix": "web"})), LogSettings{}, "no awslogs-group"},
		{"no prefix", def(awslogs(map[string]string{"awslogs-group": "/ecs/web"})), LogSettings{}, "no awslogs-stream-prefix"},
		{"no such container", &ecstypes.TaskDefinition{}, LogSettings{}, `no container "app"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := ContainerLogs(context.Background(), &ecsFake{taskDef: tt.def}, "arn:aws:ecs:us-east-1:111111111111:task-definition/web:7", "app")
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Errorf("got %+v, %v; want %+v", got, err, tt.want)
			}
		})
	}
}

func TestLogStreamPrefixIsTheAwslogsStreamName(t *testing.T) {
	t.Parallel()
	s := LogSettings{StreamPrefix: "web"}

	if got := s.LogStreamPrefix("app", "abc123"); got != "web/app/abc123" {
		t.Errorf("got %q, want web/app/abc123", got)
	}
}

func TestStopTaskSendsTheReasonAndDoesNotWaitByDefault(t *testing.T) {
	t.Parallel()
	f := &ecsFake{}

	res, err := StopTask(context.Background(), f, "my-cluster", "abc", "Stopped via CLI", false, 0)

	if err != nil {
		t.Fatal(err)
	}
	if sdk.ToString(f.stopIn.Reason) != "Stopped via CLI" || sdk.ToString(f.stopIn.Task) != "abc" || sdk.ToString(f.stopIn.Cluster) != "my-cluster" {
		t.Errorf("StopTask input = %+v", f.stopIn)
	}
	if len(f.chunks) != 0 || res.Status != "RUNNING" {
		t.Errorf("DescribeTasks calls = %v, status = %q; want no wait", f.chunks, res.Status)
	}
}

func TestStopTaskWaitEndsWhenTheTaskIsStopped(t *testing.T) {
	t.Parallel()
	f := &ecsFake{tasks: map[string]ecstypes.Task{}, statuses: []string{"STOPPED"}}

	res, err := StopTask(context.Background(), f, "my-cluster", "abc", "r", true, 0)

	if err != nil || res.Status != "STOPPED" {
		t.Errorf("got %+v, %v", res, err)
	}
	if len(f.chunks) != 1 {
		t.Errorf("DescribeTasks calls = %d, want 1", len(f.chunks))
	}
}

func TestStopTaskWaitGivesUpAtTheLimit(t *testing.T) {
	t.Parallel()
	// The waiter sleeps 6 seconds at least between polls. A shorter limit stops
	// it after one poll, so the test stays fast.
	f := &ecsFake{tasks: map[string]ecstypes.Task{}, statuses: []string{"RUNNING"}}

	res, err := StopTask(context.Background(), f, "my-cluster", "abc", "r", true, time.Millisecond)

	if err == nil || !strings.Contains(err.Error(), "wait for task abc to stop") {
		t.Fatalf("err = %v, want a wait error", err)
	}
	if res.Status == "STOPPED" {
		t.Error("the result says STOPPED after a timeout")
	}
}

func TestStopTaskReturnsTheAPIError(t *testing.T) {
	t.Parallel()
	f := &stopFails{}

	_, err := StopTask(context.Background(), f, "my-cluster", "abc", "r", true, 0)

	if !errors.Is(err, errDenied) {
		t.Errorf("err = %v, want the API error wrapped", err)
	}
}

var errDenied = errors.New("access denied")

type stopFails struct{ ecsFake }

func (*stopFails) StopTask(context.Context, *ecs.StopTaskInput, ...func(*ecs.Options)) (*ecs.StopTaskOutput, error) {
	return nil, errDenied
}

func TestSSMTarget(t *testing.T) {
	t.Parallel()
	task := Task{ID: "abc", Cluster: "my-cluster", Containers: []Container{{Name: "app", RuntimeID: "abc-123"}, {Name: "new"}}}
	tests := []struct {
		name      string
		container string
		want      string
		wantErr   string
	}{
		{"a container with a runtime ID", "app", "ecs:my-cluster_abc_abc-123", ""},
		{"a container with no runtime ID", "new", "", "no runtime ID yet"},
		{"an unknown container", "nope", "", `no container "nope"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := SSMTarget(task, tt.container)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("err = %v, want one with %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Errorf("SSMTarget = %q, %v; want %q", got, err, tt.want)
			}
		})
	}
}
