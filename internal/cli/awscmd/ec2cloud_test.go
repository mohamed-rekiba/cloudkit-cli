package awscmd

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
)

func TestEC2MapsTheStatesToTheFiveWordsOfADR0012(t *testing.T) {
	t.Parallel()
	tests := map[string]job.State{
		"pending": job.StatePending, "running": job.StateRunning, "stopping": job.StateStopping,
		"stopped": job.StateStopped, "terminated": job.StateTerminated,
		"shutting-down": job.StateStopping,
	}
	for in, want := range tests {
		t.Run(in, func(t *testing.T) {
			t.Parallel()
			if got := mapState(in); got != want {
				t.Errorf("mapState(%q) = %q, want %q", in, got, want)
			}
		})
	}
}

func TestEC2InstanceMapsToTheNeutralType(t *testing.T) {
	t.Parallel()
	launch := time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)

	got := toJob(aws.Instance{
		Name: "my-instance", ID: "i-0123456789abcdef0", State: "running", Type: "t3.micro",
		PrivateIP: "10.0.1.5", PublicIP: "203.0.113.7", Zone: "us-east-1a", LaunchTime: launch,
		Tags: map[string]string{"env": "dev", "Name": "my-instance"},
	})

	want := job.Instance{
		Cloud: "aws", Name: "my-instance", ID: "i-0123456789abcdef0", State: job.StateRunning, Type: "t3.micro",
		PrivateIP: "10.0.1.5", PublicIP: "203.0.113.7", Zone: "us-east-1a", Created: launch,
		Labels: map[string]string{"env": "dev", "Name": "my-instance"},
	}
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	if string(g) != string(w) {
		t.Errorf("toJob =\n%s\nwant\n%s", g, w)
	}
}

func TestEC2LsJSONHasTheSharedShape(t *testing.T) {
	t.Parallel()
	e := newEC2Env(t, web1)

	code, out, errOut := runCLI(t, e.deps, "aws", "ec2", "ls", "-o", "json")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	var got []map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	for _, key := range []string{"cloud", "name", "id", "state", "type", "private_ip", "public_ip", "zone", "created", "labels"} {
		if _, ok := got[0][key]; !ok {
			t.Errorf("the JSON of an instance has no key %q: %v", key, got[0])
		}
	}
	if got[0]["cloud"] != "aws" || got[0]["state"] != "running" {
		t.Errorf("cloud = %v, state = %v", got[0]["cloud"], got[0]["state"])
	}
}

func TestEC2LsWithNoInstanceHasAnEmptyJSONList(t *testing.T) {
	t.Parallel()
	e := newEC2Env(t, web1)

	code, out, _ := runCLI(t, e.deps, "aws", "ec2", "ls", "--state", "stopped", "-o", "json")

	if code != 0 || out != "[]\n" {
		t.Errorf("code = %d, stdout = %q, want []", code, out)
	}
}
