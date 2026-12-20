package awscmd

import (
	"os"
	"strings"
	"testing"
)

func TestHostAddExplainActsAsADryRun(t *testing.T) {
	t.Parallel()
	e := newSetupEnv(t)

	code, out, errOut := runCLI(t, e.deps, "aws", "ec2", "host", "add", "--tunnel", "i-0123456789abcdef0", "--explain", "--profile", "my-profile", "--region", "us-east-1")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if entries, _ := os.ReadDir(e.home); len(entries) != 0 {
		t.Errorf("the home folder has %d entries, want none", len(entries))
	}
	if got := callsStarting(e.r, "ssh-keygen"); len(got) != 0 {
		t.Errorf("ssh-keygen ran: %v", got)
	}
	if !strings.Contains(errOut, "RemoteForward 0.0.0.0:8080 localhost:8080") {
		t.Errorf("stderr does not show the entry:\n%s", errOut)
	}
	if out != "" {
		t.Errorf("stdout = %q, want nothing", out)
	}
}

func TestPrepareExplainPrintsTheScriptAndCallsNoAPI(t *testing.T) {
	t.Parallel()
	e, f := serverEnv(t, success(""), web1)

	code, out, errOut := runCLI(t, e.deps, "aws", "ec2", "prepare", "web", "--explain")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if !strings.Contains(out, "#!/bin/bash") {
		t.Errorf("stdout lacks the script:\n%s", out)
	}
	if len(f.sent) != 0 || len(e.targets) != 0 {
		t.Errorf("sent %d, connects %d; want no AWS call", len(f.sent), len(e.targets))
	}
}
