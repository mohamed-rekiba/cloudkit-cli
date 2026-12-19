package gcpcmd

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

// gcpConfig is one configuration in the shape of gcloud --format=json.
func gcpConfig(name string, active bool, account, project, region, zone string) string {
	core := "{}"
	if account != "" || project != "" {
		core = fmt.Sprintf(`{"account": %q, "project": %q}`, account, project)
	}
	compute := "{}"
	if region != "" || zone != "" {
		compute = fmt.Sprintf(`{"region": %q, "zone": %q}`, region, zone)
	}
	return fmt.Sprintf(`{"name": %q, "is_active": %t, "properties": {"core": %s, "compute": %s}}`, name, active, core, compute)
}

// gcpWorld is a fake gcloud with configurations and a login state.
type gcpWorld struct {
	t       *testing.T
	deps    Deps
	r       *run.Fake
	mu      sync.Mutex
	configs []string // JSON of each gcloud configuration
	// valid is true while the fake token command succeeds. A login sets it
	// again, unless loginFails is set.
	valid      bool
	loginFails bool
	// afterLogin is the configuration list after a login, because gcloud
	// auth login writes the account.
	afterLogin []string
	// relistErr makes the list fail after a login.
	relistErr error
	picked    []string // options of each pick list that ck showed
	pick      int
	logins    []run.Cmd
	tokens    []run.Cmd
}

func newGCPWorld(t *testing.T, configs ...string) *gcpWorld {
	t.Helper()
	w := &gcpWorld{t: t, configs: configs, valid: true}
	w.r = &run.Fake{Handle: w.handle}
	w.deps = Deps{Runner: w.r}
	return w
}

func (w *gcpWorld) terminal() {
	w.deps.Terminal = true
	w.deps.Select = func(_ context.Context, _ string, options []string) (int, error) {
		w.picked = append(w.picked, options...)
		return w.pick, nil
	}
}

func (w *gcpWorld) handle(_ context.Context, c run.Cmd) run.Result {
	w.mu.Lock()
	defer w.mu.Unlock()
	args := strings.Join(c.Args, " ")
	switch {
	case args == "config configurations list --format=json":
		if len(w.logins) > 0 && w.relistErr != nil {
			return run.Result{Err: w.relistErr}
		}
		return run.Result{Stdout: "[" + strings.Join(w.configs, ",") + "]"}
	case strings.HasPrefix(args, "config configurations activate "):
		return run.Result{}
	case args == "auth print-access-token":
		w.tokens = append(w.tokens, c)
		if !w.valid {
			return run.Result{Code: 1, Stderr: "ERROR: There was a problem refreshing your current auth tokens"}
		}
		return run.Result{Stdout: "fake-token-never-printed\n"}
	case args == "auth login":
		w.logins = append(w.logins, c)
		if w.loginFails {
			return run.Result{Code: 1}
		}
		w.valid = true
		if w.afterLogin != nil {
			w.configs = w.afterLogin
		}
		return run.Result{}
	}
	w.t.Errorf("no route for: gcloud %s", args)
	return run.Result{Code: 1}
}

func (w *gcpWorld) run(args ...string) (int, string, string) {
	w.t.Helper()
	return runCLI(w.t, w.deps, args...)
}

func TestGCPSessionWithOneConfigurationPicksItAndShowsTheTable(t *testing.T) {
	t.Parallel()
	w := newGCPWorld(t, gcpConfig("dev", true, "me@example.com", "my-project", "us-central1", "us-central1-a"))

	code, out, errOut := w.run("gcp", "session")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	for key, want := range map[string]string{"Configuration": "dev", "Account": "me@example.com", "Project": "my-project", "Region": "us-central1", "Zone": "us-central1-a"} {
		if got := tableValue(out, key); got != want {
			t.Errorf("%s = %q, want %q\n%s", key, got, want, out)
		}
	}
	if !strings.Contains(errOut, "Using the only configuration: dev") {
		t.Errorf("stderr = %q, want the note about the auto-pick", errOut)
	}
	if !strings.Contains(errOut, "The shell is unchanged") {
		t.Errorf("stderr = %q, want the hint for the prompt hook", errOut)
	}
	if len(w.logins) != 0 {
		t.Error("gcloud auth login ran with a valid token")
	}
}

func TestGCPSessionTableLeavesOutRegionAndZoneWhenUnset(t *testing.T) {
	t.Parallel()
	w := newGCPWorld(t, gcpConfig("dev", true, "me@example.com", "", "", ""))

	_, out, _ := w.run("gcp", "session")

	if strings.Contains(out, "Region") || strings.Contains(out, "Zone") {
		t.Errorf("the table has a region or a zone that is not set:\n%s", out)
	}
	if got := tableValue(out, "Project"); got != "(unset)" {
		t.Errorf("Project = %q, want (unset)", got)
	}
}

func TestGCPSessionListsTheConfigurations(t *testing.T) {
	t.Parallel()
	w := newGCPWorld(t,
		gcpConfig("dev", true, "me@example.com", "dev-project", "", ""),
		gcpConfig("prod", false, "me@example.com", "prod-project", "", ""))
	w.terminal()
	w.pick = 1

	code, out, errOut := w.run("gcp", "session")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if len(w.picked) != 2 || !strings.Contains(w.picked[0], "dev") || !strings.Contains(w.picked[1], "prod-project") {
		t.Errorf("options = %q", w.picked)
	}
	if tableValue(out, "Configuration") != "prod" {
		t.Errorf("the table is not for the second choice:\n%s", out)
	}
	if got := callsStarting(w.r, "gcloud config configurations activate"); len(got) != 1 || !strings.HasSuffix(got[0], " prod") {
		t.Errorf("activate calls = %v, want prod", got)
	}
}

func TestGCPSessionTakesTheConfigurationFromTheArgument(t *testing.T) {
	t.Parallel()
	w := newGCPWorld(t, gcpConfig("dev", true, "a@example.com", "p1", "", ""), gcpConfig("prod", false, "a@example.com", "p2", "", ""))

	code, out, errOut := w.run("gcp", "session", "prod")

	if code != 0 || tableValue(out, "Configuration") != "prod" {
		t.Errorf("code = %d, stdout = %q, stderr = %q", code, out, errOut)
	}
}

func TestGCPSessionChecksTheTokenOfTheChosenConfiguration(t *testing.T) {
	t.Parallel()
	w := newGCPWorld(t, gcpConfig("dev", true, "a@example.com", "p1", "", ""))

	w.run("gcp", "session")

	if len(w.tokens) != 1 || !slices.Contains(w.tokens[0].Env, "CLOUDSDK_ACTIVE_CONFIG_NAME=dev") {
		t.Errorf("token calls = %+v, want one with the chosen configuration in its environment", w.tokens)
	}
}

func TestGCPSessionRunsTheLoginWhenTheTokenFails(t *testing.T) {
	t.Parallel()
	w := newGCPWorld(t, gcpConfig("dev", true, "", "my-project", "", ""))
	w.valid = false
	w.afterLogin = []string{gcpConfig("dev", true, "me@example.com", "my-project", "", "")}
	w.terminal()

	code, out, errOut := w.run("gcp", "session")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if len(w.logins) != 1 || !w.logins[0].Foreground {
		t.Fatalf("logins = %+v, want one login in the foreground", w.logins)
	}
	if got := tableValue(out, "Account"); got != "me@example.com" {
		t.Errorf("Account = %q, want the account that the login set", got)
	}
}

func TestGCPSessionReadingTheConfigurationAfterTheLoginGivesTheTimeoutHint(t *testing.T) {
	t.Parallel()
	w := newGCPWorld(t, gcpConfig("dev", true, "", "my-project", "", ""))
	w.valid = false
	w.relistErr = context.DeadlineExceeded
	w.terminal()

	code, _, errOut := w.run("gcp", "session", "--timeout", "7s")

	if code != 1 || !strings.Contains(errOut, "Pass a longer --timeout") {
		t.Errorf("code = %d, stderr = %q; want 1 and the hint for --timeout", code, errOut)
	}
}

func TestGCPSwitchDoesNotLogIn(t *testing.T) {
	t.Parallel()
	w := newGCPWorld(t, gcpConfig("dev", true, "a@example.com", "p1", "", ""), gcpConfig("prod", false, "a@example.com", "p2", "", ""))
	w.valid = false
	w.terminal()
	w.pick = 1

	code, out, errOut := w.run("gcp", "switch")

	if code != 0 || tableValue(out, "Configuration") != "prod" {
		t.Fatalf("code = %d, stdout = %q, stderr = %q", code, out, errOut)
	}
	if len(w.tokens) != 0 || len(w.logins) != 0 {
		t.Error("switch checked the token or logged in")
	}
}

func TestGCPExportPutsOnlyShellCodeOnStdout(t *testing.T) {
	t.Parallel()
	w := newGCPWorld(t, gcpConfig("dev", true, "me@example.com", "my-project", "", ""))

	code, out, errOut := w.run("gcp", "session", "--export")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	want := "export CLOUDSDK_ACTIVE_CONFIG_NAME='dev'\n" +
		"export GCLOUD_ACTIVE_CONFIG='dev'\n" +
		"export GCLOUD_ACCOUNT='me@example.com'\n" +
		"export GCLOUD_PROJECT='my-project'\n"
	if out != want {
		t.Errorf("stdout =\n%s\nwant\n%s", out, want)
	}
	if tableValue(errOut, "Account") != "me@example.com" {
		t.Errorf("the table is not on stderr:\n%s", errOut)
	}
	if strings.Contains(errOut, "The shell is unchanged") {
		t.Errorf("stderr = %q, want no hint when the prompt hook runs", errOut)
	}
}

func TestGCPExportClearsAProjectThatIsNotSet(t *testing.T) {
	t.Parallel()
	w := newGCPWorld(t, gcpConfig("dev", true, "me@example.com", "", "", ""))

	_, out, _ := w.run("gcp", "switch", "--export")

	if !strings.Contains(out, "unset GCLOUD_PROJECT\n") {
		t.Errorf("stdout = %q, want GCLOUD_PROJECT cleared", out)
	}
}

func TestGCPExportWithJSONKeepsStdoutForShellCode(t *testing.T) {
	t.Parallel()
	w := newGCPWorld(t, gcpConfig("dev", true, "me@example.com", "my-project", "us-central1", ""))

	_, out, errOut := w.run("gcp", "session", "--export", "-o", "json")

	if strings.Contains(out, "{") || !strings.HasPrefix(out, "export ") {
		t.Errorf("stdout = %q, want shell code only", out)
	}
	var raw map[string]string
	start := strings.Index(errOut, "{")
	if start < 0 || json.Unmarshal([]byte(errOut[start:]), &raw) != nil || raw["configuration"] != "dev" || raw["region"] != "us-central1" {
		t.Errorf("stderr = %q, want the JSON", errOut)
	}
}

func TestGCPJSONOutputHasOnlyJSONOnStdout(t *testing.T) {
	t.Parallel()
	w := newGCPWorld(t, gcpConfig("dev", true, "me@example.com", "my-project", "", ""))

	code, out, _ := w.run("gcp", "session", "-o", "json")

	var raw map[string]string
	if code != 0 || json.Unmarshal([]byte(out), &raw) != nil {
		t.Fatalf("code = %d, stdout = %q, want JSON", code, out)
	}
	if raw["account"] != "me@example.com" || raw["project"] != "my-project" {
		t.Errorf("JSON = %v", raw)
	}
}

func TestGCPExportFlagIsHidden(t *testing.T) {
	t.Parallel()
	w := newGCPWorld(t, gcpConfig("dev", true, "a", "p", "", ""))

	_, out, _ := w.run("gcp", "session", "--help")

	if strings.Contains(out, "--export") {
		t.Errorf("help shows the hidden flag:\n%s", out)
	}
}

func TestGCPLogoutWithExportClearsTheVariables(t *testing.T) {
	t.Parallel()
	w := newGCPWorld(t)

	code, out, errOut := w.run("gcp", "logout", "--export")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	want := "unset CLOUDSDK_ACTIVE_CONFIG_NAME\nunset GCLOUD_ACTIVE_CONFIG\nunset GCLOUD_ACCOUNT\nunset GCLOUD_PROJECT\n"
	if out != want {
		t.Errorf("stdout = %q, want %q", out, want)
	}
	if len(w.r.Calls()) != 0 {
		t.Error("logout ran gcloud")
	}
}

func TestGCPLogoutInAShellWithNoHookSaysTheShellIsUnchanged(t *testing.T) {
	t.Parallel()
	w := newGCPWorld(t)

	code, out, errOut := w.run("gcp", "logout")

	if code != 0 || out != "" || !strings.Contains(errOut, "The shell is unchanged") || !strings.Contains(errOut, app.ShellInstallHint) {
		t.Errorf("code = %d, stdout = %q, stderr = %q", code, out, errOut)
	}
	if strings.Contains(errOut, "cleared") {
		t.Errorf("stderr = %q, want no claim that the variables are cleared", errOut)
	}
}

func TestGCPSessionWithExportClosesTheRailOnAnError(t *testing.T) {
	t.Parallel()
	w := newGCPWorld(t, gcpConfig("dev", true, "", "my-project", "", ""))
	w.deps = railDeps(w.deps, 100)

	code, out, errOut := w.run("gcp", "session", "nope", "--export")

	text := plain(errOut)
	end, msg := strings.Index(text, "╰"), strings.Index(text, `no configuration named "nope"`)
	if code != 1 || out != "" || end < 0 || msg < end {
		t.Errorf("code = %d, stdout = %q; want the end of the rail, then the error:\n%s", code, out, text)
	}
}

func TestGCPSessionPickListMarksTheActiveConfiguration(t *testing.T) {
	t.Parallel()
	w := newGCPWorld(t,
		gcpConfig("dev", false, "me@example.com", "dev-project", "", ""),
		gcpConfig("prod", true, "me@example.com", "prod-project", "", ""))
	w.terminal()

	code, _, errOut := w.run("gcp", "switch")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if len(w.picked) != 2 || strings.Contains(w.picked[0], "current") || !strings.HasSuffix(w.picked[1], "current") {
		t.Errorf("options = %q, want the mark on the active configuration only", w.picked)
	}
}

func TestGCPExportFormatChoosesTheShellCodeOnStdout(t *testing.T) {
	t.Parallel()
	posix := "export CLOUDSDK_ACTIVE_CONFIG_NAME='dev'\n" +
		"export GCLOUD_ACTIVE_CONFIG='dev'\n" +
		"export GCLOUD_ACCOUNT='me@example.com'\n" +
		"export GCLOUD_PROJECT='my-project'\n"
	powershell := "$env:CLOUDSDK_ACTIVE_CONFIG_NAME = 'dev'\n" +
		"$env:GCLOUD_ACTIVE_CONFIG = 'dev'\n" +
		"$env:GCLOUD_ACCOUNT = 'me@example.com'\n" +
		"$env:GCLOUD_PROJECT = 'my-project'\n"
	tests := []struct {
		name   string
		format []string
		want   string
	}{
		{"posix is the default", nil, posix},
		{"posix by name", []string{"--export-format", "posix"}, posix},
		{"powershell", []string{"--export-format", "powershell"}, powershell},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newGCPWorld(t, gcpConfig("dev", true, "me@example.com", "my-project", "", ""))

			code, out, errOut := w.run(append([]string{"gcp", "session", "--export"}, tt.format...)...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			if out != tt.want {
				t.Errorf("stdout =\n%s\nwant\n%s", out, tt.want)
			}
		})
	}
}

func TestGCPSessionFailures(t *testing.T) {
	t.Parallel()
	dev := gcpConfig("dev", true, "a@example.com", "p1", "", "")
	prod := gcpConfig("prod", false, "a@example.com", "p2", "", "")
	tests := []struct {
		name    string
		configs []string
		setup   func(w *gcpWorld)
		args    []string
		// wantErr lists texts that stderr must contain.
		wantErr []string
		// quiet means stdout must stay empty.
		quiet bool
		check func(t *testing.T, w *gcpWorld)
	}{
		{
			name: "no configuration names the fix", args: []string{"gcp", "session"},
			wantErr: []string{"gcloud config configurations create <name>"},
		},
		{
			name: "two choices and no terminal", configs: []string{dev, prod}, args: []string{"gcp", "session"},
			wantErr: []string{"dev", "prod"}, quiet: true,
			check: func(t *testing.T, w *gcpWorld) {
				t.Helper()
				if len(callsStarting(w.r, "gcloud config configurations activate")) != 0 {
					t.Error("a configuration was activated with no choice")
				}
			},
		},
		{
			name: "many configurations and no terminal name them", configs: []string{dev, prod}, args: []string{"gcp", "session"},
			wantErr: []string{"name the configuration", "Name one of these:\n  dev", "\n  prod"},
		},
		{
			name: "an unknown configuration", configs: []string{dev}, args: []string{"gcp", "session", "nope"},
			wantErr: []string{`no configuration named "nope"`},
		},
		{
			name: "the login fails", configs: []string{gcpConfig("dev", true, "", "my-project", "", "")},
			setup:   func(w *gcpWorld) { w.valid, w.loginFails = false, true; w.terminal() },
			args:    []string{"gcp", "session", "--export"},
			wantErr: []string{"gcloud auth login failed"}, quiet: true,
		},
		{
			name: "an expired token and no terminal names the login", configs: []string{gcpConfig("dev", true, "me@example.com", "p", "", "")},
			setup: func(w *gcpWorld) { w.valid = false }, args: []string{"gcp", "session"},
			wantErr: []string{"gcloud auth login"},
			check: func(t *testing.T, w *gcpWorld) {
				t.Helper()
				if len(w.logins) != 0 {
					t.Errorf("logins = %d, want none", len(w.logins))
				}
			},
		},
		{
			name: "the login leaves no account", configs: []string{gcpConfig("dev", true, "", "p", "", "")},
			setup: func(w *gcpWorld) { w.valid = false; w.terminal() }, args: []string{"gcp", "session"},
			wantErr: []string{"no account"},
		},
		{
			name: "gcloud is missing", setup: func(w *gcpWorld) { w.r.Missing = []string{"gcloud"} },
			args: []string{"gcp", "session"}, wantErr: []string{run.GCloud.Hint},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newGCPWorld(t, tt.configs...)
			if tt.setup != nil {
				tt.setup(w)
			}

			code, out, errOut := w.run(tt.args...)

			if code != 1 {
				t.Errorf("code = %d, want 1; stderr = %q", code, errOut)
			}
			for _, want := range tt.wantErr {
				if !strings.Contains(errOut, want) {
					t.Errorf("stderr = %q, want it to hold %q", errOut, want)
				}
			}
			if tt.quiet && out != "" {
				t.Errorf("stdout = %q, want none", out)
			}
			if tt.check != nil {
				tt.check(t, w)
			}
		})
	}
}
