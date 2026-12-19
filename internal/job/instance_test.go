package job_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
)

// adr0012 is the JSON of one instance as ADR 0012 fixes it. The test pins the
// field names and the time format.
const adr0012 = `[{"cloud":"aws","name":"my-instance","id":"i-0123456789abcdef0","state":"running",
  "type":"t3.micro","private_ip":"10.0.1.5","public_ip":"203.0.113.7",
  "zone":"us-east-1a","created":"2026-01-05T10:00:00Z","labels":{"env":"dev"}}]`

func TestInstanceJSONHasTheShapeOfADR0012(t *testing.T) {
	t.Parallel()
	in := []job.Instance{{
		Cloud: "aws", Name: "my-instance", ID: "i-0123456789abcdef0", State: job.StateRunning,
		Type: "t3.micro", PrivateIP: "10.0.1.5", PublicIP: "203.0.113.7", Zone: "us-east-1a",
		Created: time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC), Labels: map[string]string{"env": "dev"},
	}}

	got, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}

	assertSameJSON(t, string(got), adr0012)
}

func TestInstanceJSONReadsBackTheSameValue(t *testing.T) {
	t.Parallel()
	var list []job.Instance
	if err := json.Unmarshal([]byte(adr0012), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].State != job.StateRunning || list[0].Labels["env"] != "dev" {
		t.Fatalf("decoded = %+v", list)
	}
}

func TestInstanceWithoutLabelsPrintsAnEmptyObject(t *testing.T) {
	t.Parallel()

	got, err := json.Marshal(job.Instance{Name: "my-instance"})
	if err != nil {
		t.Fatal(err)
	}

	var m map[string]any
	if err := json.Unmarshal(got, &m); err != nil {
		t.Fatal(err)
	}
	labels, ok := m["labels"].(map[string]any)
	if !ok || len(labels) != 0 {
		t.Errorf("labels = %#v, want {}", m["labels"])
	}
}

func TestInstanceLabel(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   job.Instance
		want string
	}{
		{"name, ID, zone, state", job.Instance{Name: "my-instance", ID: "i-0123456789abcdef0", Zone: "us-east-1a", State: job.StateRunning}, "my-instance (i-0123456789abcdef0, us-east-1a, running)"},
		{"no name", job.Instance{ID: "i-0123456789abcdef0", Zone: "us-east-1a", State: job.StateStopped}, "i-0123456789abcdef0 (us-east-1a, stopped)"},
		{"no zone", job.Instance{Name: "my-instance", ID: "i-0123456789abcdef0", State: job.StatePending}, "my-instance (i-0123456789abcdef0, pending)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.in.Label(); got != tt.want {
				t.Errorf("Label = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestParseStateAcceptsOnlyTheFiveWords(t *testing.T) {
	t.Parallel()
	for _, w := range []string{"pending", "running", "stopping", "stopped", "terminated"} {
		t.Run("accepts "+w, func(t *testing.T) {
			if s, ok := job.ParseState(w); !ok || string(s) != w {
				t.Errorf("ParseState(%q) = %q, %v", w, s, ok)
			}
		})
	}
	for _, w := range []string{"", "TERMINATED", "shutting-down", "stop"} {
		t.Run("refuses "+w, func(t *testing.T) {
			if _, ok := job.ParseState(w); ok {
				t.Errorf("ParseState(%q) is ok, want not", w)
			}
		})
	}
}

func assertSameJSON(t *testing.T, got, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal([]byte(got), &g); err != nil {
		t.Fatalf("got is not JSON: %v\n%s", err, got)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("want is not JSON: %v", err)
	}
	gb, _ := json.Marshal(g)
	wb, _ := json.Marshal(w)
	if string(gb) != string(wb) {
		t.Errorf("JSON differs\n got: %s\nwant: %s", gb, wb)
	}
}
