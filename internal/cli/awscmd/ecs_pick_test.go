package awscmd

import (
	"slices"
	"strings"
	"testing"
)

func TestABareECSFlagShowsAPickList(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		// A bare -c skips CK_ECS_CLUSTER and lists the clusters.
		{"cluster", []string{"exec", "-c", "--task", "t1", "--container", "app"}, "--cluster my-cluster --task t1"},
		// A bare --task before another flag lists the tasks.
		{"task", []string{"exec", "-c", "my-cluster", "-s", "web", "--task", "--container", "app"}, "--task t1 --container app"},
		{"container", []string{"exec", "-c", "my-cluster", "--task", "t1", "--container"}, "--task t1 --container app"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newECSEnv(t)
			e.ecs.clusters = []string{"env-cluster", "my-cluster"}
			e.env["CK_ECS_CLUSTER"] = "env-cluster"
			e.withTerminal(1)
			if tt.name != "cluster" {
				e.withTerminal(0)
			}

			code, out, errOut := runCLI(t, e.deps, append(append([]string{"aws", "ecs"}, tt.args...), "--explain")...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			if !strings.Contains(out, tt.want) {
				t.Errorf("stdout = %q, want %q", out, tt.want)
			}
			if tt.name == "cluster" && (len(e.picked) == 0 || !slices.Contains(e.picked[0], "env-cluster")) {
				t.Errorf("picked = %q, want the list of clusters", e.picked)
			}
		})
	}
}
