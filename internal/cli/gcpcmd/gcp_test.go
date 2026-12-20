package gcpcmd

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

// route is one fake gcloud answer. It matches a call whose arguments start
// with prefix, and the first route that matches wins.
type route struct {
	prefix string
	res    run.Result
}

type gcpEnv struct {
	deps   Deps
	runner *run.Fake
	picked []string // options of each pick list that ck showed
}

func newGCPEnv(t *testing.T, routes ...route) *gcpEnv {
	t.Helper()
	e := &gcpEnv{runner: &run.Fake{}}
	e.runner.Handle = func(_ context.Context, c run.Cmd) run.Result {
		args := strings.Join(c.Args, " ")
		for _, r := range routes {
			if strings.HasPrefix(args, r.prefix) {
				return r.res
			}
		}
		t.Errorf("no route for: gcloud %s", args)
		return run.Result{Code: 1}
	}
	e.deps = Deps{
		Runner: e.runner,
		Now:    func() time.Time { return time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC) },
	}
	return e
}

// withTerminal makes the deps act as a terminal. The pick list answers with
// the option at index pick.
func (e *gcpEnv) withTerminal(pick int) {
	e.deps.Terminal = true
	e.deps.Select = func(_ context.Context, _ string, options []string) (int, error) {
		e.picked = append(e.picked, options...)
		return pick, nil
	}
}

// calls returns the arguments of each gcloud call so far, as one string each.
func (e *gcpEnv) calls() []string {
	var out []string
	for _, c := range e.runner.Calls() {
		out = append(out, c.Name+" "+strings.Join(c.Args, " "))
	}
	return out
}

func gcloudOut(stdout string) run.Result { return run.Result{Stdout: stdout} }

// wantCallsWithYes runs a gcp command with --yes on a gcloud that answers
// with nothing, and checks the gcloud calls. prefix is the command, args
// are its arguments.
func wantCallsWithYes(t *testing.T, match string, prefix, args, want []string) {
	t.Helper()
	e := newGCPEnv(t, route{match, gcloudOut("")})

	code, _, errOut := runCLI(t, e.deps, append(append(append([]string{}, prefix...), args...), "--yes")...)

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if got := e.calls(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("calls =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// wantNothingWithoutYes runs each action of a command with no terminal and no
// --yes, and checks that it fails, names --yes, and calls nothing.
func wantNothingWithoutYes(t *testing.T, match string, prefix, actions, args []string) {
	t.Helper()
	for _, action := range actions {
		e := newGCPEnv(t, route{match, gcloudOut("")})

		code, _, errOut := runCLI(t, e.deps, append(append(append(append([]string{}, prefix...), action), args...), "--wait")...)

		if code != 1 || !strings.Contains(errOut, "--yes") {
			t.Errorf("%s: code = %d, stderr = %q; want 1 and --yes named", action, code, errOut)
		}
		if got := e.calls(); len(got) != 0 {
			t.Errorf("%s: calls = %q, want none", action, got)
		}
	}
}

// wantNoDeadline runs a gcp command, and fails when a call of gcloud has a
// deadline: only Ctrl+C may stop it.
func wantNoDeadline(t *testing.T, args ...string) {
	t.Helper()
	e := newGCPEnv(t)
	e.runner.Handle = func(ctx context.Context, _ run.Cmd) run.Result {
		if _, ok := ctx.Deadline(); ok {
			t.Error("the call has a deadline, want only Ctrl+C to stop it")
		}
		return run.Result{}
	}

	code, _, errOut := runCLI(t, e.deps, args...)

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
}

// callCase is a row of a table: the arguments of a command, and the gcloud
// calls that it makes.
type callCase struct {
	name string
	args []string
	want []string
}

// row makes a callCase from the calls that it wants, and its arguments.
func row(name string, want []string, args ...string) callCase {
	return callCase{name: name, args: args, want: want}
}
