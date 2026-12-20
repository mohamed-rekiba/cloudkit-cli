package gcpcmd

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

const byWeb = "gcloud compute instances list --filter name=web --format=json"

func TestGCEPowerArgs(t *testing.T) {
	t.Parallel()
	tests := []callCase{
		{"start", []string{"start", "web", "--zone", "us-central1-a"}, []string{"gcloud compute instances start web --zone us-central1-a --async"}},
		{"start and wait", []string{"start", "web", "--zone", "us-central1-a", "--wait"}, []string{"gcloud compute instances start web --zone us-central1-a"}},
		{"stop", []string{"stop", "web", "--zone", "us-central1-a"}, []string{"gcloud compute instances stop web --zone us-central1-a --async"}},
		{"stop and wait", []string{"stop", "web", "--zone", "us-central1-a", "--wait"}, []string{"gcloud compute instances stop web --zone us-central1-a"}},
		// reset does not wait, so it has no --async flag to test.
		{"restart", []string{"restart", "web", "--zone", "us-central1-a"}, []string{"gcloud compute instances reset web --zone us-central1-a"}},
		{"restart and wait", []string{"restart", "web", "--zone", "us-central1-a", "--wait"}, []string{"gcloud compute instances reset web --zone us-central1-a"}},
		{"with a project", []string{"stop", "web", "--zone", "us-central1-a", "--project", "my-project"}, []string{"gcloud compute instances stop web --zone us-central1-a --async --project my-project"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			wantCallsWithYes(t, "compute instances", []string{"gcp", "gce"}, tt.args, tt.want)
		})
	}
}

func TestGCEPowerFindsTheZoneThenActs(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t,
		route{"compute instances list", gcloudOut(jsonList(webA))},
		route{"compute instances stop", gcloudOut("")},
	)

	code, _, errOut := runCLI(t, e.deps, "gcp", "gce", "stop", "web", "--yes")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	want := []string{byWeb, "gcloud compute instances stop web --zone us-central1-a --async"}
	if got := e.calls(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("calls =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestGCEPowerWithTwoZonesAsksWhichOne(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t,
		route{"compute instances list", gcloudOut(jsonList(webA, webB))},
		route{"compute instances start", gcloudOut("")},
	)
	e.withTerminal(1)

	code, _, errOut := runCLI(t, e.deps, "gcp", "gce", "start", "web")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	// Sorting puts zone us-central1-a at choice 1. Start asks
	// no confirmation, so the pick list is the only question.
	want := []string{byWeb, "gcloud compute instances start web --zone us-central1-a --async"}
	if got := e.calls(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("calls =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestGCEPowerWithTwoZonesWithoutATerminalChangesNothing(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{"compute instances list", gcloudOut(jsonList(webA, webB))})

	code, _, errOut := runCLI(t, e.deps, "gcp", "gce", "stop", "web", "--yes")

	if code != 1 || !strings.Contains(errOut, "europe-west1-b") || len(e.calls()) != 1 {
		t.Errorf("code = %d, stderr = %q, calls = %q", code, errOut, e.calls())
	}
}

func TestGCEPowerNoMatch(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{"compute instances list", gcloudOut("[]")})

	code, _, errOut := runCLI(t, e.deps, "gcp", "gce", "start", "web")

	if code != 1 || !strings.Contains(errOut, `no instance named "web"`) || len(e.calls()) != 1 {
		t.Errorf("code = %d, stderr = %q, calls = %q", code, errOut, e.calls())
	}
}

func TestGCEStopAndRestartWithoutATerminalOrYesChangeNothing(t *testing.T) {
	t.Parallel()
	wantNothingWithoutYes(t, "compute instances", []string{"gcp", "gce"}, []string{"stop", "restart"}, []string{"web", "--zone", "us-central1-a"})
}

func TestGCEStartNeedsNoConfirmation(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{"compute instances start", gcloudOut("")})

	code, _, errOut := runCLI(t, e.deps, "gcp", "gce", "start", "web", "--zone", "us-central1-a")

	if code != 0 || len(e.calls()) != 1 {
		t.Errorf("code = %d, stderr = %q, calls = %q", code, errOut, e.calls())
	}
}

func TestGCEPowerJSONHasOnlyJSONOnStdout(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{"compute instances", gcloudOut("Updated [web].\n")})

	code, out, errOut := runCLI(t, e.deps, "gcp", "gce", "stop", "web", "--zone", "us-central1-a", "--wait", "--yes", "-o", "json")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	var got gcePower
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("stdout is not only JSON: %v\n%s", err, out)
	}
	if want := (gcePower{Instance: "web", Zone: "us-central1-a", Action: "stop", Waited: true}); got != want {
		t.Errorf("result = %+v, want %+v", got, want)
	}
	if !strings.Contains(errOut, "Updated [web].") {
		t.Errorf("stderr = %q, want the gcloud output", errOut)
	}
}

func TestGCERestartAlwaysReportsWaited(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{"compute instances", gcloudOut("")})

	code, out, errOut := runCLI(t, e.deps, "gcp", "gce", "restart", "web", "--zone", "us-central1-a", "--yes", "-o", "json")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	var got gcePower
	if err := json.Unmarshal([]byte(out), &got); err != nil || !got.Waited || got.Action != "restart" {
		t.Errorf("stdout = %q, err = %v; want a restart that waited", out, err)
	}
}

func TestGCEPowerFailureFailsTheCommand(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{"compute instances stop", run.Result{Code: 1, Stderr: "ERROR: permission denied"}})

	code, out, errOut := runCLI(t, e.deps, "gcp", "gce", "stop", "web", "--zone", "us-central1-a", "--yes")

	if code != 1 || out != "" || !strings.Contains(errOut, "permission denied") {
		t.Errorf("code = %d, stdout = %q, stderr = %q", code, out, errOut)
	}
}

// A call with --wait, and a restart with no --wait (gcloud waits for a reset
// anyway), get no deadline but Ctrl+C.
func TestGCEPowerHasNoDeadline(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
	}{
		{"wait", []string{"gcp", "gce", "start", "web", "--zone", "us-central1-a", "--wait", "--timeout", "1s"}},
		{"restart with no wait", []string{"gcp", "gce", "restart", "web", "--zone", "us-central1-a", "--yes", "--timeout", "1s"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			wantNoDeadline(t, tt.args...)
		})
	}
}

func TestGCEPowerWithoutWaitEndsAtTheTimeout(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t)
	e.runner.Handle = func(ctx context.Context, _ run.Cmd) run.Result {
		<-ctx.Done()
		return run.Result{Err: ctx.Err()}
	}

	code, _, errOut := runCLI(t, e.deps, "gcp", "gce", "start", "web", "--zone", "us-central1-a", "--timeout", "50ms")

	if code != 1 || !strings.Contains(errOut, "timed out after 50ms") {
		t.Errorf("code = %d, stderr = %q; want 1 and a clear timeout", code, errOut)
	}
}

func TestGCERestartHelpSaysHardReset(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t)

	code, out, _ := runCLI(t, e.deps, "gcp", "gce", "restart", "--help")

	if code != 0 || !strings.Contains(out, "hard") || !strings.Contains(out, "power cut") {
		t.Errorf("code = %d, help = %q; want a hard reset, like a power cut", code, out)
	}
}

// gcePower is the JSON that start, stop, and restart print.
type gcePower struct {
	Instance string `json:"instance"`
	Zone     string `json:"zone"`
	Action   string `json:"action"`
	Waited   bool   `json:"waited"`
}
