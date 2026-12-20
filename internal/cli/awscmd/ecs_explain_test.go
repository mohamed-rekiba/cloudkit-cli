package awscmd

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestECSExplainStopShowsTheSDKCallAndStopsNothing(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)

	// No --yes and no terminal: explaining asks nothing.
	code, out, errOut := runCLI(t, e.deps, "aws", "ecs", "stop", "-c", "my-cluster", "--task", "t1", "--reason", "deploy", "--explain")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if want := `would stop the task t1 in my-cluster with ecs StopTask, reason "deploy"`; !strings.Contains(errOut, want) {
		t.Errorf("stderr = %q, want %q", errOut, want)
	}
	if out != "" || len(e.ecs.stops) != 0 {
		t.Errorf("stdout = %q, stops = %v, want nothing", out, e.ecs.stops)
	}
}

func TestECSExplainPrintsTheAWSCommandAndStartsNothing(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		forward bool
		args    []string
		want    string
	}{
		{"exec", false, []string{"exec", "--explain", "-c", "my-cluster", "-s", "web", "--", "ls", "/my dir"},
			`aws ecs execute-command --cluster my-cluster --task t1 --container app --interactive --command 'ls '\''/my dir'\'''`},
		{"logs", false, []string{"logs", "--explain", "-c", "my-cluster", "-s", "web", "-f"},
			"aws logs tail /ecs/web --log-stream-name-prefix web/app/t1 --follow"},
		{"port-forward", true, []string{"port-forward", "--explain", "-c", "my-cluster", "-s", "web", "--remote", "8080"},
			`aws ssm start-session --target ecs:my-cluster_t1_t1-3333333333 --document-name AWS-StartPortForwardingSession --parameters '{"localPortNumber":["8080"],"portNumber":["8080"]}'`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newECSEnv(t)
			if tt.forward {
				e = newECSForwardEnv(t)
			}

			code, out, errOut := runCLI(t, e.deps, append([]string{"aws", "ecs"}, tt.args...)...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			if out != tt.want+"\n" {
				t.Errorf("stdout =\n%s\nwant\n%s", out, tt.want)
			}
			if calls := awsCalls(e.runner); len(calls) != 0 {
				t.Errorf("aws calls = %v, want none", calls)
			}
		})
	}
}

func TestECSUseExplainNamesTheFileAndWritesNothing(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)

	code, out, errOut := runCLI(t, e.deps, "aws", "--profile", "dev", "ecs", "use", "my-cluster", "web", "--explain")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	path := filepath.Join(e.cfg, "cloudkit", "ecs-dev.json")
	if want := "would save the cluster my-cluster and the service web to " + path; !strings.Contains(errOut, want) {
		t.Errorf("stderr = %q, want %q", errOut, want)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("stat %s: %v, want no file", path, err)
	}
	if out != "" {
		t.Errorf("stdout = %q, want nothing", out)
	}
}

func TestECSExplainReadsNameTheSDKCallsAndShowNoTable(t *testing.T) {
	t.Parallel()
	tests := []struct {
		args []string
		want string
	}{
		{[]string{"clusters"}, "would list the clusters with ecs ListClusters"},
		{[]string{"services", "-c", "my-cluster"}, "would list the services of my-cluster with ecs ListServices"},
		{[]string{"describe", "-c", "my-cluster", "-s", "web"}, "would describe the service web in my-cluster with ecs DescribeServices"},
		{[]string{"tasks", "-c", "my-cluster", "-s", "web"}, "would list the running tasks of web in my-cluster with ecs ListTasks and DescribeTasks"},
		{[]string{"tasks", "-c", "my-cluster", "-s", "web", "--all"}, "would list the running and stopped tasks of web in my-cluster with ecs ListTasks and DescribeTasks"},
		{[]string{"task", "-c", "my-cluster", "--task", "t1"}, "would describe the task t1 in my-cluster with ecs DescribeTasks"},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			t.Parallel()
			e := newECSEnv(t)

			code, out, errOut := runCLI(t, e.deps, append(append([]string{"aws", "ecs"}, tt.args...), "--explain")...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			if !strings.Contains(errOut, tt.want) {
				t.Errorf("stderr = %q, want %q", errOut, tt.want)
			}
			if out != "" {
				t.Errorf("stdout = %q, want no table", out)
			}
		})
	}
}
