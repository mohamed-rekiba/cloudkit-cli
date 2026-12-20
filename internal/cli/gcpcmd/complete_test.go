package gcpcmd

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

func TestCompleteGCEInstances(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{listAll, gcloudOut(jsonList(webA, webB, dbA))})

	for _, cmd := range []string{"start", "stop", "restart", "ssh", "port-forward"} {
		t.Run(cmd, func(t *testing.T) {
			got, directive, _ := complete(t, e.deps, "gcp", "gce", cmd, "")
			// "web" exists in two zones, and completion offers it once.
			assertValues(t, got, "web", "db")
			if directive != noFileComp {
				t.Errorf("directive = %q, want %q", directive, noFileComp)
			}
		})
	}
	got, _, _ := complete(t, e.deps, "gcp", "gce", "start", "d")
	assertValues(t, got, "db")
	got, _, _ = complete(t, e.deps, "gcp", "gce", "ssh", "web", "")
	assertValues(t, got)
}

func TestCompleteMIGGroups(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{migList, gcloudOut(jsonList(regionalGroup, zonalGroup))})

	for _, cmd := range []string{"describe", "recreate", "restart", "instances", "resize"} {
		t.Run(cmd, func(t *testing.T) {
			got, _, _ := complete(t, e.deps, "gcp", "mig", cmd, "")
			assertValues(t, got, "web-mig", "batch-mig")
		})
	}
	got, _, _ := complete(t, e.deps, "gcp", "mig", "describe", "b")
	assertValues(t, got, "batch-mig")
	// After the group, resize wants a number. Completion must offer no name there.
	got, _, _ = complete(t, e.deps, "gcp", "mig", "resize", "web-mig", "")
	assertValues(t, got)
}

func TestCompleteGCPConfigurations(t *testing.T) {
	t.Parallel()
	w := newGCPWorld(t,
		gcpConfig("dev", true, "me@example.com", "dev-project", "", ""),
		gcpConfig("prod", false, "me@example.com", "prod-project", "", ""),
	)

	for _, cmd := range []string{"session", "switch"} {
		t.Run(cmd, func(t *testing.T) {
			got, directive, _ := complete(t, w.deps, "gcp", cmd, "")
			assertValues(t, got, "dev", "prod")
			if directive != noFileComp {
				t.Errorf("directive = %q, want %q", directive, noFileComp)
			}
		})
	}
	got, _, _ := complete(t, w.deps, "gcp", "switch", "pr")
	assertValues(t, got, "prod")
}

func TestCompleteGCloudErrorGivesNoValues(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{listAll, run.Result{Code: 1, Stderr: "ERROR: secret-detail"}})

	got, directive, out := complete(t, e.deps, "gcp", "gce", "start", "")

	assertValues(t, got)
	if directive != noFileComp || strings.Contains(out, "secret-detail") {
		t.Errorf("directive = %q, stdout = %q; want no values, no file names, and no message", directive, out)
	}
}

func TestCompleteGCloudCallThatHangsEndsAtTheTimeout(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t)
	e.runner.Handle = func(ctx context.Context, _ run.Cmd) run.Result {
		<-ctx.Done()
		return run.Result{Err: ctx.Err()}
	}

	start := time.Now()
	got, _, _ := complete(t, e.deps, "gcp", "mig", "describe", "--timeout", "50ms", "")

	assertValues(t, got)
	if time.Since(start) > 3*time.Second {
		t.Errorf("the completion took %v, want it to end at the timeout", time.Since(start))
	}
}

// TestCompleteSendsTheTargetToGcloud checks that the flags of the target reach
// the list call of gcloud.
func TestCompleteSendsTheTargetToGcloud(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		match string
		list  string
		words []string
		want  string
	}{
		{
			name: "gce uses the project and the zone", match: "compute instances list", list: jsonList(webA),
			words: []string{"gcp", "gce", "start", "--project", "my-project", "--zone", "us-central1-a", ""},
			want:  "gcloud compute instances list --zones us-central1-a --format=json --project my-project",
		},
		{
			name: "mig uses the region", match: migList, list: jsonList(regionalGroup),
			words: []string{"gcp", "mig", "describe", "--region", "us-central1", ""},
			want:  "gcloud compute instance-groups managed list --regions us-central1 --format=json",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newGCPEnv(t, route{tt.match, gcloudOut(tt.list)})

			complete(t, e.deps, tt.words...)

			if got := e.calls(); len(got) != 1 || got[0] != tt.want {
				t.Errorf("calls = %q, want %q", got, tt.want)
			}
		})
	}
}
