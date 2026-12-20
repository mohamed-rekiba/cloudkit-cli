package awscmd

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
)

func TestCompleteAWSProfilesFromTheConfigFile(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO, cfgProdSSO, cfgKeys)
	all := []string{"dev-sso", "prod-sso", "static-keys"}
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{"session lists every profile", []string{"aws", "session", ""}, all},
		{"switch lists every profile", []string{"aws", "switch", ""}, all},
		{"login lists every profile", []string{"aws", "login", ""}, all},
		{"the prefix filters", []string{"aws", "switch", "dev"}, []string{"dev-sso"}},
		{"the --profile flag takes the same names, on any aws command", []string{"aws", "ec2", "ls", "--profile", "p"}, []string{"prod-sso"}},
		{"a second argument has no values", []string{"aws", "switch", "dev-sso", ""}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, directive, _ := complete(t, w.deps, tt.args...)
			assertValues(t, got, tt.want...)
			if directive != noFileComp {
				t.Errorf("directive = %q, want %q", directive, noFileComp)
			}
		})
	}
}

func TestCompleteAWSProfilesWithNoConfigFileGivesNoValues(t *testing.T) {
	t.Parallel()
	w := newWorld(t) // no profiles in the config

	got, directive, _ := complete(t, w.deps, "aws", "session", "")

	assertValues(t, got)
	if directive != noFileComp {
		t.Errorf("directive = %q, want %q", directive, noFileComp)
	}
}

func TestCompleteAWSRegions(t *testing.T) {
	t.Parallel()
	deps := Deps{}

	got, directive, _ := complete(t, deps, "aws", "region", "eu-west")
	assertValues(t, got, "eu-west-1", "eu-west-2", "eu-west-3")
	if directive != noFileComp {
		t.Errorf("directive = %q, want %q", directive, noFileComp)
	}
	got, _, _ = complete(t, deps, "aws", "ecs", "clusters", "--region", "us-west")
	assertValues(t, got, "us-west-1", "us-west-2")
	got, _, _ = complete(t, deps, "aws", "region", "us-east-1", "")
	assertValues(t, got)
}

func TestCompleteEC2InstanceNamesAndIDs(t *testing.T) {
	t.Parallel()
	e := newEC2Env(t,
		instance("web", "i-0123456789abcdef0", "running"),
		instance("db", "i-0fedcba9876543210", "stopped"),
		instance("", "i-0aaaaaaaaaaaaaaaa", "running"),
	)
	all := []string{"web", "db", "i-0123456789abcdef0", "i-0fedcba9876543210", "i-0aaaaaaaaaaaaaaaa"}
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{"start lists every instance", []string{"aws", "ec2", "start", ""}, all},
		{"stop lists every instance", []string{"aws", "ec2", "stop", ""}, all},
		{"restart lists every instance", []string{"aws", "ec2", "restart", ""}, all},
		{"ssh lists every instance", []string{"aws", "ec2", "ssh", ""}, all},
		{"port-forward lists every instance", []string{"aws", "ec2", "port-forward", ""}, all},
		{"a prefix of a name", []string{"aws", "ec2", "start", "w"}, []string{"web"}},
		{"a prefix of an ID", []string{"aws", "ec2", "start", "i-0f"}, []string{"i-0fedcba9876543210"}},
		{"only the first argument is an instance", []string{"aws", "ec2", "start", "web", ""}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, directive, _ := complete(t, e.deps, tt.args...)
			assertValues(t, got, tt.want...)
			if directive != noFileComp {
				t.Errorf("directive = %q, want %q", directive, noFileComp)
			}
		})
	}
}

func TestCompleteEC2UsesTheProfileAndRegionOfTheLine(t *testing.T) {
	t.Parallel()
	e := newEC2Env(t, instance("web", "i-0123456789abcdef0", "running"))

	complete(t, e.deps, "aws", "ec2", "ssh", "--profile", "my-profile", "--region", "eu-west-1", "")

	want := aws.Target{Profile: "my-profile", Region: "eu-west-1"}
	if len(e.targets) != 1 || e.targets[0] != want {
		t.Errorf("targets = %v, want [%v]", e.targets, want)
	}
}

func TestCompleteEC2ErrorGivesNoValuesAndNoMessage(t *testing.T) {
	t.Parallel()
	e := newEC2Env(t)
	e.deps.AWSConnect = func(context.Context, aws.Target) (*aws.API, error) {
		return nil, errors.New("the SSO session has expired: secret-detail")
	}

	got, directive, out := complete(t, e.deps, "aws", "ec2", "start", "")

	assertValues(t, got)
	if directive != noFileComp {
		t.Errorf("directive = %q, want %q", directive, noFileComp)
	}
	if strings.Contains(out, "expired") || strings.Contains(out, "secret-detail") {
		t.Errorf("stdout = %q, want no error text in the completion stream", out)
	}
}

func TestCompleteEC2CallThatHangsEndsAtTheTimeout(t *testing.T) {
	t.Parallel()
	e := newEC2Env(t)
	e.deps.AWSConnect = func(context.Context, aws.Target) (*aws.API, error) {
		return &aws.API{EC2: &hangingEC2{}}, nil
	}

	start := time.Now()
	got, directive, _ := complete(t, e.deps, "aws", "ec2", "start", "--timeout", "50ms", "")

	assertValues(t, got)
	if directive != noFileComp {
		t.Errorf("directive = %q, want %q", directive, noFileComp)
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("the completion took %v, want it to end at the timeout", time.Since(start))
	}
}

func TestCompleteECSClustersServicesAndTasks(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	e.ecs.clusters = []string{"my-cluster", "other"}
	e.ecs.services["my-cluster"] = []string{"web", "worker"}
	e.ecs.tasks = append(e.ecs.tasks, ecsTask("t2", "worker", ecsContainer("job", "RUNNING")))
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{"the clusters", []string{"aws", "ecs", "describe", "-c", ""}, []string{"my-cluster", "other"}},
		{"the clusters with a prefix", []string{"aws", "ecs", "describe", "--cluster", "o"}, []string{"other"}},
		{"the services of the cluster on the line", []string{"aws", "ecs", "exec", "-c", "my-cluster", "-s", ""}, []string{"web", "worker"}},
		{"the services with a prefix", []string{"aws", "ecs", "exec", "-c", "my-cluster", "-s", "wo"}, []string{"worker"}},
		{"the tasks of the service, when the command has -s", []string{"aws", "ecs", "exec", "-c", "my-cluster", "-s", "worker", "--task", ""}, []string{"t2"}},
		{"the tasks of the cluster, for logs with no -s", []string{"aws", "ecs", "logs", "-c", "my-cluster", "--task", ""}, []string{"t1", "t2"}},
		{"ecs stop has no -s: the tasks of the cluster", []string{"aws", "ecs", "stop", "-c", "my-cluster", "--task", ""}, []string{"t1", "t2"}},
		{"ecs task has no -s: the tasks of the cluster", []string{"aws", "ecs", "task", "-c", "my-cluster", "--task", ""}, []string{"t1", "t2"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, directive, _ := complete(t, e.deps, tt.args...)
			assertValues(t, got, tt.want...)
			if directive != noFileComp {
				t.Errorf("directive = %q, want %q", directive, noFileComp)
			}
		})
	}
}

func TestCompleteECSUsesTheEnvironmentAndTheSavedContext(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	e.ecs.services["my-cluster"] = []string{"web", "worker"}
	e.ecs.services["other"] = []string{"batch"}

	got, _, _ := complete(t, e.deps, "aws", "ecs", "describe", "-s", "")
	assertValues(t, got)

	e.save(t, "default", "my-cluster", "worker")
	got, _, _ = complete(t, e.deps, "aws", "ecs", "describe", "-s", "")
	assertValues(t, got, "web", "worker")

	e.env["CK_ECS_CLUSTER"] = "other"
	got, _, _ = complete(t, e.deps, "aws", "ecs", "describe", "-s", "")
	assertValues(t, got, "batch")

	// A saved service name counts only for the cluster that saved it.
	e.ecs.tasks = append(e.ecs.tasks, ecsTask("t3", "worker", ecsContainer("app", "RUNNING")))
	delete(e.env, "CK_ECS_CLUSTER")
	got, _, _ = complete(t, e.deps, "aws", "ecs", "exec", "--task", "")
	assertValues(t, got, "t3")
}

func TestCompleteECSUseTakesAClusterThenAService(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	e.ecs.clusters = []string{"my-cluster", "other"}
	e.ecs.services["my-cluster"] = []string{"web", "worker"}

	got, _, _ := complete(t, e.deps, "aws", "ecs", "use", "")
	assertValues(t, got, "my-cluster", "other")
	got, _, _ = complete(t, e.deps, "aws", "ecs", "use", "my-cluster", "")
	assertValues(t, got, "web", "worker")
	got, _, _ = complete(t, e.deps, "aws", "ecs", "use", "my-cluster", "web", "")
	assertValues(t, got)
}

func TestCompleteECSErrorGivesNoValues(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	e.deps.AWSConnect = func(context.Context, aws.Target) (*aws.API, error) {
		return nil, errors.New("no credentials")
	}

	got, directive, out := complete(t, e.deps, "aws", "ecs", "describe", "-c", "")

	assertValues(t, got)
	if directive != noFileComp || strings.Contains(out, "credentials") {
		t.Errorf("directive = %q, stdout = %q; want no values, no file names, and no message", directive, out)
	}
}

func TestCompleteECSCallThatHangsEndsAtTheTimeout(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	e.ecs.hang = true

	start := time.Now()
	got, _, _ := complete(t, e.deps, "aws", "ecs", "describe", "--timeout", "50ms", "-c", "")

	assertValues(t, got)
	if time.Since(start) > 3*time.Second {
		t.Errorf("the completion took %v, want it to end at the timeout", time.Since(start))
	}
}

func TestSyncPathsKeepFileCompletion(t *testing.T) {
	t.Parallel()
	e := newEC2Env(t)

	_, directive, _ := complete(t, e.deps, "aws", "ec2", "sync", "")

	// Directive 0 lets the shell fall back to file names.
	if directive != ":0" {
		t.Errorf("directive = %q, want :0", directive)
	}
}
