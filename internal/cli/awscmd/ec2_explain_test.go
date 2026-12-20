package awscmd

import (
	"strings"
	"testing"

	rdstypes "github.com/aws/aws-sdk-go-v2/service/rds/types"
)

func TestEC2ExplainPrintsTheSSMCommandAndStartsNothing(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"ssh", []string{"ssh", "web", "--profile", "dev"},
			"aws ssm start-session --target i-0aaaaaaaaaaaaaaa1 --profile dev"},
		{"ssh with a command", []string{"ssh", "web", "--", "uptime"},
			`aws ssm start-session --target i-0aaaaaaaaaaaaaaa1 --document-name AWS-StartInteractiveCommand --parameters '{"command":["uptime"]}'`},
		{"port-forward", []string{"port-forward", "web", "--remote", "8080"},
			`aws ssm start-session --target i-0aaaaaaaaaaaaaaa1 --document-name AWS-StartPortForwardingSession --parameters '{"localPortNumber":["8080"],"portNumber":["8080"]}'`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newEC2Env(t, web1, db)

			// The flag goes before --: the words after it belong to the remote command.
			args := append([]string{"aws", "ec2", tt.args[0], "--explain"}, tt.args[1:]...)
			code, out, errOut := runCLI(t, e.deps, args...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			if out != tt.want+"\n" {
				t.Errorf("stdout =\n%s\nwant\n%s", out, tt.want)
			}
			if calls := e.runner.Calls(); len(calls) != 0 {
				t.Errorf("calls = %v, want none: --explain starts no tool", calls)
			}
		})
	}
}

func TestEC2ExplainPowerShowsTheSDKCallAndChangesNothing(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"stop", []string{"stop", "web"}, "would stop web (i-0aaaaaaaaaaaaaaa1) with ec2 StopInstances"},
		{"stop and wait", []string{"stop", "web", "--wait"}, "would stop web (i-0aaaaaaaaaaaaaaa1) with ec2 StopInstances, then wait until it stops"},
		{"restart", []string{"restart", "web"}, "would restart web (i-0aaaaaaaaaaaaaaa1) with ec2 RebootInstances"},
		{"start", []string{"start", "db"}, "would start db (i-0bbbbbbbbbbbbbbb1) with ec2 StartInstances"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newEC2Env(t, web1, db)

			// No --yes and no terminal: explaining a stop asks nothing, because it changes nothing.
			code, out, errOut := runCLI(t, e.deps, append(append([]string{"aws", "ec2"}, tt.args...), "--explain")...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			if !strings.Contains(errOut, tt.want) {
				t.Errorf("stderr = %q, want %q", errOut, tt.want)
			}
			if out != "" {
				t.Errorf("stdout = %q, want nothing: an SDK call has no native command", out)
			}
			if len(e.ec2.Changes) != 0 {
				t.Errorf("changes = %v, want none", e.ec2.Changes)
			}
		})
	}
}

func TestEC2ExplainTunnelPrintsTheSSHCommand(t *testing.T) {
	t.Parallel()
	deps, r := ec2Deps(t)

	code, out, errOut := runCLI(t, deps, "aws", "ec2", "tunnel", "--explain")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	want := "ssh -N -o ServerAliveInterval=10 -o ServerAliveCountMax=3 -o ExitOnForwardFailure=yes -o ConnectTimeout=20 ec2-tunnel\n"
	if out != want {
		t.Errorf("stdout =\n%s\nwant\n%s", out, want)
	}
	if got := callsStarting(r, "ssh -N"); len(got) != 0 {
		t.Errorf("ssh -N ran: %v", got)
	}
}

func TestEC2ExplainPortForwardShowsTheRDSEndpoint(t *testing.T) {
	t.Parallel()
	rdb := &fakeRDS{instances: map[string]rdstypes.DBInstance{"my-db": dbInstance(rdsHost, 5432, "available")}}
	e := rdsEnv(t, rdb)

	code, out, errOut := runCLI(t, e.deps, "aws", "ec2", "port-forward", "web", "--rds", "my-db", "--explain")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	want := `aws ssm start-session --target i-0aaaaaaaaaaaaaaa1 ` + rdsDoc + ` --parameters '{"host":["` + rdsHost + `"],"localPortNumber":["5432"],"portNumber":["5432"]}'` + "\n"
	if out != want {
		t.Errorf("stdout =\n%s\nwant\n%s", out, want)
	}
	if len(e.runner.Calls()) != 0 {
		t.Errorf("calls = %v, want none", e.runner.Calls())
	}
}

func TestEC2ExplainWithNoInstanceAndNoTerminalFailsBeforeAnyCall(t *testing.T) {
	t.Parallel()
	e := newEC2Env(t, web1, db)

	code, out, errOut := runCLI(t, e.deps, "aws", "ec2", "ssh", "--explain")

	if code == 0 || !strings.Contains(errOut, "name the instance") {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
	if out != "" || len(e.runner.Calls()) != 0 {
		t.Errorf("stdout = %q, calls = %v, want nothing", out, e.runner.Calls())
	}
}

func TestEC2ExplainWithNoInstancePicksFromTheList(t *testing.T) {
	t.Parallel()
	e := newEC2Env(t, web1, db, plain)
	e.withTerminal(0)

	code, out, errOut := runCLI(t, e.deps, "aws", "ec2", "ssh", "--explain")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if len(e.picked) != 2 {
		t.Errorf("list = %v, want the 2 running instances", e.picked)
	}
	if !strings.HasPrefix(out, "aws ssm start-session --target i-0") || len(e.runner.Calls()) != 0 {
		t.Errorf("stdout = %q, calls = %v", out, e.runner.Calls())
	}
}

func TestEC2ExplainLsNamesTheSDKCallAndListsNothing(t *testing.T) {
	t.Parallel()
	e := newEC2Env(t, web1, db)

	code, out, errOut := runCLI(t, e.deps, "aws", "ec2", "ls", "--state", "running", "--explain")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if want := "would list the instances in state running with ec2 DescribeInstances"; !strings.Contains(errOut, want) {
		t.Errorf("stderr = %q, want %q", errOut, want)
	}
	if out != "" {
		t.Errorf("stdout = %q, want no table", out)
	}
}

func TestEC2ExplainProxyPushesNoKey(t *testing.T) {
	t.Parallel()
	e := newEC2Env(t, web1)

	code, out, errOut := runCLI(t, e.deps, "aws", "ec2", "proxy", "i-0aaaaaaaaaaaaaaa1", "22", "--user", "ec2-user", "--key", "~/.ssh/k.pub", "--explain")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if want := "would push the public key ~/.ssh/k.pub to i-0aaaaaaaaaaaaaaa1 for ec2-user, then carry the ssh traffic to port 22"; !strings.Contains(errOut, want) {
		t.Errorf("stderr = %q, want %q", errOut, want)
	}
	if out != "" {
		t.Errorf("stdout = %q, want nothing: ssh reads it", out)
	}
}
