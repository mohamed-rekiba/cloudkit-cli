package gcpcmd

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/gcp"
)

const listInstances = "compute instance-groups managed list-instances"

// migInstancesJSON is two instances in the shape of gcloud --format=json.
// The second one has no health check and is still being created.
const migInstancesJSON = `[
  {"instance": "https://www.googleapis.com/compute/v1/projects/my-project/zones/us-central1-a/instances/web-mig-abcd",
   "instanceStatus": "RUNNING", "currentAction": "NONE",
   "instanceHealth": [{"detailedHealthState": "HEALTHY", "healthCheck": "https://example.invalid/hc"}],
   "version": {"instanceTemplate": "https://www.googleapis.com/compute/v1/projects/my-project/global/instanceTemplates/web-v2", "name": "primary"}},
  {"instance": "https://www.googleapis.com/compute/v1/projects/my-project/zones/us-central1-b/instances/web-mig-efgh",
   "currentAction": "CREATING"}
]`

func TestMIGInstancesShowsATable(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{listInstances, gcloudOut(migInstancesJSON)})

	code, out, errOut := runCLI(t, e.deps, "gcp", "mig", "instances", "web-mig", "--region", "us-central1", "--project", "my-project")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 {
		t.Fatalf("want a header and 2 rows:\n%s", out)
	}
	for _, col := range []string{"NAME", "STATUS", "HEALTH", "ACTION", "TEMPLATE"} {
		if !strings.Contains(lines[0], col) {
			t.Errorf("header %q has no %s", lines[0], col)
		}
	}
	for i, want := range []string{"web-mig-abcd RUNNING HEALTHY NONE web-v2", "web-mig-efgh - - CREATING -"} {
		if got := strings.Join(strings.Fields(lines[i+1]), " "); got != want {
			t.Errorf("row %d = %q, want %q", i, got, want)
		}
	}
	wantCall := "gcloud compute instance-groups managed list-instances web-mig --region us-central1 --format=json --project my-project"
	if got := e.calls(); len(got) != 1 || got[0] != wantCall {
		t.Errorf("calls = %q, want %q", got, wantCall)
	}
}

func TestMIGInstancesJSONHasOnlyJSONOnStdout(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{listInstances, gcloudOut(migInstancesJSON)})

	code, out, errOut := runCLI(t, e.deps, "gcp", "mig", "instances", "web-mig", "--zone", "us-central1-a", "-o", "json")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	var got []gcp.GroupInstance
	if err := json.Unmarshal([]byte(out), &got); err != nil || len(got) != 2 {
		t.Fatalf("stdout = %q, err = %v; want two instances as JSON", out, err)
	}
	want := gcp.GroupInstance{Name: "web-mig-abcd", Status: "RUNNING", Health: "HEALTHY", Action: "NONE", Template: "web-v2"}
	if got[0] != want {
		t.Errorf("first = %+v, want %+v", got[0], want)
	}
	if got := e.calls(); len(got) != 1 || !strings.Contains(got[0], "web-mig --zone us-central1-a") {
		t.Errorf("calls = %q, want one call with the zone", got)
	}
}

func TestMIGInstancesFindsTheLocation(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t,
		route{migList, gcloudOut(jsonList(zonalGroup))},
		route{listInstances, gcloudOut("[]")},
	)

	code, _, errOut := runCLI(t, e.deps, "gcp", "mig", "instances", "batch-mig")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	want := []string{
		"gcloud compute instance-groups managed list --filter name=batch-mig --format=json",
		"gcloud compute instance-groups managed list-instances batch-mig --zone us-central1-b --format=json",
	}
	if got := e.calls(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("calls =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestMIGInstancesWithTwoMatchesWithoutATerminalFails(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{migList, gcloudOut(jsonList(regionalGroup, otherRegional))})

	code, _, errOut := runCLI(t, e.deps, "gcp", "mig", "instances", "web-mig")

	if code != 1 || !strings.Contains(errOut, "web-mig  regional  europe-west1") || len(e.calls()) != 1 {
		t.Errorf("code = %d, stderr = %q, calls = %q", code, errOut, e.calls())
	}
}

func TestMIGInstancesWithTwoMatchesAsksWhichOne(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t,
		route{migList, gcloudOut(jsonList(regionalGroup, otherRegional))},
		route{listInstances, gcloudOut("[]")},
	)
	e.withTerminal(0)

	code, _, errOut := runCLI(t, e.deps, "gcp", "mig", "instances", "web-mig")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	// Sorting by name, then location, puts europe-west1 at choice 0.
	if got := e.calls(); len(got) != 2 || !strings.Contains(got[1], "--region europe-west1") {
		t.Errorf("calls = %q, want a call for europe-west1", got)
	}
}
