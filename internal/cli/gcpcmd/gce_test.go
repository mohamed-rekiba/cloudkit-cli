package gcpcmd

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/gcp"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

var (
	webA = instanceJSON("web", "1111", "us-central1-a", "RUNNING", "10.0.0.2", "34.0.0.2", `{"env": "prod"}`)
	webB = instanceJSON("web", "2222", "europe-west1-b", "RUNNING", "10.1.0.2", "", `{"env": "dev"}`)
	dbA  = instanceJSON("db", "3333", "us-central1-a", "TERMINATED", "10.0.0.3", "", `{"env": "prod"}`)
)

const listAll = "compute instances list --format=json"

func TestGCELsShowsATable(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{listAll, gcloudOut(jsonList(webA, dbA))})

	code, out, errOut := runCLI(t, e.deps, "gcp", "gce", "ls")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 {
		t.Fatalf("want a header and 2 rows:\n%s", out)
	}
	for _, col := range []string{"NAME", "ID", "STATE", "TYPE", "PRIVATE IP", "PUBLIC IP", "ZONE", "AGE"} {
		if !strings.Contains(lines[0], col) {
			t.Errorf("header %q has no %s", lines[0], col)
		}
	}
	// Rows come out sorted by name. A stopped instance has no public IP, so that column stays empty.
	if !strings.HasPrefix(lines[1], "db ") || !strings.Contains(lines[1], "stopped") || !strings.Contains(lines[1], "-") {
		t.Errorf("db row = %q", lines[1])
	}
	for _, want := range []string{"web", "1111", "running", "e2-medium", "10.0.0.2", "34.0.0.2", "us-central1-a", "17d"} {
		if !strings.Contains(lines[2], want) {
			t.Errorf("web row = %q, want %q", lines[2], want)
		}
	}
	if got := e.calls(); len(got) != 1 || got[0] != "gcloud "+listAll {
		t.Errorf("calls = %q, want one list call", got)
	}
}

func TestGCELsFilters(t *testing.T) {
	t.Parallel()
	// Sorting is by name first, then zone.
	tests := []struct {
		name string
		args []string
		want []string // instance IDs, in the expected order
	}{
		{"state running", []string{"--state", "running"}, []string{"2222", "1111"}},
		{"state stopped", []string{"--state", "stopped"}, []string{"3333"}},
		{"state terminated is stopped", []string{"--state", "terminated"}, []string{"3333"}},
		{"name regex", []string{"--name", "^w.b$"}, []string{"2222", "1111"}},
		{"name regex with no match", []string{"--name", "^x"}, nil},
		{"one label", []string{"--label", "env=dev"}, []string{"2222"}},
		{"two labels", []string{"--label", "env=prod", "--label", "env=prod"}, []string{"3333", "1111"}},
		{"labels that exclude each other", []string{"--label", "env=prod", "--label", "tier=x"}, nil},
		{"all filters", []string{"--state", "running", "--name", "web", "--label", "env=prod"}, []string{"1111"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newGCPEnv(t, route{listAll, gcloudOut(jsonList(webA, webB, dbA))})

			code, out, errOut := runCLI(t, e.deps, append([]string{"gcp", "gce", "ls", "-o", "json"}, tt.args...)...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			var got []gcp.Instance
			if err := json.Unmarshal([]byte(out), &got); err != nil {
				t.Fatalf("stdout is not JSON: %v\n%s", err, out)
			}
			var ids []string
			for _, i := range got {
				ids = append(ids, i.ID)
			}
			if strings.Join(ids, ",") != strings.Join(tt.want, ",") {
				t.Errorf("ids = %v, want %v", ids, tt.want)
			}
		})
	}
}

func TestGCELsPassesTheProjectAndTheZone(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{"compute instances list", gcloudOut("[]")})

	code, out, errOut := runCLI(t, e.deps, "gcp", "gce", "ls", "--project", "my-project", "--zone", "us-central1-a", "-o", "json")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	want := "gcloud compute instances list --zones us-central1-a --format=json --project my-project"
	if got := e.calls(); len(got) != 1 || got[0] != want {
		t.Errorf("calls = %q, want %q", got, want)
	}
	if strings.TrimSpace(out) != "[]" {
		t.Errorf("stdout = %q, want an empty JSON list", out)
	}
}

func TestGCELsWithABadFlagFails(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"label without a value", []string{"--label", "nokey"}, "k=v"},
		{"bad regex", []string{"--name", "("}, "regular expression"},
		{"unknown state", []string{"--state", "sleepy"}, "not an instance state"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newGCPEnv(t, route{listAll, gcloudOut("[]")})

			code, out, errOut := runCLI(t, e.deps, append([]string{"gcp", "gce", "ls"}, tt.args...)...)

			if code != 1 || !strings.Contains(errOut, tt.want) || out != "" {
				t.Errorf("code = %d, stdout = %q, stderr = %q; want 1 and %q", code, out, errOut, tt.want)
			}
		})
	}
}

func TestGCEZoneLookup(t *testing.T) {
	t.Parallel()
	const byName = "gcloud compute instances list --filter name=web --format=json"
	tests := []struct {
		name      string
		ref       string
		route     string // what the fake lookup call returns
		terminal  bool
		pick      int
		wantCode  int
		wantCalls []string
		wantText  string
	}{
		{
			name: "no match", ref: "web", route: "[]", wantCode: 1,
			wantCalls: []string{byName}, wantText: `no instance named "web"`,
		},
		{
			name: "one match", ref: "web", route: jsonList(webA),
			wantCalls: []string{byName, "gcloud compute ssh web --zone us-central1-a"},
		},
		{
			name: "two matches with a terminal", ref: "web", route: jsonList(webA, webB), terminal: true, pick: 1,
			// Two instances share a name. The zone breaks the tie, so europe-west1-b leads.
			wantCalls: []string{byName, "gcloud compute ssh web --zone us-central1-a"},
		},
		{
			name: "two matches without a terminal", ref: "web", route: jsonList(webA, webB), wantCode: 1,
			wantCalls: []string{byName}, wantText: "web  1111  running  us-central1-a",
		},
		{
			name: "an ID", ref: "1111", route: jsonList(webA),
			wantCalls: []string{"gcloud compute instances list --filter id=1111 --format=json", "gcloud compute ssh web --zone us-central1-a"},
		},
		{
			name: "a name that is not a name", ref: "web;rm", wantCode: 1, wantText: "not an instance name or ID",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newGCPEnv(t, route{"compute instances list", gcloudOut(tt.route)}, route{"compute ssh", gcloudOut("")})
			if tt.terminal {
				e.withTerminal(tt.pick)
			}

			code, _, errOut := runCLI(t, e.deps, "gcp", "gce", "ssh", tt.ref)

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

func TestGCEZoneLookupListShowsEveryMatch(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{"compute instances list", gcloudOut(jsonList(webA, webB))}, route{"compute ssh", gcloudOut("")})
	e.withTerminal(0)

	code, _, errOut := runCLI(t, e.deps, "gcp", "gce", "ssh", "web")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	want := []string{"web  2222  running  europe-west1-b", "web  1111  running  us-central1-a"}
	if strings.Join(e.picked, "|") != strings.Join(want, "|") {
		t.Errorf("list = %q, want %q", e.picked, want)
	}
	if got := e.calls()[1]; got != "gcloud compute ssh web --zone europe-west1-b" {
		t.Errorf("ssh call = %q, want the first choice", got)
	}
}

func TestGCESSHArgs(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"with a zone", []string{"my-instance", "--zone", "us-central1-a"}, "compute ssh my-instance --zone us-central1-a"},
		{"through IAP", []string{"my-instance", "--zone", "us-central1-a", "--iap"}, "compute ssh my-instance --zone us-central1-a --tunnel-through-iap"},
		{"with a command", []string{"my-instance", "--zone", "us-central1-a", "--", "ls", "-la"}, "compute ssh my-instance --zone us-central1-a --command ls -la"},
		{"with everything", []string{"my-instance", "--project", "my-project", "--zone", "us-central1-a", "--iap", "--", "uptime"},
			"compute ssh my-instance --zone us-central1-a --tunnel-through-iap --command uptime --project my-project"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newGCPEnv(t, route{"compute ssh", gcloudOut("")})

			code, _, errOut := runCLI(t, e.deps, append([]string{"gcp", "gce", "ssh"}, tt.args...)...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			calls := e.runner.Calls()
			if len(calls) != 1 {
				t.Fatalf("calls = %q, want one call and no lookup with --zone", e.calls())
			}
			if got := strings.Join(calls[0].Args, " "); got != tt.want {
				t.Errorf("args = %q, want %q", got, tt.want)
			}
			if !calls[0].Foreground {
				t.Error("ssh must run in the foreground, as it owns the terminal")
			}
		})
	}
}

func TestGCESSHKeepsTheCommandAsOneArgument(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{"compute ssh", gcloudOut("")})

	runCLI(t, e.deps, "gcp", "gce", "ssh", "my-instance", "--zone", "us-central1-a", "--", "ls", "/var/log")

	args := e.runner.Calls()[0].Args
	if got := args[len(args)-1]; got != "ls /var/log" {
		t.Errorf("--command value = %q, want one argument", got)
	}
}

func TestGCESSHPassesTheExitCodeOfGcloud(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{"compute ssh", run.Result{Code: 255}})

	code, _, _ := runCLI(t, e.deps, "gcp", "gce", "ssh", "my-instance", "--zone", "us-central1-a")

	if code != 255 {
		t.Errorf("code = %d, want 255", code)
	}
}

func TestGCEACallThatHangsEndsAtTheTimeout(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t)
	e.runner.Handle = func(ctx context.Context, _ run.Cmd) run.Result {
		<-ctx.Done()
		return run.Result{Err: ctx.Err()}
	}

	start := time.Now()
	code, _, errOut := runCLI(t, e.deps, "gcp", "gce", "ls", "--timeout", "50ms")

	if code != 1 || !strings.Contains(errOut, "timed out after 50ms") {
		t.Errorf("code = %d, stderr = %q; want 1 and a clear timeout", code, errOut)
	}
	if time.Since(start) > 5*time.Second {
		t.Errorf("the call took %v, want it to end at the timeout", time.Since(start))
	}
}

// TestGCEWrongCommandLineMakesNoCall checks the errors of the command line
// that Cloud Kit finds before it calls gcloud.
func TestGCEWrongCommandLineMakesNoCall(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"ssh command without the dash", []string{"gcp", "gce", "ssh", "my-instance", "uptime"}, "after --"},
		{"scp is an unknown command", []string{"gcp", "gce", "scp", "./a", "web:/a"}, `unknown command "scp"`},
		{"mig ls with a region and a zone", []string{"gcp", "mig", "ls", "--region", "us-central1", "--zone", "us-central1-b"}, "exclude each other"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newGCPEnv(t)

			code, _, errOut := runCLI(t, e.deps, tt.args...)

			if code != 1 || !strings.Contains(errOut, tt.want) || len(e.calls()) != 0 {
				t.Errorf("code = %d, stderr = %q, calls = %q; want 1, %q, and no call", code, errOut, e.calls(), tt.want)
			}
		})
	}
}

// TestGCEWithoutGcloudFailsWithTheInstallHint checks that each command that
// calls gcloud names the fix when the tool is missing.
func TestGCEWithoutGcloudFailsWithTheInstallHint(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"ls", []string{"gcp", "gce", "ls"}, "gcloud is not installed"},
		{"tunnel", []string{"gcp", "gce", "tunnel"}, run.GCloud.Hint},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newGCPEnv(t)
			e.runner.Missing = []string{"gcloud"}

			code, _, errOut := runCLI(t, e.deps, tt.args...)

			if code != 1 || !strings.Contains(errOut, tt.want) {
				t.Errorf("code = %d, stderr = %q; want 1 and %q", code, errOut, tt.want)
			}
		})
	}
}
