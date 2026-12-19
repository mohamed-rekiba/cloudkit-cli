package gcpcmd

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

func gcpDeps(r *run.Fake, env map[string]string) Deps {
	return app.Deps{Runner: r, Getenv: func(k string) string { return env[k] }}
}

func TestPassThroughRunsGcloudWithTheVariablesOfTheSession(t *testing.T) {
	t.Parallel()
	r := &run.Fake{Handle: func(context.Context, run.Cmd) run.Result { return run.Result{Code: 5} }}
	deps := gcpDeps(r, map[string]string{"CLOUDSDK_ACTIVE_CONFIG_NAME": "my-config", "GCLOUD_PROJECT": "my-project"})

	code, _, _ := runCLI(t, deps, "gcp", "projects", "list", "--limit", "3")

	calls := r.Calls()
	if len(calls) != 1 || calls[0].Name != "gcloud" || !slices.Equal(calls[0].Args, []string{"projects", "list", "--limit", "3"}) {
		t.Fatalf("calls = %v, want gcloud projects list --limit 3", calls)
	}
	if got := strings.Join(calls[0].Env, " "); !strings.Contains(got, "CLOUDSDK_ACTIVE_CONFIG_NAME=my-config") || !strings.Contains(got, "GCLOUD_PROJECT=my-project") {
		t.Errorf("env = %q, want the configuration and the project", got)
	}
	if code != 5 {
		t.Errorf("code = %d, want the exit code of gcloud", code)
	}
}

func TestACommandOfCkWinsOverGcloud(t *testing.T) {
	t.Parallel()
	r := &run.Fake{}

	runCLI(t, gcpDeps(r, nil), "gcp", "gce", "--help")

	if calls := r.Calls(); len(calls) != 0 {
		t.Errorf("calls = %v, want none: gce is a command of ck", calls)
	}
}

func TestExecRunsAProgramWithTheGCPSession(t *testing.T) {
	t.Parallel()
	r := &run.Fake{}
	deps := gcpDeps(r, map[string]string{"CLOUDSDK_ACTIVE_CONFIG_NAME": "my-config"})

	code, _, errOut := runCLI(t, deps, "gcp", "exec", "--", "terraform", "apply")

	calls := r.Calls()
	if code != 0 || len(calls) != 1 || calls[0].Name != "terraform" || !slices.Contains(calls[0].Env, "CLOUDSDK_ACTIVE_CONFIG_NAME=my-config") {
		t.Errorf("code = %d, calls = %v, stderr = %q", code, calls, errOut)
	}
}

func TestPassThroughWithoutGcloudNamesTheInstall(t *testing.T) {
	t.Parallel()
	r := &run.Fake{Missing: []string{"gcloud"}}

	code, _, errOut := runCLI(t, gcpDeps(r, nil), "gcp", "projects", "list")

	if code != 1 || !strings.Contains(errOut, "gcloud is not installed") || !strings.Contains(errOut, "Google Cloud CLI") {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
}

func TestCompletionOfAPassThroughCommandAsksGcloud(t *testing.T) {
	t.Parallel()
	r := &run.Fake{Handle: func(_ context.Context, c run.Cmd) run.Result {
		if c.Name == "sh" && slices.Equal(c.Args[2:], []string{"sh", "gcloud projects l", "17"}) {
			return run.Result{Stdout: "list\n"}
		}
		return run.Result{Code: 1}
	}}

	got, _, _ := complete(t, gcpDeps(r, nil), "gcp", "projects", "l")

	assertValues(t, got, "list")
}
