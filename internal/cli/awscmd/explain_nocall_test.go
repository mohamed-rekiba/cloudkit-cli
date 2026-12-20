package awscmd

import (
	"context"
	"strings"
	"testing"

	rdstypes "github.com/aws/aws-sdk-go-v2/service/rds/types"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
)

func TestEC2ExplainWithAllPartsGivenMakesNoCall(t *testing.T) {
	t.Parallel()
	const id = "i-0aaaaaaaaaaaaaaa1"
	tests := []struct {
		name string
		args []string
		want string // a part of the shown command or note
	}{
		{"ssh", []string{"ssh", id}, "--target " + id},
		{"port-forward to a host", []string{"port-forward", id, "--host", "db.internal", "--remote", "5432", "--local", "15432"}, `"host":["db.internal"]`},
		{"port-forward to the instance", []string{"port-forward", id, "--remote", "8080"}, "--target " + id},
		{"start", []string{"start", id}, "would start " + id + " with ec2 StartInstances"},
		{"stop", []string{"stop", id}, "would stop " + id + " with ec2 StopInstances"},
		{"restart", []string{"restart", id}, "would restart " + id + " with ec2 RebootInstances"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newEC2Env(t) // an empty fleet: any lookup would find nothing

			code, out, errOut := runCLI(t, e.deps, append(append([]string{"aws", "ec2"}, tt.args...), "--explain")...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			if !strings.Contains(out+errOut, tt.want) {
				t.Errorf("output = %q, want %q", out+errOut, tt.want)
			}
			if len(e.targets) != 0 {
				t.Errorf("connected %d times, want no cloud call", len(e.targets))
			}
			if calls := e.runner.Calls(); len(calls) != 0 {
				t.Errorf("ran %v, want nothing", calls)
			}
		})
	}
}

func TestEC2ExplainWithRDSMakesOnlyTheRDSLookup(t *testing.T) {
	t.Parallel()
	rdb := &fakeRDS{instances: map[string]rdstypes.DBInstance{"my-db": dbInstance(rdsHost, 5432, "available")}}
	e := rdsEnv(t, rdb)
	code, out, errOut := runCLI(t, e.deps, "aws", "ec2", "port-forward", "i-0aaaaaaaaaaaaaaa1", "--rds", "my-db", "--local", "15432", "--explain")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if !strings.Contains(out, rdsHost) {
		t.Errorf("stdout = %q, want the endpoint", out)
	}
	if len(rdb.calls) != 1 {
		t.Errorf("RDS calls = %v, want one lookup", rdb.calls)
	}
	// One connection, which logs in once, so an expired session names the login.
	if len(e.targets) != 1 {
		t.Errorf("connected %d times, want once", len(e.targets))
	}
}

func TestEC2ExplainOfAStoppedInstanceByNameStillPrints(t *testing.T) {
	t.Parallel()
	e := newEC2Env(t, db) // db is stopped

	code, out, errOut := runCLI(t, e.deps, "aws", "ec2", "ssh", "db", "--explain")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if !strings.Contains(out, "--target i-0bbbbbbbbbbbbbbb1") {
		t.Errorf("stdout = %q, want the command: --explain checks no state", out)
	}
}

func TestEC2ExplainNamesTheRDSLookupWhenItFails(t *testing.T) {
	t.Parallel()
	rdb := &fakeRDS{err: context.DeadlineExceeded}
	e := rdsEnv(t, rdb)

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "port-forward", "i-0aaaaaaaaaaaaaaa1", "--rds", "my-db", "--explain")

	if code == 0 || !strings.Contains(errOut, "--host and --remote") {
		t.Errorf("code = %d, stderr = %q; want the way to skip the lookup", code, errOut)
	}
}

func TestECSExplainWithAllPartsGivenMakesNoCall(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		env  map[string]string
		want string
	}{
		{"exec", []string{"exec", "-c", "my-cluster", "--task", "t9", "--container", "app"}, nil, "--cluster my-cluster --task t9 --container app"},
		{"exec, cluster from the environment", []string{"exec", "--task", "t9", "--container", "app"}, map[string]string{"CK_ECS_CLUSTER": "env-cluster"}, "--cluster env-cluster --task t9"},
		{"stop", []string{"stop", "-c", "my-cluster", "--task", "t9"}, nil, "would stop the task t9 in my-cluster with ecs StopTask"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newECSEnv(t) // t9 is not in the fake: a lookup would fail
			for k, v := range tt.env {
				e.env[k] = v
			}
			connects := 0
			inner := e.deps.AWSConnect
			e.deps.AWSConnect = func(ctx context.Context, tg aws.Target) (*aws.API, error) {
				connects++
				return inner(ctx, tg)
			}

			code, out, errOut := runCLI(t, e.deps, append(append([]string{"aws", "ecs"}, tt.args...), "--explain")...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			if !strings.Contains(out+errOut, tt.want) {
				t.Errorf("output = %q, want %q", out+errOut, tt.want)
			}
			if connects != 0 {
				t.Errorf("connected %d times, want no cloud call", connects)
			}
		})
	}
}
