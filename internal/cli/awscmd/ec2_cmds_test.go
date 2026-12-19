package awscmd

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

type ec2Env struct {
	deps    Deps
	ec2     *fakeEC2
	runner  *run.Fake
	targets []aws.Target
	picked  []string // the options of each pick list, in order
}

func newEC2Env(t *testing.T, instances ...ec2types.Instance) *ec2Env {
	t.Helper()
	e := &ec2Env{ec2: &fakeEC2{Instances: instances}, runner: &run.Fake{}}
	e.deps = Deps{Deps: app.Deps{Runner: e.runner,
		Now:   func() time.Time { return time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC) },
		Sleep: func(ctx context.Context, _ time.Duration) error { return ctx.Err() },
	},
		AWSConnect: func(_ context.Context, t aws.Target) (*aws.API, error) {
			e.targets = append(e.targets, t)
			return &aws.API{STS: okSTS{}, EC2: e.ec2}, nil
		},
	}
	return e
}

// withTerminal makes deps a terminal. Each pick list answers with option pick.
func (e *ec2Env) withTerminal(pick int) {
	e.deps.Terminal = true
	e.deps.Select = func(_ context.Context, _ string, options []string) (int, error) {
		e.picked = append(e.picked, options...)
		return pick, nil
	}
}

var (
	web1  = instance("web", "i-0aaaaaaaaaaaaaaa1", "running")
	web2  = instance("web", "i-0aaaaaaaaaaaaaaa2", "running")
	db    = instance("db", "i-0bbbbbbbbbbbbbbb1", "stopped")
	plain = instance("", "i-0ccccccccccccccc1", "running")
)

func TestEC2LsShowsATable(t *testing.T) {
	t.Parallel()
	e := newEC2Env(t, web1, db)

	code, out, errOut := runCLI(t, e.deps, "aws", "ec2", "ls")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 {
		t.Fatalf("want a header and 2 rows:\n%s", out)
	}
	for _, col := range []string{"NAME", "ID", "STATE", "TYPE", "PRIVATE IP", "PUBLIC IP", "ZONE", "AGE"} {
		if !strings.Contains(lines[0], col) {
			t.Errorf("header %q has no %s", lines[0], col)
		}
	}
	if !strings.HasPrefix(lines[1], "db ") || !strings.Contains(lines[2], "i-0aaaaaaaaaaaaaaa1") || !strings.Contains(lines[2], "18d") {
		t.Errorf("rows =\n%s", out)
	}
}

func TestEC2LsFiltersAndJSON(t *testing.T) {
	t.Parallel()
	e := newEC2Env(t, web1, db)

	code, out, errOut := runCLI(t, e.deps, "aws", "ec2", "ls", "--state", "running", "-o", "json", "--profile", "dev", "--region", "eu-west-1")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	var got []aws.Instance
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	if len(got) != 1 || got[0].ID != "i-0aaaaaaaaaaaaaaa1" {
		t.Errorf("instances = %+v, want only the running one", got)
	}
	if e.targets[0] != (aws.Target{Profile: "dev", Region: "eu-west-1"}) {
		t.Errorf("target = %+v, want the flags", e.targets[0])
	}
}

func TestEC2LsWithABadTagFails(t *testing.T) {
	t.Parallel()
	e := newEC2Env(t, web1)

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "ls", "--tag", "nokey")

	if code != 1 || !strings.Contains(errOut, "k=v") {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
}

func TestLookup(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		instances []ec2types.Instance
		ref       string
		terminal  bool
		pick      int
		wantCode  int
		wantStart string
		wantText  string
	}{
		{"an ID", []ec2types.Instance{db}, "i-0bbbbbbbbbbbbbbb1", false, 0, 0, "start i-0bbbbbbbbbbbbbbb1", ""},
		{"one match by name", []ec2types.Instance{db, web1}, "db", false, 0, 0, "start i-0bbbbbbbbbbbbbbb1", ""},
		{"no match", []ec2types.Instance{db}, "nope", false, 0, 1, "", `no instance named "nope"`},
		{"two matches with a terminal", []ec2types.Instance{web1, web2}, "web", true, 1, 0, "start i-0aaaaaaaaaaaaaaa2", ""},
		{"two matches without a terminal", []ec2types.Instance{web1, web2}, "web", false, 0, 1, "", "i-0aaaaaaaaaaaaaaa2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newEC2Env(t, tt.instances...)
			if tt.terminal {
				e.withTerminal(tt.pick)
			}

			code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "start", tt.ref)

			if code != tt.wantCode {
				t.Errorf("code = %d, want %d\n%s", code, tt.wantCode, errOut)
			}
			got := strings.Join(e.ec2.Changes, ";")
			if got != tt.wantStart {
				t.Errorf("changes = %q, want %q", got, tt.wantStart)
			}
			if tt.wantText != "" && !strings.Contains(errOut, tt.wantText) {
				t.Errorf("stderr = %q, want %q", errOut, tt.wantText)
			}
		})
	}
}

func TestEC2StopWithoutATerminalOrYesChangesNothing(t *testing.T) {
	t.Parallel()
	for _, verb := range []string{"stop", "restart"} {
		t.Run(verb, func(t *testing.T) {
			t.Parallel()
			e := newEC2Env(t, web1)

			code, _, errOut := runCLI(t, e.deps, "aws", "ec2", verb, "i-0aaaaaaaaaaaaaaa1")

			if code != 1 || !strings.Contains(errOut, "--yes") {
				t.Errorf("code = %d, stderr = %q; want 1 and --yes named", code, errOut)
			}
			if len(e.ec2.Changes) != 0 {
				t.Errorf("changes = %v, want none", e.ec2.Changes)
			}
		})
	}
}

func TestEC2StopAndRestartWithYes(t *testing.T) {
	t.Parallel()
	tests := map[string]string{"stop": "stop i-0aaaaaaaaaaaaaaa1", "restart": "reboot i-0aaaaaaaaaaaaaaa1"}
	for verb, want := range tests {
		t.Run(verb, func(t *testing.T) {
			t.Parallel()
			e := newEC2Env(t, web1)

			code, out, errOut := runCLI(t, e.deps, "aws", "ec2", verb, "web", "--yes")

			if code != 0 || strings.Join(e.ec2.Changes, ";") != want {
				t.Errorf("code = %d, changes = %v\n%s%s", code, e.ec2.Changes, out, errOut)
			}
		})
	}
}

func TestEC2StartWaitShowsTheEndState(t *testing.T) {
	t.Parallel()
	e := newEC2Env(t, web1)

	code, out, errOut := runCLI(t, e.deps, "aws", "ec2", "start", "web", "--wait")

	if code != 0 || !strings.Contains(out, "running") {
		t.Errorf("code = %d, stdout = %q\n%s", code, out, errOut)
	}
}

func TestEC2SSHRunsSSMWithTheTarget(t *testing.T) {
	t.Parallel()
	e := newEC2Env(t, web1, db)

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "ssh", "web", "--profile", "dev")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	calls := e.runner.Calls()
	if len(calls) != 1 || calls[0].String() != "aws ssm start-session --target i-0aaaaaaaaaaaaaaa1 --profile dev" {
		t.Fatalf("calls = %v", calls)
	}
	if !calls[0].Foreground {
		t.Error("the SSM shell must own the terminal")
	}
}

func TestEC2SSHWithNoArgumentListsTheRunningInstances(t *testing.T) {
	t.Parallel()
	e := newEC2Env(t, web1, db, plain)
	e.withTerminal(1)

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "ssh")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if len(e.picked) != 2 {
		t.Errorf("list = %v, want the 2 running instances", e.picked)
	}
	if got := e.runner.Calls()[0].String(); !strings.Contains(got, "--target i-0ccccccccccccccc1") && !strings.Contains(got, "--target i-0aaaaaaaaaaaaaaa1") {
		t.Errorf("call = %s", got)
	}
}

func TestEC2SSHRunsACommandAfterTheDash(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"words are joined by spaces", []string{"web", "--", "ls", "-la", "/tmp"},
			`aws ssm start-session --target i-0aaaaaaaaaaaaaaa1 --document-name AWS-StartInteractiveCommand --parameters '{"command":["ls -la /tmp"]}'`},
		{"spaces and commas stay in the one value", []string{"web", "--profile", "dev", "--", "echo", "a, b"},
			`aws ssm start-session --target i-0aaaaaaaaaaaaaaa1 --profile dev --document-name AWS-StartInteractiveCommand --parameters '{"command":["echo a, b"]}'`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newEC2Env(t, web1, db)

			code, _, errOut := runCLI(t, e.deps, append([]string{"aws", "ec2", "ssh"}, tt.args...)...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			calls := e.runner.Calls()
			if len(calls) != 1 || calls[0].String() != tt.want {
				t.Fatalf("calls = %v\nwant %s", calls, tt.want)
			}
			if !calls[0].Foreground {
				t.Error("the command must own the terminal")
			}
		})
	}
}

func TestEC2SSHWordsWithoutTheDashFail(t *testing.T) {
	t.Parallel()
	e := newEC2Env(t, web1)

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "ssh", "web", "ls")

	if code == 0 || !strings.Contains(errOut, "after --") {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
	if len(e.runner.Calls()) != 0 {
		t.Errorf("calls = %v, want none", e.runner.Calls())
	}
}

func TestEC2SSHWithNoInstanceAndACommandListsTheInstances(t *testing.T) {
	t.Parallel()
	e := newEC2Env(t, web1, db, plain)
	e.withTerminal(0)

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "ssh", "--", "uptime")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if len(e.picked) != 2 {
		t.Errorf("list = %v, want the 2 running instances", e.picked)
	}
	if got := e.runner.Calls()[0].String(); !strings.Contains(got, `"command":["uptime"]`) {
		t.Errorf("call = %s", got)
	}
}

func TestEC2PortForward(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"to the instance", []string{"--remote", "8080", "--local", "9090"},
			`aws ssm start-session --target i-0aaaaaaaaaaaaaaa1 --document-name AWS-StartPortForwardingSession --parameters '{"localPortNumber":["9090"],"portNumber":["8080"]}'`},
		{"local defaults to remote", []string{"--remote", "5432"},
			`aws ssm start-session --target i-0aaaaaaaaaaaaaaa1 --document-name AWS-StartPortForwardingSession --parameters '{"localPortNumber":["5432"],"portNumber":["5432"]}'`},
		{"to a host through the instance", []string{"--remote", "3306", "--host", "db.example.internal"},
			`aws ssm start-session --target i-0aaaaaaaaaaaaaaa1 --document-name AWS-StartPortForwardingSessionToRemoteHost --parameters '{"host":["db.example.internal"],"localPortNumber":["3306"],"portNumber":["3306"]}'`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newEC2Env(t, web1)
			// The first session ends at once. The loop must start another before Ctrl+C stops it.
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

			code := execute(ctx, withBuffers(e.deps), append([]string{"aws", "ec2", "port-forward", "web"}, tt.args...))

			if code != 0 {
				t.Errorf("code = %d, want 0 after Ctrl+C", code)
			}
			if tries != 2 {
				t.Errorf("tries = %d, want 2: an ended session starts again", tries)
			}
			if got := e.runner.Calls()[0].String(); got != tt.want {
				t.Errorf("call =\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

func TestEC2PortForwardNeedsRemote(t *testing.T) {
	t.Parallel()
	e := newEC2Env(t, web1)

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "port-forward", "web")

	if code != 1 || !strings.Contains(errOut, "remote") {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
}

// hangingEC2 never answers on its own. A call ends only when its context ends.
type hangingEC2 struct{ fakeEC2 }

func (*hangingEC2) DescribeInstances(ctx context.Context, _ *ec2.DescribeInstancesInput, _ ...func(*ec2.Options)) (*ec2.DescribeInstancesOutput, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestACallThatHangsEndsAtTheTimeout(t *testing.T) {
	t.Parallel()
	e := newEC2Env(t)
	e.deps.AWSConnect = func(context.Context, aws.Target) (*aws.API, error) {
		return &aws.API{STS: okSTS{}, EC2: &hangingEC2{}}, nil
	}

	start := time.Now()
	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "ls", "--timeout", "50ms")

	if code != 1 || !strings.Contains(errOut, "timed out after 50ms") {
		t.Errorf("code = %d, stderr = %q; want 1 and a clear timeout", code, errOut)
	}
	if time.Since(start) > 5*time.Second {
		t.Errorf("the call took %v, want it to end at the timeout", time.Since(start))
	}
}

func withBuffers(d Deps) Deps {
	var sb strings.Builder
	d.Stdout, d.Stderr, d.Stdin = &sb, &sb, strings.NewReader("")
	return d
}
