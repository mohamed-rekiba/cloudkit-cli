package gcpcmd

import (
	"strings"
	"testing"
)

func TestGCEExplainWithAZoneMakesNoCall(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"ssh", []string{"ssh", "web-1", "--zone", "us-central1-a"}, "gcloud compute ssh web-1 --zone us-central1-a"},
		{"port-forward", []string{"port-forward", "web-1", "--zone", "us-central1-a", "--remote", "8080"}, "start-iap-tunnel web-1 8080"},
		{"stop", []string{"stop", "web-1", "--zone", "us-central1-a"}, "gcloud compute instances stop web-1 --zone us-central1-a"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newGCPEnv(t) // no route: any gcloud call fails the test

			code, out, errOut := runCLI(t, e.deps, append(append([]string{"gcp", "gce"}, tt.args...), "--explain")...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			if !strings.Contains(out, tt.want) {
				t.Errorf("stdout = %q, want %q", out, tt.want)
			}
			if calls := e.calls(); len(calls) != 0 {
				t.Errorf("calls = %v, want none", calls)
			}
		})
	}
}

func TestMIGExplainWithALocationMakesNoCall(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"resize", "web-mig", "5", "--region", "us-central1", "--wait"},
		{"restart", "web-mig", "--zone", "us-central1-b"},
		{"recreate", "web-mig", "--region", "us-central1"},
	} {
		t.Run(args[0], func(t *testing.T) {
			t.Parallel()
			e := newGCPEnv(t)

			code, _, errOut := runCLI(t, e.deps, append(append([]string{"gcp", "mig"}, args...), "--explain")...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			if calls := e.calls(); len(calls) != 0 {
				t.Errorf("calls = %v, want none", calls)
			}
		})
	}
}
