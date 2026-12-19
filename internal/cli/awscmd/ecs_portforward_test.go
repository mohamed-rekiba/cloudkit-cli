package awscmd

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	ecstypes "github.com/aws/aws-sdk-go-v2/service/ecs/types"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

// newECSForwardEnv makes an ECS env with a started container. Sleep returns at
// once, so the loop does not wait between sessions.
func newECSForwardEnv(t *testing.T) *ecsEnv {
	t.Helper()
	e := newECSEnv(t)
	c := ecsContainer("app", "RUNNING")
	c.RuntimeId = sdk.String("t1-3333333333")
	e.ecs.tasks = []ecstypes.Task{ecsTask("t1", "web", c)}
	e.deps.Sleep = func(ctx context.Context, _ time.Duration) error { return ctx.Err() }
	return e
}

func TestECSPortForward(t *testing.T) {
	t.Parallel()
	const target = "ecs:my-cluster_t1_t1-3333333333"
	tests := []struct {
		name string
		args []string
		want []string // the arguments that follow "aws"
	}{
		{"local defaults to remote", []string{"--remote", "8080"},
			[]string{"ssm", "start-session", "--target", target, "--document-name", "AWS-StartPortForwardingSession", "--parameters", `{"localPortNumber":["8080"],"portNumber":["8080"]}`}},
		{"local and remote differ", []string{"--remote", "5432", "--local", "15432"},
			[]string{"ssm", "start-session", "--target", target, "--document-name", "AWS-StartPortForwardingSession", "--parameters", `{"localPortNumber":["15432"],"portNumber":["5432"]}`}},
		{"the target flags", []string{"--remote", "80", "--profile", "dev", "--region", "eu-west-1"},
			[]string{"ssm", "start-session", "--target", target, "--document-name", "AWS-StartPortForwardingSession", "--parameters", `{"localPortNumber":["80"],"portNumber":["80"]}`, "--profile", "dev", "--region", "eu-west-1"}},
		{"--task needs no service", []string{"-c", "my-cluster", "--task", "t1", "--container", "app", "--remote", "80"},
			[]string{"ssm", "start-session", "--target", target, "--document-name", "AWS-StartPortForwardingSession", "--parameters", `{"localPortNumber":["80"],"portNumber":["80"]}`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newECSForwardEnv(t)
			// With two services, a service lookup would need a pick, so --task must skip it.
			e.ecs.services = map[string][]string{"my-cluster": {"web", "api"}}
			ctx, cancel := context.WithCancel(context.Background())
			tries := 0
			e.runner.Handle = func(context.Context, run.Cmd) run.Result {
				tries++
				if tries == 2 {
					cancel()
					return run.Result{Err: context.Canceled}
				}
				return run.Result{}
			}
			args := append([]string{"aws", "ecs", "port-forward"}, tt.args...)
			if !slices.Contains(tt.args, "-c") {
				args = append(args, "-c", "my-cluster", "-s", "web")
			}

			code := execute(ctx, withBuffers(e.deps), args)

			if code != 0 {
				t.Errorf("code = %d, want 0 after Ctrl+C", code)
			}
			if tries != 2 {
				t.Errorf("tries = %d, want 2: an ended session starts again", tries)
			}
			calls := awsCalls(e.runner)
			if len(calls) == 0 || !slices.Equal(calls[0].Args, tt.want) {
				t.Errorf("calls = %v\nwant args %q", calls, tt.want)
			}
		})
	}
}

func TestECSPortForwardCtrlCPrintsClosedAndExitsZero(t *testing.T) {
	t.Parallel()
	e := newECSForwardEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	e.runner.Handle = func(context.Context, run.Cmd) run.Result {
		cancel()
		return run.Result{Err: context.Canceled}
	}
	deps := withBuffers(e.deps)

	code := execute(ctx, deps, []string{"aws", "ecs", "port-forward", "-c", "my-cluster", "-s", "web", "--remote", "80"})

	if code != 0 {
		t.Fatalf("code = %d, want 0", code)
	}
	errOut := deps.Stderr.(*strings.Builder).String()
	for _, w := range []string{"Forwarding localhost:80 -> t1/app:80", "Port forward closed."} {
		if !strings.Contains(errOut, w) {
			t.Errorf("stderr lacks %q:\n%s", w, errOut)
		}
	}
}

func TestECSPortForwardStopsAfterFiveFailedTries(t *testing.T) {
	t.Parallel()
	e := newECSForwardEnv(t)
	tries := 0
	e.runner.Handle = func(context.Context, run.Cmd) run.Result {
		tries++
		return run.Result{Err: errors.New("session failed")}
	}

	code, _, errOut := runCLI(t, e.deps, "aws", "ecs", "port-forward", "-c", "my-cluster", "-s", "web", "--remote", "80")

	if code == 0 {
		t.Errorf("code = 0, want a failure\n%s", errOut)
	}
	if tries != 5 {
		t.Errorf("tries = %d, want 5", tries)
	}
}

func TestECSPortForwardFailures(t *testing.T) {
	t.Parallel()
	started := ecsContainer("app", "RUNNING")
	started.RuntimeId = sdk.String("t1-3333333333")
	off := ecsTask("t1", "web", started)
	off.EnableExecuteCommand = false
	agentDown := ecsContainer("app", "STOPPED")
	agentDown.RuntimeId = sdk.String("t1-3333333333")
	notStarted := ecsContainer("app", "")
	notStarted.LastStatus = sdk.String("PENDING")
	tests := []struct {
		name    string
		task    ecstypes.Task
		missing []string
		args    []string
		want    []string
	}{
		{"no runtime ID yet", ecsTask("t1", "web", notStarted), nil, []string{"--remote", "80"},
			[]string{"container app of task t1 has no runtime ID yet", "has not started"}},
		{"exec is off", off, nil, []string{"--remote", "80"},
			[]string{"ECS Exec is off for task t1", "aws ecs update-service --cluster my-cluster --service web --enable-execute-command --force-new-deployment"}},
		{"exec is off, with --profile", off, nil, []string{"--remote", "80", "--profile", "dev"},
			[]string{"--force-new-deployment --profile dev"}},
		{"the agent is stopped", ecsTask("t1", "web", agentDown), nil, []string{"--remote", "80"},
			[]string{"exec agent is not running in container app", "ssmmessages"}},
		{"the plugin is missing", ecsTask("t1", "web", started), []string{"session-manager-plugin"}, []string{"--remote", "80"},
			[]string{"session-manager-plugin is not installed"}},
		{"the aws tool is missing", ecsTask("t1", "web", started), []string{"aws"}, []string{"--remote", "80"},
			[]string{"aws is not installed"}},
		{"no --remote", ecsTask("t1", "web", started), nil, nil, []string{"--remote needs a port from 1 to 65535"}},
		{"a bad --local", ecsTask("t1", "web", started), nil, []string{"--remote", "80", "--local", "70000"}, []string{"--local needs a port from 1 to 65535"}},
		{"an unknown container", ecsTask("t1", "web", started), nil, []string{"--remote", "80", "--container", "nope"}, []string{`has no container "nope"`}},
		{"-o json", ecsTask("t1", "web", started), nil, []string{"--remote", "80", "-o", "json"}, []string{"ecs port-forward has no JSON output"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wantECSFailure(t, newECSForwardEnv, tt.task, tt.missing, []string{"aws", "ecs", "port-forward", "-c", "my-cluster", "-s", "web"}, tt.args, tt.want)
		})
	}
}

func TestECSPortForwardShowsALiveLineAndClearsItOnCtrlC(t *testing.T) {
	t.Parallel()
	e := newECSForwardEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	e.runner.Handle = func(_ context.Context, c run.Cmd) run.Result {
		_, _ = c.Stderr.Write([]byte("Waiting for connections...\n"))
		cancel()
		return run.Result{Err: context.Canceled}
	}
	deps := withBuffers(e.deps)
	deps.Progress = true

	code := execute(ctx, deps, []string{"aws", "ecs", "port-forward", "-c", "my-cluster", "-s", "web", "--remote", "80"})

	if code != 0 {
		t.Fatalf("code = %d, want 0", code)
	}
	errOut := deps.Stderr.(*strings.Builder).String()
	const erase = "\r\x1b[K"
	for _, w := range []string{
		erase + "◐ AWS  ",
		"  connecting  :80 → t1/app:80",
		erase + "Waiting for connections...\n",
	} {
		if !strings.Contains(errOut, w) {
			t.Errorf("stderr lacks %q:\n%q", w, errOut)
		}
	}
	last := errOut[strings.LastIndex(errOut, erase)+len(erase):]
	if !strings.HasPrefix(last, "■ AWS  ") || !strings.Contains(last, "  closed after ") || !strings.HasSuffix(last, "\n") {
		t.Errorf("last line = %q, want the stop line: ■ AWS  <name>  closed after <time>", last)
	}
	if strings.Contains(errOut, "Port forward closed.") {
		t.Errorf("the closing message repeats the stop line:\n%q", errOut)
	}
}
