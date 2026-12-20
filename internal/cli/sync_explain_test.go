package cli

import (
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app/apptest"
)

func TestSyncWithExplainPrintsTheRsyncCommand(t *testing.T) {
	t.Parallel()
	w := newSyncWorld(t)
	src := apptest.LocalDir(t)

	code, out, errOut := runCLI(t, w.deps, "sync", "--explain", "--delete", src, "ec2-a:/data")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	want := "rsync -az --partial -e '" + sshOpt + "' --delete " + src + " ec2-a:/data\n"
	if out != want {
		t.Errorf("stdout =\n%s\nwant\n%s", out, want)
	}
	if got := w.rsyncArgs(); len(got) != 0 {
		t.Errorf("rsync ran: %q", got)
	}
}

func TestDirectSyncWithExplainPrintsTheSSHCommandAndPushesNoKey(t *testing.T) {
	t.Parallel()
	w := newDirectWorld(t)

	code, out, errOut := runCLI(t, w.deps, "sync", "--direct", "--explain", "gce-a:/a", "ec2-b:/b")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if !strings.HasPrefix(out, "ssh -A ") || !strings.Contains(out, "rsync -az --partial") || !strings.Contains(out, "ec2-user@10.0.0.5:/b/") {
		t.Errorf("stdout = %q, want the ssh command that runs rsync on A", out)
	}
	if !strings.Contains(errOut, "gets the public key") {
		t.Errorf("stderr = %q, want the note about the key push", errOut)
	}
	for _, e := range w.order() {
		if strings.HasPrefix(e, "push ") || e == "ssh-rsync" {
			t.Errorf("%q ran: --explain must push no key and start no rsync", e)
		}
	}
}

func TestDirectSyncWithExplainChecksNoPortAndNoAgent(t *testing.T) {
	t.Parallel()
	w := newDirectWorld(t)
	w.agentSocket = "" // a real run fails here: no ssh-agent

	code, out, errOut := runCLI(t, w.deps, "sync", "--direct", "--explain", "gce-a:/a", "ec2-b:/b")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if !strings.HasPrefix(out, "ssh -A ") {
		t.Errorf("stdout = %q, want the ssh command", out)
	}
	for _, c := range w.r.Calls() {
		if line := c.String(); strings.Contains(line, "/dev/tcp/") || strings.HasPrefix(line, "ssh-add") {
			t.Errorf("%q ran: the check only says yes or no", line)
		}
	}
}
