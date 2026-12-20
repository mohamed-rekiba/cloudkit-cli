package gcpcmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/app/apptest"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshsetup"
)

// gceSetupEnv is a fake home folder with a fake gcloud and a fake ssh -G.
type gceSetupEnv struct {
	home string
	// dirs holds the SSH folders as the product finds them. They differ by OS.
	dirs sshsetup.Dirs
	deps Deps
	r    *run.Fake
}

// newGCESetupEnv gives deps where HOME is a temp folder and USER is me. The
// active gcloud configuration has the project my-project. ssh -G shows the
// entry that setup wrote, so doctor passes.
func newGCESetupEnv(t *testing.T) *gceSetupEnv {
	t.Helper()
	home := t.TempDir()
	e := &gceSetupEnv{home: home, dirs: apptest.HostDirs(t, home)}
	instance := instanceJSON("my-instance", "1111", "us-central1-a", "RUNNING", "10.0.0.2", "", "{}")
	e.r = &run.Fake{Handle: func(_ context.Context, c run.Cmd) run.Result {
		args := strings.Join(c.Args, " ")
		switch {
		case c.Name == "ssh" && len(c.Args) == 2 && c.Args[0] == "-G":
			text, err := os.ReadFile(e.dirs.HostFile())
			if err != nil || !strings.Contains(string(text), "Host "+c.Args[1]+"\n") {
				return run.Result{Stdout: "host " + c.Args[1] + "\nuser me\nhostname " + c.Args[1] + "\n"}
			}
			return run.Result{Stdout: "host " + c.Args[1] + "\nuser me\nhostname my-instance\nidentityfile ~/.ssh/google_compute_engine\n" +
				"proxycommand gcloud compute start-iap-tunnel %h 22 --listen-on-stdin --zone us-central1-a --project my-project\n"}
		case args == "config configurations list --format=json":
			return run.Result{Stdout: `[{"name":"other","is_active":false,"properties":{"core":{"project":"other-project"}}},` +
				`{"name":"default","is_active":true,"properties":{"core":{"project":"my-project"}}}]`}
		case strings.HasPrefix(args, "compute instances list --filter name=my-instance"):
			return run.Result{Stdout: jsonList(instance)}
		case strings.HasPrefix(args, "compute instances list"):
			return run.Result{Stdout: "[]"}
		}
		return run.Result{}
	}}
	e.deps = Deps{
		Runner: e.r,
		Getenv: func(k string) string {
			switch k {
			case "HOME":
				return home
			case "USER":
				return "me"
			}
			return ""
		},
	}
	return e
}

func (e *gceSetupEnv) path(parts ...string) string {
	return filepath.Join(append([]string{e.home}, parts...)...)
}

func (e *gceSetupEnv) read(t *testing.T, parts ...string) string {
	t.Helper()
	b, err := os.ReadFile(e.path(parts...))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (e *gceSetupEnv) readHostFile(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(e.dirs.HostFile())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (e *gceSetupEnv) hostFileExists() bool {
	_, err := os.Stat(e.dirs.HostFile())
	return err == nil
}

// configDirExists reports whether setup made the folder that holds the
// cloudkit folder.
func (e *gceSetupEnv) configDirExists() bool {
	_, err := os.Stat(e.dirs.Config)
	return err == nil
}

// includeLine is the line that setup puts in ~/.ssh/config.
func (e *gceSetupEnv) includeLine() string { return e.dirs.IncludeLine() }

func (e *gceSetupEnv) exists(parts ...string) bool {
	_, err := os.Stat(e.path(parts...))
	return err == nil
}

// makeGCloudKey puts a key where gcloud compute ssh puts it.
func (e *gceSetupEnv) makeGCloudKey(t *testing.T) {
	t.Helper()
	if err := os.MkdirAll(e.path(".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.path(".ssh", "google_compute_engine"), []byte("GCLOUD-KEY"), 0o600); err != nil {
		t.Fatal(err)
	}
}

const wantGCETunnelEntry = `Host gce-tunnel
    HostName my-instance
    User me
    IdentityFile ~/.ssh/google_compute_engine
    RemoteForward 0.0.0.0:8080 localhost:8080
    ServerAliveInterval 30
    ExitOnForwardFailure yes
    ProxyCommand gcloud compute start-iap-tunnel %h 22 --listen-on-stdin --zone us-central1-a --project my-project
`

func TestGCESetupTunnelWritesTheEntryAndTheInclude(t *testing.T) {
	t.Parallel()
	e := newGCESetupEnv(t)
	e.makeGCloudKey(t)

	code, out, errOut := runCLI(t, e.deps, "gcp", "gce", "host", "add", "--tunnel", "my-instance", "--yes")

	if code != 0 {
		t.Fatalf("code = %d\nstdout: %s\nstderr: %s", code, out, errOut)
	}
	if got := e.readHostFile(t); got != wantGCETunnelEntry {
		t.Errorf("entry =\n%s\nwant\n%s", got, wantGCETunnelEntry)
	}
	if got := e.read(t, ".ssh", "config"); got != e.includeLine()+"\n" {
		t.Errorf("~/.ssh/config = %q", got)
	}
	if got := e.read(t, ".ssh", "google_compute_engine"); got != "GCLOUD-KEY" {
		t.Errorf("the gcloud key = %q, want it unchanged", got)
	}
	if got := callsStarting(e.r, "ssh-keygen"); len(got) != 0 {
		t.Errorf("setup made a key: %v", got)
	}
	if got := callsStarting(e.r, "ssh -G gce-tunnel"); len(got) == 0 {
		t.Error("doctor did not read the entry")
	}
	if !strings.Contains(errOut, "gce-tunnel: ProxyCommand") || !strings.Contains(errOut, "GCP IAP") || out != "" {
		t.Errorf("the doctor steps are not on stderr alone.\nstdout: %s\nstderr: %s", out, errOut)
	}
	if strings.Contains(errOut, "google_compute_engine is missing") {
		t.Errorf("setup says the key is missing, but it is there:\n%s", errOut)
	}
	if !strings.Contains(errOut, "me") || !strings.Contains(errOut, "--user") {
		t.Errorf("stderr does not say which user setup chose:\n%s", errOut)
	}
}

func TestGCESetupSyncHasNoRemoteForward(t *testing.T) {
	t.Parallel()
	e := newGCESetupEnv(t)
	e.makeGCloudKey(t)

	code, _, errOut := runCLI(t, e.deps, "gcp", "gce", "host", "add", "my-instance", "--yes", "--user", "dev")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	got := e.readHostFile(t)
	for _, want := range []string{"Host gce-sync\n", "User dev\n", "IdentityFile ~/.ssh/google_compute_engine\n", "ExitOnForwardFailure yes\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("entry lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "RemoteForward") {
		t.Errorf("a sync entry has a RemoteForward:\n%s", got)
	}
}

func TestGCESetupWithAMissingGCloudKeyNamesTheCommandThatMakesIt(t *testing.T) {
	t.Parallel()
	e := newGCESetupEnv(t)

	code, _, errOut := runCLI(t, e.deps, "gcp", "gce", "host", "add", "--tunnel", "my-instance", "--yes")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	for _, want := range []string{"google_compute_engine", "missing", "gcloud compute ssh my-instance --zone us-central1-a --project my-project"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr lacks %q:\n%s", want, errOut)
		}
	}
	if e.exists(".ssh", "google_compute_engine") {
		t.Error("setup made the gcloud key")
	}
	for _, c := range e.r.Calls() {
		if c.Name == "gcloud" && len(c.Args) > 1 && c.Args[0] == "compute" && c.Args[1] == "ssh" {
			t.Errorf("setup ran %s", c)
		}
	}
	if !e.hostFileExists() {
		t.Error("the entry is missing")
	}
}

func TestGCESetupTakesTheTargetFromTheFlags(t *testing.T) {
	t.Parallel()
	e := newGCESetupEnv(t)

	code, _, errOut := runCLI(t, e.deps, "gcp", "gce", "host", "add", "my-instance", "--yes", "--project", "flag-project", "--zone", "europe-west1-b")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	want := "ProxyCommand gcloud compute start-iap-tunnel %h 22 --listen-on-stdin --zone europe-west1-b --project flag-project\n"
	if got := e.readHostFile(t); !strings.Contains(got, want) {
		t.Errorf("entry lacks %q:\n%s", want, got)
	}
	if got := callsStarting(e.r, "gcloud compute instances list"); len(got) != 0 {
		t.Errorf("setup looked up the zone with --zone set: %v", got)
	}
	if got := callsStarting(e.r, "gcloud config configurations list"); len(got) != 0 {
		t.Errorf("setup looked up the project with --project set: %v", got)
	}
}

func TestGCESetupFailsWhenNoProjectIsKnown(t *testing.T) {
	t.Parallel()
	e := newGCESetupEnv(t)
	e.r.Handle = func(_ context.Context, c run.Cmd) run.Result {
		if strings.Join(c.Args, " ") == "config configurations list --format=json" {
			return run.Result{Stdout: `[{"name":"default","is_active":true,"properties":{"core":{}}}]`}
		}
		return run.Result{}
	}

	code, _, errOut := runCLI(t, e.deps, "gcp", "gce", "host", "add", "my-instance", "--yes", "--zone", "us-central1-a")

	if code != 1 || !strings.Contains(errOut, "--project") || !strings.Contains(errOut, "gcloud config set project") {
		t.Errorf("code = %d, stderr = %q; want 1 and a hint with --project", code, errOut)
	}
	if e.configDirExists() {
		t.Error("setup wrote a file")
	}
}

func TestGCESetupUserChoice(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		env     map[string]string
		args    []string
		want    string
		wantErr string
	}{
		{name: "the flag wins", env: map[string]string{"USER": "me"}, args: []string{"--user", "dev"}, want: "User dev\n"},
		{name: "USER", env: map[string]string{"USER": "me"}, want: "User me\n"},
		{name: "USERNAME on Windows", env: map[string]string{"USERNAME": "winme"}, want: "User winme\n"},
		{name: "no user", env: map[string]string{}, wantErr: "--user"},
		{name: "a user with a space", env: map[string]string{"USERNAME": "Jo Me"}, wantErr: "--user"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newGCESetupEnv(t)
			e.deps.Getenv = func(k string) string {
				if k == "HOME" {
					return e.home
				}
				return tt.env[k]
			}
			args := append([]string{"gcp", "gce", "host", "add", "my-instance", "--yes"}, tt.args...)

			code, _, errOut := runCLI(t, e.deps, args...)

			if tt.wantErr != "" {
				if code != 1 || !strings.Contains(errOut, tt.wantErr) {
					t.Errorf("code = %d, stderr = %q; want 1 and %q", code, errOut, tt.wantErr)
				}
				return
			}
			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			if got := e.readHostFile(t); !strings.Contains(got, tt.want) {
				t.Errorf("entry lacks %q:\n%s", tt.want, got)
			}
		})
	}
}

func TestGCESetupTwiceAddsTheIncludeOnce(t *testing.T) {
	t.Parallel()
	e := newGCESetupEnv(t)
	e.makeGCloudKey(t)
	args := []string{"gcp", "gce", "host", "add", "--tunnel", "my-instance", "--yes"}

	if code, _, errOut := runCLI(t, e.deps, args...); code != 0 {
		t.Fatalf("first run: code = %d\n%s", code, errOut)
	}
	if code, _, errOut := runCLI(t, e.deps, args...); code != 0 {
		t.Fatalf("second run: code = %d\n%s", code, errOut)
	}

	if got := e.read(t, ".ssh", "config"); strings.Count(got, e.includeLine()+"\n") != 1 { // the temp folder holds the test name, so count whole lines
		t.Errorf("~/.ssh/config = %q, want one Include", got)
	}
	if got := e.readHostFile(t); got != wantGCETunnelEntry {
		t.Errorf("entry =\n%s\nwant\n%s", got, wantGCETunnelEntry)
	}
}

func TestGCESetupDryRunChangesNothing(t *testing.T) {
	t.Parallel()
	e := newGCESetupEnv(t)

	code, out, errOut := runCLI(t, e.deps, "gcp", "gce", "host", "add", "--tunnel", "my-instance", "--dry-run")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	entries, err := os.ReadDir(e.home)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("the home folder has %d entries after a dry run, want none", len(entries))
	}
	if got := callsStarting(e.r, "ssh -G"); len(got) != 0 {
		t.Errorf("doctor ran in a dry run: %v", got)
	}
	for _, want := range []string{"[dry-run]", "RemoteForward 0.0.0.0:8080 localhost:8080", e.includeLine(), "gcloud compute ssh my-instance"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr does not show %q:\n%s", want, errOut)
		}
	}
	if out != "" {
		t.Errorf("stdout = %q, want nothing", out)
	}
}

func TestGCESetupAsksBeforeTheIncludeAndFailsFirstWithNoTerminal(t *testing.T) {
	t.Parallel()
	e := newGCESetupEnv(t)

	code, _, errOut := runCLI(t, e.deps, "gcp", "gce", "host", "add", "--tunnel", "my-instance")

	if code != 1 || !strings.Contains(errOut, "--yes") {
		t.Errorf("code = %d, stderr = %q; want 1 and the --yes hint", code, errOut)
	}
	if e.configDirExists() {
		t.Error("setup wrote the entry before the answer")
	}
}

func TestGCESetupUsageErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"port on a sync", []string{"my-instance", "--port", "9000"}, "--port is for --tunnel"},
		{"a bad port", []string{"--tunnel", "my-instance", "--port", "0"}, "--port"},
		{"a bad host", []string{"--tunnel", "my-instance", "--host", "a b"}, "host name"},
		{"a bad project", []string{"--tunnel", "my-instance", "--project", "a b"}, "--project"},
		{"a bad zone", []string{"--tunnel", "my-instance", "--zone", "a b"}, "--zone"},
		{"no instance, no terminal", []string{"--tunnel"}, "name the instance"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newGCESetupEnv(t)

			code, _, errOut := runCLI(t, e.deps, append([]string{"gcp", "gce", "host", "add"}, append(tt.args, "--yes")...)...)

			if code != 1 || !strings.Contains(errOut, tt.want) {
				t.Errorf("code = %d, stderr = %q; want 1 and %q", code, errOut, tt.want)
			}
			if e.configDirExists() {
				t.Error("setup wrote a file")
			}
		})
	}
}

func TestGCESetupStopsForAnUnknownInstance(t *testing.T) {
	t.Parallel()
	e := newGCESetupEnv(t)

	code, _, errOut := runCLI(t, e.deps, "gcp", "gce", "host", "add", "--tunnel", "nope", "--yes")

	if code != 1 || !strings.Contains(errOut, `no instance named "nope"`) {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
}

func TestGCESetupDoctorFailureGivesExitCodeOne(t *testing.T) {
	t.Parallel()
	e := newGCESetupEnv(t)
	inner := e.r.Handle
	e.r.Handle = func(ctx context.Context, c run.Cmd) run.Result {
		if strings.Join(c.Args, " ") == "auth print-access-token" {
			return run.Result{Code: 1, Stderr: "Reauthentication required."}
		}
		return inner(ctx, c)
	}

	code, _, errOut := runCLI(t, e.deps, "gcp", "gce", "host", "add", "--tunnel", "my-instance", "--yes")

	if code != 1 || !strings.Contains(errOut, "fail  GCP credentials") {
		t.Errorf("code = %d; want 1 and the failed credentials step:\n%s", code, errOut)
	}
	if !e.hostFileExists() {
		t.Error("the entry is gone: doctor only reports")
	}
}

func gceSetupTunnel(t *testing.T, e *gceSetupEnv, host string) {
	t.Helper()
	args := []string{"gcp", "gce", "host", "add", "--tunnel", "my-instance", "--yes", "--host", host}
	if code, _, errOut := runCLI(t, e.deps, args...); code != 0 {
		t.Fatalf("setup %s: code = %d\n%s", host, code, errOut)
	}
}

func TestGCESetupRemoveKeepsTheGCloudKeyAndDeletesTheLastInclude(t *testing.T) {
	t.Parallel()
	e := newGCESetupEnv(t)
	e.makeGCloudKey(t)
	gceSetupTunnel(t, e, "one")
	gceSetupTunnel(t, e, "two")

	code, _, errOut := runCLI(t, e.deps, "gcp", "gce", "host", "rm", "one", "--yes")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	cfg := e.readHostFile(t)
	if strings.Contains(cfg, "Host one") || !strings.Contains(cfg, "Host two") {
		t.Errorf("entries =\n%s", cfg)
	}
	if !strings.Contains(e.read(t, ".ssh", "config"), "Include") {
		t.Error("the Include went while an entry is left")
	}

	code, _, errOut = runCLI(t, e.deps, "gcp", "gce", "host", "rm", "two", "--yes")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if got := e.read(t, ".ssh", "config"); strings.Contains(got, "Include") {
		t.Errorf("~/.ssh/config = %q, want no Include when no entry is left", got)
	}
	if got := e.read(t, ".ssh", "google_compute_engine"); got != "GCLOUD-KEY" {
		t.Errorf("the gcloud key = %q, want it kept", got)
	}
}

func TestGCESetupRemoveAsksFirst(t *testing.T) {
	t.Parallel()
	e := newGCESetupEnv(t)
	gceSetupTunnel(t, e, "one")

	code, _, errOut := runCLI(t, e.deps, "gcp", "gce", "host", "rm", "one")

	if code != 1 || !strings.Contains(errOut, "--yes") {
		t.Errorf("code = %d, stderr = %q; want 1 and the --yes hint", code, errOut)
	}
	if !strings.Contains(e.readHostFile(t), "Host one") {
		t.Error("remove deleted something before the answer")
	}
}

func TestGCESetupRemoveQuestionNamesNoKeyPair(t *testing.T) {
	t.Parallel()
	e := newGCESetupEnv(t)
	gceSetupTunnel(t, e, "one")

	// Without a terminal ck cannot ask, so the error text carries the question.
	code, _, errOut := runCLI(t, e.deps, "gcp", "gce", "host", "rm", "one")

	if code != 1 {
		t.Errorf("code = %d, want a refusal\n%s", code, errOut)
	}
	if !strings.Contains(errOut, "Delete the host entry one") || strings.Contains(errOut, "key pair") {
		t.Errorf("question =\n%s\nwant the host entry and no key pair", errOut)
	}
}

func TestGCESetupRemoveOfAnUnknownHost(t *testing.T) {
	t.Parallel()
	e := newGCESetupEnv(t)
	gceSetupTunnel(t, e, "one")

	code, _, errOut := runCLI(t, e.deps, "gcp", "gce", "host", "rm", "nope", "--yes")

	if code != 1 || !strings.Contains(errOut, `"nope"`) || !strings.Contains(errOut, "one") {
		t.Errorf("code = %d, stderr = %q; want 1, the unknown host, and the known hosts", code, errOut)
	}
}

func TestGCESetupWarnsWithAStepWhenTheGCloudKeyIsMissing(t *testing.T) {
	t.Parallel()
	e := newGCESetupEnv(t)

	_, out, errOut := runCLI(t, e.deps, "gcp", "gce", "host", "add", "--tunnel", "my-instance", "--yes")

	if !strings.Contains(errOut, "warn  cloud key") || !strings.Contains(errOut, "gcloud compute ssh my-instance") {
		t.Errorf("stderr has no warn step for the missing key:\n%s", errOut)
	}
	if out != "" {
		t.Errorf("stdout = %q, want nothing", out)
	}
}

func TestGCEHostLsListsTheEntriesOfThisCloud(t *testing.T) {
	t.Parallel()
	e := newGCESetupEnv(t)
	apptest.WriteHostFile(t, e.home, apptest.BothCloudsHostFile)

	code, out, errOut := runCLI(t, e.deps, "gcp", "gce", "host", "ls")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	want := "HOST      INSTANCE     USER  KIND\n" +
		"gce-sync  my-instance  me    sync\n"
	if out != want {
		t.Errorf("stdout =\n%s\nwant\n%s", out, want)
	}
}

func TestTheSetupGroupIsGone(t *testing.T) {
	t.Parallel()
	args := []string{"gcp", "gce", "setup"}

	code, _, errOut := runCLI(t, Deps{}, args...)

	if code != 1 || !strings.Contains(errOut, `unknown command "setup"`) {
		t.Errorf("%v: code = %d, stderr = %q; want an unknown command", args, code, errOut)
	}
}

func TestGCEHostPlanFollowsDepsGOOSForTheKeyFile(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		goos string
		want string
	}{
		{"windows", "windows", `C:\Users\me\.ssh\google_compute_engine`},
		{"linux", "linux", filepath.Join(`/home/me`, ".ssh", "google_compute_engine")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			home := map[string]string{"windows": `C:\Users\me`, "linux": "/home/me"}[tt.goos]
			deps := Deps{Runner: &run.Fake{}, GOOS: tt.goos, Getenv: func(k string) string {
				if k == "HOME" {
					return home
				}
				return ""
			}}
			part := newGCEPart(&env{app.New(deps)}, &gcpFlags{project: "my-project", zone: "us-central1-a"})

			plan, err := part.HostPlan(context.Background(), job.Instance{Name: "my-instance", Zone: "us-central1-a"}, job.HostParams{Host: "gce-x", User: "me"})

			if err != nil {
				t.Fatal(err)
			}
			if plan.KeyFile != tt.want {
				t.Errorf("KeyFile = %q, want %q", plan.KeyFile, tt.want)
			}
		})
	}
}
