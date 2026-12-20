package app_test

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/session"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/shellinit"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

var testTool = app.PassThrough{
	Cloud:       session.AWS,
	Tool:        run.AWS,
	SessionHint: "ck aws session",
	Vars: func(s session.Session) []shellinit.Var {
		return []shellinit.Var{{Name: "AWS_PROFILE", Value: s.Name}, {Name: "AWS_REGION", Value: s.Region}}
	},
	Complete: func(words []string) run.Cmd {
		line, point := app.CompleteLine("aws", words)
		return run.Cmd{Name: "aws_completer", Env: []string{"COMP_LINE=" + line, "COMP_POINT=" + point}}
	},
}

type rig struct {
	f    *app.Factory
	root *cobra.Command
	r    *run.Fake
	out  bytes.Buffer
	env  map[string]string
}

// newRig builds a tree with one cloud command, "aws", that has its own
// command "ec2" and the pass-through.
func newRig(t *testing.T, env map[string]string) *rig {
	t.Helper()
	g := &rig{r: &run.Fake{}, env: env}
	if g.env == nil {
		g.env = map[string]string{}
	}
	g.env["XDG_STATE_HOME"] = t.TempDir()
	g.f = app.New(app.Deps{Runner: g.r, Stdout: &g.out, Stderr: &g.out, Getenv: func(k string) string { return g.env[k] }})
	g.root = &cobra.Command{Use: "ck", SilenceErrors: true, SilenceUsage: true}
	g.f.BindFlags(g.root)
	awsCmd := &cobra.Command{Use: "aws"}
	awsCmd.AddCommand(&cobra.Command{Use: "ec2", RunE: func(*cobra.Command, []string) error { return run.Need(g.r, run.AWS) }})
	g.f.PassThrough.Add(awsCmd, testTool)
	g.root.AddCommand(awsCmd)
	return g
}

func (g *rig) run(args ...string) error {
	g.root.SetArgs(args)
	g.root.SetOut(&g.out)
	g.root.SetErr(&g.out)
	return g.root.ExecuteContext(context.Background())
}

func (g *rig) save(t *testing.T, s session.Session) {
	t.Helper()
	g.env["CK_SHELL_PID"], g.env["CK_SHELL"] = "4242", "zsh"
	if _, err := g.f.Sessions.Store().Save(t.Context(), s, nil); err != nil {
		t.Fatal(err)
	}
}

func envOf(c run.Cmd) string { return strings.Join(c.Env, " ") }

func TestPassThroughRunsTheToolWithTheSession(t *testing.T) {
	t.Parallel()
	g := newRig(t, nil)
	g.save(t, session.Session{Cloud: session.AWS, Name: "my-profile", Region: "us-east-1"})

	if err := g.run("aws", "s3", "ls", "--recursive", "--region", "eu-west-1"); err != nil {
		t.Fatal(err)
	}

	calls := g.r.Calls()
	if len(calls) != 1 || calls[0].Name != "aws" {
		t.Fatalf("calls = %v, want one call of aws", calls)
	}
	if want := []string{"s3", "ls", "--recursive", "--region", "eu-west-1"}; !slices.Equal(calls[0].Args, want) {
		t.Errorf("args = %q, want %q", calls[0].Args, want)
	}
	if got := envOf(calls[0]); got != "AWS_PROFILE=my-profile AWS_REGION=us-east-1" {
		t.Errorf("env = %q, want the variables of the session", got)
	}
}

func TestPassThroughKeepsTheExitCodeOfTheTool(t *testing.T) {
	t.Parallel()
	g := newRig(t, nil)
	g.r.Handle = func(context.Context, run.Cmd) run.Result { return run.Result{Code: 3} }

	err := g.run("aws", "s3", "ls")

	if got := run.ExitCode(err); got != 3 {
		t.Errorf("exit code = %d, want 3 (err %v)", got, err)
	}
}

func TestACommandOfCkWinsOverThePassThrough(t *testing.T) {
	t.Parallel()
	g := newRig(t, nil)

	if err := g.run("aws", "ec2"); err != nil {
		t.Fatal(err)
	}

	if calls := g.r.Calls(); len(calls) != 0 {
		t.Errorf("calls = %v, want none: ec2 is a command of ck", calls)
	}
}

func TestPassThroughNeedsTheTool(t *testing.T) {
	t.Parallel()
	g := newRig(t, nil)
	g.r.Missing = []string{"aws"}

	err := g.run("aws", "s3", "ls")

	if err == nil || !strings.Contains(err.Error(), "aws is not installed") || !strings.Contains(err.Error(), "Install AWS CLI") {
		t.Errorf("err = %v, want the missing tool with its hint", err)
	}
	if len(g.r.Calls()) != 0 {
		t.Errorf("calls = %v, want none", g.r.Calls())
	}
}

func TestExecRunsAnyProgramWithTheSession(t *testing.T) {
	t.Parallel()
	g := newRig(t, nil)
	g.save(t, session.Session{Cloud: session.AWS, Name: "my-profile", Region: "us-east-1"})
	g.r.Handle = func(_ context.Context, c run.Cmd) run.Result {
		if c.Name == "terraform" {
			return run.Result{Code: 2}
		}
		return run.Result{}
	}

	err := g.run("aws", "exec", "--", "terraform", "plan", "-out=x")

	calls := g.r.Calls()
	if len(calls) != 1 || calls[0].Name != "terraform" || !slices.Equal(calls[0].Args, []string{"plan", "-out=x"}) {
		t.Fatalf("calls = %v, want terraform plan -out=x", calls)
	}
	if got := envOf(calls[0]); got != "AWS_PROFILE=my-profile AWS_REGION=us-east-1" {
		t.Errorf("env = %q", got)
	}
	if run.ExitCode(err) != 2 {
		t.Errorf("exit code = %d, want 2", run.ExitCode(err))
	}
}

func TestExecFailures(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		args    []string
		missing []string
		want    string
	}{
		{"no dash", []string{"aws", "exec", "env"}, nil, "put the program after --"},
		{"no program", []string{"aws", "exec", "--"}, nil, "put the program after --"},
		{"missing program", []string{"aws", "exec", "--", "nope"}, []string{"nope"}, "nope is not installed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			g := newRig(t, nil)
			g.r.Missing = tt.missing

			err := g.run(tt.args...)

			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want %q", err, tt.want)
			}
			if len(g.r.Calls()) != 0 {
				t.Errorf("calls = %v, want none", g.r.Calls())
			}
		})
	}
}

func TestNoSessionStopsBeforeTheCall(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		env   map[string]string
		saved bool // the session file holds a profile
		want  bool // the answer of HasSession
	}{
		{"hook, no session", map[string]string{"CK_SHELL_PID": "4242", "CK_SHELL": "zsh"}, false, true},
		{"hook, inherited profile variable", map[string]string{"CK_SHELL_PID": "4242", "CK_SHELL": "zsh", "AWS_PROFILE": "my-profile"}, false, true},
		{"hook, inherited key variable", map[string]string{"CK_SHELL_PID": "4242", "CK_SHELL": "zsh", "AWS_ACCESS_KEY_ID": "AKIAEXAMPLE"}, false, true},
		{"hook, session file", map[string]string{"CK_SHELL_PID": "4242", "CK_SHELL": "zsh"}, true, false},
		{"no hook", map[string]string{}, false, false},
		{"no hook, profile variable", map[string]string{"AWS_PROFILE": "my-profile"}, false, false},
	}
	for _, tt := range tests {
		for _, args := range [][]string{{"aws", "s3", "ls"}, {"aws", "exec", "--", "env"}} {
			t.Run(tt.name+" "+args[1], func(t *testing.T) {
				t.Parallel()
				g := newRig(t, maps(tt.env))
				if tt.saved {
					g.save(t, session.Session{Cloud: session.AWS, Name: "my-profile"})
				}

				err := g.run(args...)

				if tt.want {
					if err == nil || err.Error() != app.NoSessionText || ui.HintOf(err) != "ck aws session" {
						t.Fatalf("err = %v (hint %q), want the stop with the hint", err, ui.HintOf(err))
					}
					if len(g.r.Calls()) != 0 {
						t.Errorf("calls = %v, want none", g.r.Calls())
					}
				} else if err != nil {
					t.Errorf("err = %v, want none", err)
				}
			})
		}
	}
}

func maps(m map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

func TestCompletion(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		handle     func(context.Context, run.Cmd) run.Result
		wantPrefix string
		wantCall   bool // aws_completer runs once, with the typed line
	}{
		{
			name: "asks the completer of the tool",
			handle: func(_ context.Context, c run.Cmd) run.Result {
				if c.Name != "aws_completer" {
					return run.Result{Code: 1}
				}
				return run.Result{Stdout: "ls\nmb \n\n"}
			},
			wantPrefix: "ls\nmb\n:4\n", wantCall: true,
		},
		{
			name:       "a failure gives no values",
			handle:     func(context.Context, run.Cmd) run.Result { return run.Result{Code: 1} },
			wantPrefix: ":4\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			g := newRig(t, nil)
			g.r.Handle = tt.handle

			g.root.SetArgs([]string{"__complete", "aws", "s3", ""})
			g.root.SetOut(&g.out)
			if err := g.root.ExecuteContext(t.Context()); err != nil {
				t.Fatal(err)
			}

			if got := g.out.String(); !strings.HasPrefix(got, tt.wantPrefix) {
				t.Errorf("output = %q, want it to start with %q", got, tt.wantPrefix)
			}
			if tt.wantCall {
				calls := g.r.Calls()
				if len(calls) != 1 || !slices.Contains(calls[0].Env, "COMP_LINE=aws s3 ") || !slices.Contains(calls[0].Env, "COMP_POINT=7") {
					t.Fatalf("calls = %v, want one call of aws_completer with the line", calls)
				}
			}
		})
	}
}

func TestSessionFileIsTheSource(t *testing.T) {
	t.Parallel()
	g := newRig(t, nil)
	g.env["AWS_PROFILE"] = "old-profile"
	g.save(t, session.Session{Cloud: session.AWS, Name: "new-profile"})

	if err := g.run("aws", "sts", "get-caller-identity"); err != nil {
		t.Fatal(err)
	}

	if got := envOf(g.r.Calls()[0]); got != "AWS_PROFILE=new-profile" {
		t.Errorf("env = %q, want the profile of the session file, and no empty region", got)
	}
}

func TestExplainBeforeThePassThroughPrintsTheToolCommand(t *testing.T) {
	t.Parallel()
	tests := []struct {
		args []string
		want string
	}{
		{[]string{"--explain", "aws", "s3", "ls", "s3://my bucket"}, "aws s3 ls 's3://my bucket'\n"},
		{[]string{"--explain", "aws", "exec", "--", "terraform", "plan"}, "terraform plan\n"},
	}
	for _, tt := range tests {
		t.Run(tt.args[2], func(t *testing.T) {
			t.Parallel()
			g := newRig(t, nil)
			g.save(t, session.Session{Cloud: session.AWS, Name: "my-profile", Region: "us-east-1"})

			if err := g.run(tt.args...); err != nil {
				t.Fatal(err)
			}

			if calls := g.r.Calls(); len(calls) != 0 {
				t.Errorf("calls = %v, want none", calls)
			}
			if g.out.String() != tt.want {
				t.Errorf("out = %q, want %q", g.out.String(), tt.want)
			}
		})
	}
}

func TestExplainAfterThePassThroughGoesToTheTool(t *testing.T) {
	t.Parallel()
	g := newRig(t, nil)

	if err := g.run("aws", "s3", "ls", "--explain"); err != nil {
		t.Fatal(err)
	}

	calls := g.r.Calls()
	if len(calls) != 1 || !slices.Equal(calls[0].Args, []string{"s3", "ls", "--explain"}) {
		t.Errorf("calls = %v, want aws with the word as typed", calls)
	}
}

func TestExplainOfThePassThroughNeedsNoSession(t *testing.T) {
	t.Parallel()
	g := newRig(t, map[string]string{"CK_SHELL_PID": "4242", "CK_SHELL": "zsh"})

	if err := g.run("--explain", "aws", "s3", "ls"); err != nil {
		t.Fatal(err)
	}

	if g.out.String() != "aws s3 ls\n" {
		t.Errorf("out = %q, want the command", g.out.String())
	}
}
