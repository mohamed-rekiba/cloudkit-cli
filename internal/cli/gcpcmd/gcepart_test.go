package gcpcmd

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/gcp"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

func TestGCEMapsTheStatesToTheFiveWordsOfADR0012(t *testing.T) {
	t.Parallel()
	tests := map[string]job.State{
		"running": job.StateRunning, "stopping": job.StateStopping, "stopped": job.StateStopped,
		"provisioning": job.StatePending, "staging": job.StatePending, "repairing": job.StatePending,
		"suspending": job.StateStopping, "suspended": job.StateStopped,
	}
	for in, want := range tests {
		if got := mapState(in); got != want {
			t.Errorf("mapState(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGCEInstanceMapsToTheNeutralType(t *testing.T) {
	t.Parallel()
	created := time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)

	got := toJob(gcp.Instance{
		Name: "my-instance", ID: "1111", State: "stopped", Type: "e2-micro",
		PrivateIP: "10.0.1.5", Zone: "us-central1-a", Created: created, Labels: map[string]string{"env": "dev"},
	})

	if got.Cloud != "gcp" || got.State != job.StateStopped || got.Created != created || got.Labels["env"] != "dev" || got.PublicIP != "" {
		t.Errorf("toJob = %+v", got)
	}
}

func TestGCELsJSONHasTheSharedShape(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t)
	e.runner.Handle = func(_ context.Context, c run.Cmd) run.Result {
		if strings.HasPrefix(strings.Join(c.Args, " "), "compute instances list") {
			return run.Result{Stdout: jsonList(instanceJSON("web", "1111", "us-central1-a", "TERMINATED", "10.0.0.2", "", `{"env":"dev"}`))}
		}
		return run.Result{}
	}

	code, out, errOut := runCLI(t, e.deps, "gcp", "gce", "ls", "-o", "json")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	var got []job.Instance
	if err := json.Unmarshal([]byte(out), &got); err != nil || len(got) != 1 {
		t.Fatalf("stdout = %q, err = %v", out, err)
	}
	if got[0].Cloud != "gcp" || got[0].State != job.StateStopped || got[0].Labels["env"] != "dev" {
		t.Errorf("instance = %+v, want cloud gcp, state stopped (TERMINATED), label env", got[0])
	}
}
