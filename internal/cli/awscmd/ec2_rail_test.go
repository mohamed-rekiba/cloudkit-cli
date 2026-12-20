package awscmd

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app/apptest"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

func TestEC2LsDrawsAShortRailAndTheTable(t *testing.T) {
	t.Parallel()
	for _, cols := range []int{60, 100, 120} {
		t.Run(fmt.Sprintf("%d columns", cols), func(t *testing.T) {
			t.Parallel()
			e := newEC2Env(t, web1, db)
			e.deps.Getenv = func(k string) string {
				return map[string]string{"AWS_PROFILE": "my-profile", "AWS_REGION": "us-east-1"}[k]
			}

			code, out, errOut := runCLI(t, railDeps(e.deps, cols), "aws", "ec2", "ls")

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			plain := escapeCodes.ReplaceAllString(errOut, "")
			for _, w := range []string{"AWS  ec2 ls", "✔ Found 2 instances · my-profile · us-east-1", "╰"} {
				if !strings.Contains(plain, w) {
					t.Errorf("width %d: stderr lacks %q:\n%s", cols, w, plain)
				}
			}
			if !strings.HasPrefix(plain, "╭") {
				t.Errorf("width %d: the rail does not open:\n%s", cols, plain)
			}
			apptest.CheckRailWidth(t, cols, plain)
			if stdout := escapeCodes.ReplaceAllString(out, ""); !strings.Contains(stdout, "NAME") || strings.Contains(stdout, "╭") {
				t.Errorf("width %d: stdout:\n%s", cols, stdout)
			}
		})
	}
}

func TestEC2LsWithNoMatchSaysSoAndPrintsNoTable(t *testing.T) {
	t.Parallel()
	e := newEC2Env(t, web1)

	code, out, errOut := runCLI(t, railDeps(e.deps, 100), "aws", "ec2", "ls", "--state", "stopped")

	plain := escapeCodes.ReplaceAllString(errOut, "")
	if code != 0 || !strings.Contains(plain, "▲ No instance") || !strings.Contains(plain, "has the state stopped") || !strings.Contains(plain, "ck aws ec2 ls") {
		t.Errorf("code = %d, stderr:\n%s", code, plain)
	}
	if out != "" {
		t.Errorf("stdout = %q, want no table in a terminal", out)
	}
}

func TestEC2StopDrawsTheLookupTheQuestionAndTheResult(t *testing.T) {
	t.Parallel()
	for _, cols := range []int{60, 100, 120} {
		t.Run(fmt.Sprintf("%d columns", cols), func(t *testing.T) {
			t.Parallel()
			e := newEC2Env(t, web1)

			code, out, errOut := runCLI(t, railDeps(e.deps, cols), "aws", "ec2", "stop", "web", "--yes")

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			plain := escapeCodes.ReplaceAllString(errOut, "")
			for _, w := range []string{"AWS  ec2 stop  web", "✔ Found web", "(--yes)", "✔ Asked AWS to stop web", "╰"} {
				if !strings.Contains(plain, w) {
					t.Errorf("width %d: lacks %q:\n%s", cols, w, plain)
				}
			}
			apptest.CheckRailWidth(t, cols, plain)
			if !strings.Contains(out, "PREVIOUS") {
				t.Errorf("width %d: stdout = %q, want the table", cols, out)
			}
		})
	}
}

func TestEC2StopAnswerNoEndsTheRailWithAWarning(t *testing.T) {
	t.Parallel()
	e := newEC2Env(t, web1)
	e.deps.Terminal = true
	e.deps.Answer = func(context.Context, string) (bool, error) { return false, nil }

	code, _, errOut := runCLI(t, railDeps(e.deps, 100), "aws", "ec2", "stop", "web")

	plain := escapeCodes.ReplaceAllString(errOut, "")
	if code != 1 || !strings.Contains(plain, "╰ ▲ stopped: you answered no") || strings.Contains(plain, "ERROR") {
		t.Errorf("code = %d, stderr:\n%s", code, plain)
	}
	if len(e.ec2.Changes) != 0 {
		t.Errorf("changes = %v, want none", e.ec2.Changes)
	}
}

func TestEC2SyncDrawsTheRailAndTheTotals(t *testing.T) {
	t.Parallel()
	for _, cols := range []int{60, 100, 120} {
		t.Run(fmt.Sprintf("%d columns", cols), func(t *testing.T) {
			t.Parallel()
			deps, r := ec2Deps(t)
			deps.Runner = r
			prev := r.Handle
			r.Handle = func(ctx context.Context, c run.Cmd) run.Result {
				if c.Name == "rsync" {
					return run.Result{Stdout: "Number of regular files transferred: 12\nTotal transferred file size: 3,400,000 bytes\n"}
				}
				return prev(ctx, c)
			}
			src := apptest.LocalDir(t)

			code, _, errOut := runCLI(t, railDeps(deps, cols), "aws", "ec2", "sync", src, "ec2-sync:/data")

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			// The line of the result holds the temp folder, so where it wraps
			// depends on the machine.
			plain := apptest.Unwrap(escapeCodes.ReplaceAllString(errOut, ""))
			for _, w := range []string{"AWS  ec2 sync", "✔ Checked the credentials", "✔ Synced", "ec2-sync:/data", "12 files", "╰"} {
				if !strings.Contains(plain, w) {
					t.Errorf("width %d: lacks %q:\n%s", cols, w, plain)
				}
			}
			if strings.Contains(plain, "Starting sync") {
				t.Errorf("width %d: the rail keeps the Starting lines:\n%s", cols, plain)
			}
			if got := callsStarting(r, "rsync"); len(got) != 1 || !strings.HasPrefix(got[0], "rsync --stats ") {
				t.Errorf("width %d: rsync calls = %v, want --stats first", cols, got)
			}
		})
	}
}

func TestEC2SyncPlainKeepsItsOldLinesAndAsksNoStats(t *testing.T) {
	t.Parallel()
	deps, r := ec2Deps(t)

	code, _, errOut := runCLI(t, deps, "aws", "ec2", "sync", apptest.LocalDir(t), "ec2-sync:/data")

	if code != 0 || !strings.Contains(errOut, "Starting sync (push)") || strings.Contains(strings.Join(callsStarting(r, "rsync"), ""), "--stats") {
		t.Errorf("code = %d, stderr:\n%s", code, errOut)
	}
}

func TestEC2SSHEndsTheRailBeforeTheTool(t *testing.T) {
	t.Parallel()
	e := newEC2Env(t, web1)

	code, _, errOut := runCLI(t, railDeps(e.deps, 100), "aws", "ec2", "ssh", "web")

	plain := escapeCodes.ReplaceAllString(errOut, "")
	if code != 0 || !strings.Contains(plain, "AWS  ec2 ssh  web") || !strings.Contains(plain, "╰ ● Opening a shell on web. Type exit to leave.") {
		t.Errorf("code = %d, stderr:\n%s", code, plain)
	}
}

func TestEC2TunnelOpensTheRailWithTheCredentialsLine(t *testing.T) {
	t.Parallel()
	deps, _ := ec2Deps(t)

	code, _, errOut := runCLI(t, railDeps(deps, 100), "aws", "ec2", "tunnel")

	plain := escapeCodes.ReplaceAllString(errOut, "")
	if code != 0 || !strings.HasPrefix(plain, "╭") || !strings.Contains(plain, "AWS  ec2 tunnel  ec2-tunnel") || !strings.Contains(plain, "✔ Checked the credentials") || strings.Contains(plain, "Starting tunnel") {
		t.Errorf("code = %d, stderr:\n%s", code, plain)
	}
}

func TestEC2PortForwardOpensTheRail(t *testing.T) {
	t.Parallel()
	e := newEC2Env(t, web1)

	code, _, errOut := runCLI(t, railDeps(e.deps, 100), "aws", "ec2", "port-forward", "web", "--remote", "8080")

	plain := escapeCodes.ReplaceAllString(errOut, "")
	if !strings.HasPrefix(plain, "╭") || !strings.Contains(plain, "AWS  ec2 port-forward  web") || !strings.Contains(plain, "✔ Found web") {
		t.Errorf("code = %d, stderr:\n%s", code, plain)
	}
}

func TestEC2ErrorOnARailClosesTheRailBeforeTheError(t *testing.T) {
	t.Parallel()
	e := newEC2Env(t, web1)

	code, _, errOut := runCLI(t, railDeps(e.deps, 100), "aws", "ec2", "stop", "nope", "--yes")

	plain := escapeCodes.ReplaceAllString(errOut, "")
	closed := strings.Index(plain, "\n╰\n")
	failed := strings.Index(plain, "no instance named")
	if code != 1 || closed < 0 || failed < closed {
		t.Errorf("code = %d, want the rail closed, then the error:\n%s", code, plain)
	}
}
