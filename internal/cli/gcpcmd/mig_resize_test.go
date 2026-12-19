package gcpcmd

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

func TestMIGResizeArgs(t *testing.T) {
	t.Parallel()
	const resize = "gcloud compute instance-groups managed resize web-mig --size "
	const wait = "gcloud compute instance-groups managed wait-until web-mig --stable"
	tests := []callCase{
		row("regional", []string{resize + "5 --region us-central1"}, "web-mig", "5", "--region", "us-central1"),
		row("zonal", []string{resize + "2 --zone us-central1-b"}, "web-mig", "2", "--zone", "us-central1-b"),
		row("to zero", []string{resize + "0 --region us-central1"}, "web-mig", "0", "--region", "us-central1"),
		row("with a project", []string{resize + "5 --zone us-central1-b --project my-project"}, "web-mig", "5", "--zone", "us-central1-b", "--project", "my-project"),
		row("and wait", []string{resize + "5 --region us-central1", wait + " --region us-central1"}, "web-mig", "5", "--region", "us-central1", "--wait"),
		row("and wait, zonal, with a project",
			[]string{resize + "5 --zone us-central1-b --project my-project", wait + " --zone us-central1-b --project my-project"},
			"web-mig", "5", "--zone", "us-central1-b", "--wait", "--project", "my-project"),
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			wantCallsWithYes(t, "compute instance-groups managed", []string{"gcp", "mig", "resize"}, tt.args, tt.want)
		})
	}
}

func TestMIGResizeFindsTheLocationThenActs(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t,
		route{migList, gcloudOut(jsonList(zonalGroup))},
		route{"compute instance-groups managed resize", gcloudOut("")},
	)

	code, _, errOut := runCLI(t, e.deps, "gcp", "mig", "resize", "batch-mig", "4", "--yes")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	want := []string{
		"gcloud compute instance-groups managed list --filter name=batch-mig --format=json",
		"gcloud compute instance-groups managed resize batch-mig --size 4 --zone us-central1-b",
	}
	if got := e.calls(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("calls =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestMIGResizeRejectsABadSizeBeforeAnyCall(t *testing.T) {
	t.Parallel()
	for _, size := range []string{"-1", "abc", "1.5", "", "+3", "99999999999"} {
		e := newGCPEnv(t)

		// Without the double dash, cobra would take -1 for a flag.
		code, _, errOut := runCLI(t, e.deps, "gcp", "mig", "resize", "--region", "us-central1", "--yes", "--", "web-mig", size)

		if code != 1 || !strings.Contains(errOut, "is not a size") || len(e.calls()) != 0 {
			t.Errorf("size %q: code = %d, stderr = %q, calls = %q", size, code, errOut, e.calls())
		}
	}
}

func TestMIGResizeWithoutATerminalOrYesChangesNothing(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{"compute instance-groups managed", gcloudOut("")})

	code, _, errOut := runCLI(t, e.deps, "gcp", "mig", "resize", "web-mig", "5", "--region", "us-central1", "--wait")

	if code != 1 || !strings.Contains(errOut, "--yes") || len(e.calls()) != 0 {
		t.Errorf("code = %d, stderr = %q, calls = %q; want 1, --yes named, and no call", code, errOut, e.calls())
	}
}

func TestMIGResizeJSONHasOnlyJSONOnStdout(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{"compute instance-groups managed", gcloudOut("Updated [web-mig].\n")})

	code, out, errOut := runCLI(t, e.deps, "gcp", "mig", "resize", "web-mig", "5", "--region", "us-central1", "--wait", "--yes", "-o", "json", "--verbose")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	var got migResize
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("stdout is not only JSON: %v\n%s", err, out)
	}
	want := migResize{Group: "web-mig", Scope: "regional", Location: "us-central1", Size: 5, Waited: true}
	if got != want {
		t.Errorf("result = %+v, want %+v", got, want)
	}
	if !strings.Contains(errOut, "Updated [web-mig].") || !strings.Contains(errOut, "Waiting until web-mig is stable") {
		t.Errorf("stderr = %q, want the gcloud output and the progress line", errOut)
	}
}

func TestMIGResizeFailureSkipsTheWait(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t,
		route{"compute instance-groups managed resize", run.Result{Code: 1, Stderr: "ERROR: permission denied"}},
		route{"compute instance-groups managed wait-until", gcloudOut("")},
	)

	code, out, errOut := runCLI(t, e.deps, "gcp", "mig", "resize", "web-mig", "5", "--region", "us-central1", "--wait", "--yes")

	if code != 1 || out != "" || len(e.calls()) != 1 || !strings.Contains(errOut, "permission denied") {
		t.Errorf("code = %d, stdout = %q, stderr = %q, calls = %q; want 1, nothing, and no wait", code, out, errOut, e.calls())
	}
}

func TestMIGResizeWaitFailureFailsTheCommand(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t,
		route{"compute instance-groups managed resize", gcloudOut("")},
		route{"compute instance-groups managed wait-until", run.Result{Code: 3}},
	)

	code, out, _ := runCLI(t, e.deps, "gcp", "mig", "resize", "web-mig", "5", "--region", "us-central1", "--wait", "--yes")

	if code != 3 || out != "" {
		t.Errorf("code = %d, stdout = %q; want the code of gcloud and no result", code, out)
	}
}
