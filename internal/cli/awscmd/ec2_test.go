package awscmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/app/apptest"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

const entryFor = `user ec2-user
hostname i-0123456789abcdef0
identityfile ~/.ssh/k
remoteforward [0.0.0.0]:8080 [localhost]:8080
proxycommand sh -c "aws ssm start-session --target %h --region us-east-1 --profile my-profile"
`

// ec2Deps makes deps where every ssh -G host has an entry, and the AWS
// credentials are valid.
func ec2Deps(t *testing.T) (Deps, *run.Fake) {
	t.Helper()
	tmp := t.TempDir()
	r := &run.Fake{Handle: func(_ context.Context, c run.Cmd) run.Result {
		if c.Name == "ssh" && len(c.Args) == 2 && c.Args[0] == "-G" {
			return run.Result{Stdout: "host " + c.Args[1] + "\n" + entryFor}
		}
		return run.Result{}
	}}
	return Deps{Deps: app.Deps{Runner: r,
		Getenv: func(k string) string {
			if k == "TMPDIR" {
				return tmp
			}
			return ""
		},
	},
		AWSConnect: func(context.Context, aws.Target) (*aws.API, error) {
			return &aws.API{STS: okSTS{}, EC2: &fakeEC2{}}, nil
		},
	}, r
}

func TestEC2TunnelUsesTheDefaultHost(t *testing.T) {
	t.Parallel()
	deps, r := ec2Deps(t)

	code, _, errOut := runCLI(t, deps, "aws", "ec2", "tunnel")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if got := callsStarting(r, "ssh -G"); len(got) == 0 || got[0] != "ssh -G ec2-tunnel" {
		t.Errorf("ssh -G calls = %v, want ec2-tunnel", got)
	}
	if got := callsStarting(r, "ssh -N"); len(got) != 1 || !strings.HasSuffix(got[0], " ec2-tunnel") {
		t.Errorf("ssh -N calls = %v", got)
	}
}

func TestEC2TunnelTakesAHostArgument(t *testing.T) {
	t.Parallel()
	deps, r := ec2Deps(t)

	code, _, errOut := runCLI(t, deps, "aws", "ec2", "tunnel", "my-other-tunnel")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if got := callsStarting(r, "ssh -N"); len(got) != 1 || !strings.HasSuffix(got[0], " my-other-tunnel") {
		t.Errorf("ssh -N calls = %v", got)
	}
}

func TestEC2SyncPassesTheFlagsToRsync(t *testing.T) {
	t.Parallel()
	deps, r := ec2Deps(t)
	src := apptest.LocalDir(t)

	code, _, errOut := runCLI(t, deps, "aws", "ec2", "sync", "--exclude=node_modules", "--exclude", ".git", "--delete", src, "ec2-sync:/data")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	got := callsStarting(r, "rsync")
	if len(got) != 1 || !strings.Contains(got[0], "--exclude node_modules --exclude .git --delete "+src+" ec2-sync:/data") {
		t.Errorf("rsync calls = %v", got)
	}
}

func TestEC2SyncUsageErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"no arguments", []string{}, "accepts 2 arg(s)"},
		{"an unknown flag", []string{"--bogus", "a", "b"}, "unknown flag: --bogus"},
		{"--exclude with no pattern", []string{"a", "b", "--exclude"}, "flag needs an argument"},
		{"too many arguments", []string{"a", "b", "c"}, "accepts 2 arg(s)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			deps, r := ec2Deps(t)

			code, _, errOut := runCLI(t, deps, append([]string{"aws", "ec2", "sync"}, tt.args...)...)

			if code != 1 || !strings.Contains(errOut, tt.want) {
				t.Errorf("code = %d, stderr = %q; want 1 and %q", code, errOut, tt.want)
			}
			if len(callsStarting(r, "rsync")) != 0 {
				t.Error("rsync ran after a usage error")
			}
		})
	}
}

func TestEC2SyncWritesItsLockUnderTMPDIR(t *testing.T) {
	t.Parallel()
	deps, _ := ec2Deps(t)
	tmp := deps.Getenv("TMPDIR")
	held := filepath.Join(tmp, "cloudkit-sync-ec2-sync-held.lock")
	_ = os.WriteFile(held, nil, 0o600)
	// A lock file of another name must not block this sync.

	code, _, errOut := runCLI(t, deps, "aws", "ec2", "sync", apptest.LocalDir(t), "ec2-sync:/data")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	entries, _ := os.ReadDir(tmp)
	for _, e := range entries {
		if e.Name() != filepath.Base(held) && strings.HasSuffix(e.Name(), ".lock") {
			t.Errorf("lock %s left in TMPDIR after the sync", e.Name())
		}
	}
}
