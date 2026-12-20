package gcpcmd

import (
	"strings"
	"testing"
)

// noneStarting fails the test when a recorded gcloud call starts with one of
// the prefixes. A read, such as the token check, may still run.
func (e *gcpEnv) noneStarting(t *testing.T, prefixes ...string) {
	t.Helper()
	for _, c := range e.calls() {
		for _, p := range prefixes {
			if strings.HasPrefix(c, "gcloud "+p) {
				t.Errorf("call %q ran: --explain must not start it", c)
			}
		}
	}
}

func TestGCEExplainPowerPrintsTheGcloudCommand(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"stop", []string{"stop", "my-instance", "--zone", "us-central1-a"}, "gcloud compute instances stop my-instance --zone us-central1-a --async"},
		{"stop and wait", []string{"stop", "my-instance", "--zone", "us-central1-a", "--wait"}, "gcloud compute instances stop my-instance --zone us-central1-a"},
		{"restart is a reset", []string{"restart", "my-instance", "--zone", "us-central1-a"}, "gcloud compute instances reset my-instance --zone us-central1-a"},
		{"with a project", []string{"start", "my-instance", "--zone", "us-central1-a", "--project", "my-project"},
			"gcloud compute instances start my-instance --zone us-central1-a --async --project my-project"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newGCPEnv(t)

			code, out, errOut := runCLI(t, e.deps, append(append([]string{"gcp", "gce"}, tt.args...), "--explain")...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			if out != tt.want+"\n" {
				t.Errorf("stdout =\n%s\nwant\n%s", out, tt.want)
			}
			e.noneStarting(t, "compute instances")
		})
	}
}

func TestGCEExplainPrintsTheGcloudCommandAndStartsNothing(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"ssh", []string{"ssh", "my-instance", "--zone", "us-central1-a", "--iap"},
			"gcloud compute ssh my-instance --zone us-central1-a --tunnel-through-iap"},
		{"ssh with a command", []string{"ssh", "my-instance", "--zone", "us-central1-a", "--", "ls", "/var/log"},
			"gcloud compute ssh my-instance --zone us-central1-a --command 'ls /var/log'"},
		{"port-forward", []string{"port-forward", "my-instance", "--zone", "us-central1-a", "--remote", "5432"},
			"gcloud compute start-iap-tunnel my-instance 5432 --local-host-port=localhost:5432 --zone us-central1-a"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newGCPEnv(t, route{"auth print-access-token", gcloudOut("token")})

			args := append([]string{"gcp", "gce", tt.args[0], "--explain"}, tt.args[1:]...)
			code, out, errOut := runCLI(t, e.deps, args...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			if out != tt.want+"\n" {
				t.Errorf("stdout =\n%s\nwant\n%s", out, tt.want)
			}
			e.noneStarting(t, "compute ssh", "compute start-iap-tunnel")
		})
	}
}

func TestGCEExplainLsPrintsTheGcloudList(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t)

	code, out, errOut := runCLI(t, e.deps, "gcp", "gce", "ls", "--zone", "us-central1-a", "--explain")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if want := "gcloud compute instances list --zones us-central1-a --format=json\n"; out != want {
		t.Errorf("stdout = %q, want %q", out, want)
	}
	e.noneStarting(t, "compute instances list")
}
