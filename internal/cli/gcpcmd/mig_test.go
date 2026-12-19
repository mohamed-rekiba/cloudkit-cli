package gcpcmd

import (
	"cmp"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/gcp"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

var (
	regionalGroup = groupJSON("web-mig", "regional", "us-central1", 3)
	zonalGroup    = groupJSON("batch-mig", "zonal", "us-central1-b", 1)
	otherRegional = groupJSON("web-mig", "regional", "europe-west1", 2)
)

const migList = "compute instance-groups managed list"

func TestMIGListShowsATable(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{migList, gcloudOut(jsonList(regionalGroup, zonalGroup))})

	code, out, errOut := runCLI(t, e.deps, "gcp", "mig", "ls")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 {
		t.Fatalf("want a header and 2 rows:\n%s", out)
	}
	for _, col := range []string{"NAME", "LOCATION", "SCOPE", "TARGET SIZE", "TEMPLATE", "STABLE"} {
		if !strings.Contains(lines[0], col) {
			t.Errorf("header %q has no %s", lines[0], col)
		}
	}
	// Zonal and regional groups share one list, sorted by name.
	for i, want := range [][]string{{"batch-mig", "us-central1-b", "zonal", "1", "web-v2", "true"}, {"web-mig", "us-central1", "regional", "3", "web-v2", "true"}} {
		if got := strings.Fields(lines[i+1]); strings.Join(got, " ") != strings.Join(want, " ") {
			t.Errorf("row %d = %q, want %q", i, got, want)
		}
	}
}

func TestMIGListArgs(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"no flags", nil, "compute instance-groups managed list --format=json"},
		{"a region", []string{"--region", "us-central1"}, "compute instance-groups managed list --regions us-central1 --format=json"},
		{"a zone", []string{"--zone", "us-central1-b"}, "compute instance-groups managed list --zones us-central1-b --format=json"},
		{"a project", []string{"--project", "my-project"}, "compute instance-groups managed list --format=json --project my-project"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newGCPEnv(t, route{migList, gcloudOut(jsonList(regionalGroup))})

			code, out, errOut := runCLI(t, e.deps, append([]string{"gcp", "mig", "ls", "-o", "json"}, tt.args...)...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			if got := e.calls(); len(got) != 1 || got[0] != "gcloud "+tt.want {
				t.Errorf("calls = %q, want %q", got, tt.want)
			}
			var groups []gcp.Group
			if err := json.Unmarshal([]byte(out), &groups); err != nil || len(groups) != 1 || groups[0].Scope != "regional" || groups[0].Location != "us-central1" {
				t.Errorf("stdout = %q, err = %v; want one regional group as JSON", out, err)
			}
		})
	}
}

func TestMIGLocationLookup(t *testing.T) {
	t.Parallel()
	const byName = "gcloud compute instance-groups managed list --filter name=web-mig --format=json"
	const describe = "gcloud compute instance-groups managed describe web-mig"
	tests := []struct {
		name      string
		ref       string // group name; empty means web-mig
		args      []string
		lookup    string // what the fake lookup call returns
		terminal  bool
		wantCode  int
		wantCalls []string
		wantText  string
	}{
		{
			name: "no match", lookup: "[]", wantCode: 1,
			wantCalls: []string{byName}, wantText: `no group named "web-mig"`,
		},
		{
			name: "a regional group", lookup: jsonList(regionalGroup),
			wantCalls: []string{byName, describe + " --region us-central1 --format=json"},
		},
		{
			name: "a zonal group", lookup: jsonList(groupJSON("web-mig", "zonal", "us-central1-b", 1)),
			wantCalls: []string{byName, describe + " --zone us-central1-b --format=json"},
		},
		{
			name: "two matches with a terminal", lookup: jsonList(regionalGroup, otherRegional), terminal: true,
			// The list is sorted, so choice 0 is europe-west1.
			wantCalls: []string{byName, describe + " --region europe-west1 --format=json"},
		},
		{
			name: "two matches without a terminal", lookup: jsonList(regionalGroup, otherRegional), wantCode: 1,
			wantCalls: []string{byName}, wantText: "web-mig  regional  us-central1",
		},
		{
			name: "a region needs no lookup", args: []string{"--region", "us-central1"},
			wantCalls: []string{describe + " --region us-central1 --format=json"},
		},
		{
			name: "a zone needs no lookup", args: []string{"--zone", "us-central1-b", "--project", "my-project"},
			wantCalls: []string{describe + " --zone us-central1-b --format=json --project my-project"},
		},
		{
			name: "a region and a zone", args: []string{"--region", "us-central1", "--zone", "us-central1-b"}, wantCode: 1, wantText: "exclude each other",
		},
		{
			name: "a name that is not a name", ref: "bad;name", wantCode: 1, wantText: "not a group name",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newGCPEnv(t, route{migList, gcloudOut(tt.lookup)}, route{"compute instance-groups managed describe", gcloudOut(regionalGroup)})
			if tt.terminal {
				e.withTerminal(0)
			}
			ref := cmp.Or(tt.ref, "web-mig")
			args := append([]string{"gcp", "mig", "describe", ref}, tt.args...)

			code, _, errOut := runCLI(t, e.deps, args...)

			if code != tt.wantCode {
				t.Errorf("code = %d, want %d\n%s", code, tt.wantCode, errOut)
			}
			if got := e.calls(); strings.Join(got, "\n") != strings.Join(tt.wantCalls, "\n") {
				t.Errorf("calls =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tt.wantCalls, "\n"))
			}
			if !strings.Contains(errOut, tt.wantText) {
				t.Errorf("stderr = %q, want %q", errOut, tt.wantText)
			}
		})
	}
}

func TestMIGDescribe(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{"compute instance-groups managed describe", gcloudOut(regionalGroup)})

	code, out, errOut := runCLI(t, e.deps, "gcp", "mig", "describe", "web-mig", "--region", "us-central1")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	for _, want := range []string{"NAME", "web-mig", "us-central1", "regional", "web-v2", "true"} {
		if !strings.Contains(out, want) {
			t.Errorf("table has no %q:\n%s", want, out)
		}
	}
}

func TestMIGDescribeJSONIsTheWholeGcloudObject(t *testing.T) {
	t.Parallel()
	group := strings.Replace(regionalGroup, `"status"`, `"fingerprint": "abc", "status"`, 1)
	e := newGCPEnv(t, route{"compute instance-groups managed describe", gcloudOut(group)})

	code, out, errOut := runCLI(t, e.deps, "gcp", "mig", "describe", "web-mig", "--region", "us-central1", "-o", "json")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	if got["fingerprint"] != "abc" || got["name"] != "web-mig" {
		t.Errorf("stdout = %v, want the fields that gcloud gave", got)
	}
}

func TestMIGActionArgs(t *testing.T) {
	t.Parallel()
	const action = "gcloud compute instance-groups managed rolling-action"
	const wait = "gcloud compute instance-groups managed wait-until web-mig --stable"
	tests := []callCase{
		{"recreate a regional group", []string{"recreate", "web-mig", "--region", "us-central1"}, []string{action + " replace web-mig --region us-central1"}},
		{"restart a regional group", []string{"restart", "web-mig", "--region", "us-central1"}, []string{action + " restart web-mig --region us-central1"}},
		{"recreate a zonal group", []string{"recreate", "web-mig", "--zone", "us-central1-b"}, []string{action + " replace web-mig --zone us-central1-b"}},
		{"restart with a project", []string{"restart", "web-mig", "--zone", "us-central1-b", "--project", "my-project"}, []string{action + " restart web-mig --zone us-central1-b --project my-project"}},
		{"recreate and wait, regional", []string{"recreate", "web-mig", "--region", "us-central1", "--wait"},
			[]string{action + " replace web-mig --region us-central1", wait + " --region us-central1"}},
		{"restart and wait, zonal", []string{"restart", "web-mig", "--zone", "us-central1-b", "--wait", "--project", "my-project"},
			[]string{action + " restart web-mig --zone us-central1-b --project my-project", wait + " --zone us-central1-b --project my-project"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			wantCallsWithYes(t, "compute instance-groups managed", []string{"gcp", "mig"}, tt.args, tt.want)
		})
	}
}

func TestMIGActionFindsTheLocationThenActs(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t,
		route{migList, gcloudOut(jsonList(zonalGroup))},
		route{"compute instance-groups managed rolling-action", gcloudOut("")},
	)

	code, _, errOut := runCLI(t, e.deps, "gcp", "mig", "recreate", "batch-mig", "--yes")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	want := []string{
		"gcloud compute instance-groups managed list --filter name=batch-mig --format=json",
		"gcloud compute instance-groups managed rolling-action replace batch-mig --zone us-central1-b",
	}
	if got := e.calls(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("calls =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestMIGActionWithoutATerminalOrYesChangesNothing(t *testing.T) {
	t.Parallel()
	wantNothingWithoutYes(t, "compute instance-groups managed", []string{"gcp", "mig"}, []string{"recreate", "restart"}, []string{"web-mig", "--region", "us-central1"})
}

func TestMIGActionWithTwoMatchesWithoutATerminalChangesNothing(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{migList, gcloudOut(jsonList(regionalGroup, otherRegional))})

	code, _, errOut := runCLI(t, e.deps, "gcp", "mig", "restart", "web-mig", "--yes")

	if code != 1 || !strings.Contains(errOut, "web-mig  regional  europe-west1") || len(e.calls()) != 1 {
		t.Errorf("code = %d, stderr = %q, calls = %q", code, errOut, e.calls())
	}
}

func TestMIGActionJSONHasOnlyJSONOnStdout(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{"compute instance-groups managed", gcloudOut("Updated [web-mig].\n")})

	code, out, errOut := runCLI(t, e.deps, "gcp", "mig", "restart", "web-mig", "--region", "us-central1", "--wait", "--yes", "-o", "json", "--verbose")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	var got migAction
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("stdout is not only JSON: %v\n%s", err, out)
	}
	want := migAction{Group: "web-mig", Scope: "regional", Location: "us-central1", Action: "restart", Waited: true}
	if got != want {
		t.Errorf("result = %+v, want %+v", got, want)
	}
	if !strings.Contains(errOut, "Updated [web-mig].") || !strings.Contains(errOut, "Waiting until web-mig is stable") {
		t.Errorf("stderr = %q, want the gcloud output and the progress line", errOut)
	}
}

func TestMIGActionFailureOfTheActionSkipsTheWait(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t,
		route{"compute instance-groups managed rolling-action", run.Result{Code: 1, Stderr: "ERROR: permission denied"}},
		route{"compute instance-groups managed wait-until", gcloudOut("")},
	)

	code, out, errOut := runCLI(t, e.deps, "gcp", "mig", "recreate", "web-mig", "--region", "us-central1", "--wait", "--yes")

	if code != 1 || out != "" || len(e.calls()) != 1 {
		t.Errorf("code = %d, stdout = %q, calls = %q; want 1, nothing, and no wait", code, out, e.calls())
	}
	if !strings.Contains(errOut, "permission denied") {
		t.Errorf("stderr = %q, want the gcloud message", errOut)
	}
}

func TestMIGWaitFailureFailsTheCommand(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t,
		route{"compute instance-groups managed rolling-action", gcloudOut("")},
		route{"compute instance-groups managed wait-until", run.Result{Code: 3}},
	)

	code, out, _ := runCLI(t, e.deps, "gcp", "mig", "restart", "web-mig", "--region", "us-central1", "--wait", "--yes")

	if code != 3 || out != "" {
		t.Errorf("code = %d, stdout = %q; want the code of gcloud and no result", code, out)
	}
}

func TestMIGWaitHasNoDeadline(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t)
	e.runner.Handle = func(ctx context.Context, c run.Cmd) run.Result {
		if strings.Contains(strings.Join(c.Args, " "), "wait-until") {
			if _, ok := ctx.Deadline(); ok {
				t.Error("wait-until has a deadline, want only Ctrl+C to stop it")
			}
		}
		return run.Result{}
	}

	code, _, errOut := runCLI(t, e.deps, "gcp", "mig", "restart", "web-mig", "--region", "us-central1", "--wait", "--yes", "--timeout", "1s")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
}

func TestMIGACallThatHangsEndsAtTheTimeout(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t)
	e.runner.Handle = func(ctx context.Context, _ run.Cmd) run.Result {
		<-ctx.Done()
		return run.Result{Err: ctx.Err()}
	}

	code, _, errOut := runCLI(t, e.deps, "gcp", "mig", "ls", "--timeout", "50ms")

	if code != 1 || !strings.Contains(errOut, "timed out after 50ms") {
		t.Errorf("code = %d, stderr = %q; want 1 and a clear timeout", code, errOut)
	}
}

func TestRollingWordsAreFixedForEachAction(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                  string
		words                 migActionWords
		action                rollingAction
		rolling, asked, doing string
	}{
		{"recreate", recreateWords(), actionRecreate, "replace", "Asked gcloud to recreate", "Recreating"},
		{"restart", restartWords(), actionRestart, "restart", "Asked gcloud to restart", "Restarting"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.words.Action != tc.action || string(tc.action) != tc.name {
				t.Errorf("Action = %q, want %q", tc.words.Action, tc.action)
			}
			if tc.words.Rolling != tc.rolling || tc.words.Asked != tc.asked || tc.words.Doing != tc.doing {
				t.Errorf("words = %+v, want gcloud word %q, asked %q, doing %q", tc.words, tc.rolling, tc.asked, tc.doing)
			}
		})
	}
}
