package awscmd

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

func TestPassThroughRunsAWSWithTheVariablesOfTheSession(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	e.env["AWS_PROFILE"], e.env["AWS_REGION"] = "my-profile", "us-east-1"
	e.runner.Handle = func(context.Context, run.Cmd) run.Result { return run.Result{Code: 4} }

	code, _, _ := runCLI(t, e.deps, "aws", "s3", "ls", "--recursive")

	calls := e.runner.Calls()
	if len(calls) != 1 || calls[0].Name != "aws" || !slices.Equal(calls[0].Args, []string{"s3", "ls", "--recursive"}) {
		t.Fatalf("calls = %v, want aws s3 ls --recursive", calls)
	}
	if got := strings.Join(calls[0].Env, " "); !strings.Contains(got, "AWS_PROFILE=my-profile") || !strings.Contains(got, "AWS_REGION=us-east-1") {
		t.Errorf("env = %q, want the profile and the region of the session", got)
	}
	if code != 4 {
		t.Errorf("code = %d, want the exit code of aws", code)
	}
}

func TestACommandOfCkWinsOverAWS(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)

	code, out, _ := runCLI(t, e.deps, "aws", "ecs", "clusters")

	if code != 0 || !strings.Contains(out, "my-cluster") || len(e.runner.Calls()) != 0 {
		t.Errorf("code = %d, stdout = %q, calls = %v; want the command of ck and no call of aws", code, out, e.runner.Calls())
	}
}

func TestExecRunsAProgramWithTheAWSSession(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	e.env["AWS_PROFILE"] = "my-profile"

	code, _, errOut := runCLI(t, e.deps, "aws", "exec", "--", "terraform", "plan")

	calls := e.runner.Calls()
	if code != 0 || len(calls) != 1 || calls[0].Name != "terraform" || !slices.Contains(calls[0].Env, "AWS_PROFILE=my-profile") {
		t.Errorf("code = %d, calls = %v, stderr = %q; want terraform with the profile", code, calls, errOut)
	}
}

func TestPassThroughWithoutAWSNamesTheInstall(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	e.runner.Missing = []string{"aws"}

	code, _, errOut := runCLI(t, e.deps, "aws", "s3", "ls")

	if code != 1 || !strings.Contains(errOut, "aws is not installed") || !strings.Contains(errOut, "Install AWS CLI") {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
}

func TestCompletionOfAPassThroughCommandAsksAWSCompleter(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	e.runner.Handle = func(_ context.Context, c run.Cmd) run.Result {
		if c.Name == "aws_completer" && slices.Contains(c.Env, "COMP_LINE=aws s3 l") {
			return run.Result{Stdout: "ls\n"}
		}
		return run.Result{Code: 1}
	}

	got, _, _ := complete(t, e.deps, "aws", "s3", "l")

	assertValues(t, got, "ls")
}
