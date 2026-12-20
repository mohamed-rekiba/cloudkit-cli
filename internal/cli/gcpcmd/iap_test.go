package gcpcmd

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app/apptest"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

// iapEntry is an SSH host entry over IAP, as ssh -G prints it.
const iapEntry = `user my-user
hostname my-instance
identityfile ~/.ssh/google_compute_engine
remoteforward [0.0.0.0]:8080 [localhost]:8080
proxycommand gcloud compute start-iap-tunnel %h 22 --listen-on-stdin --project my-project --zone us-central1-a
`

// iapWorld is a fake gcloud, ssh, and rsync for the IAP commands.
type iapWorld struct {
	t    *testing.T
	deps Deps
	r    *run.Fake

	mu         sync.Mutex
	entry      string // output that the fake ssh -G prints, for any alias
	valid      bool   // true while the fake token command succeeds
	loginFails bool
	instance   string // JSON that the fake describe and list calls print
	tunnelCode func(try int) run.Result
	tries      int
}

func newIAPWorld(t *testing.T) *iapWorld {
	t.Helper()
	w := &iapWorld{
		t: t, entry: iapEntry, valid: true,
		instance: instanceJSON("my-instance", "1111", "us-central1-a", "RUNNING", "10.0.0.2", "34.0.0.2", "{}"),
	}
	tmp := t.TempDir()
	w.r = &run.Fake{Handle: w.handle}
	w.deps = Deps{
		Runner: w.r,
		Getenv: func(k string) string {
			if k == "TMPDIR" {
				return tmp
			}
			return ""
		},
		Sleep: func(context.Context, time.Duration) error { return nil },
	}
	return w
}

func (w *iapWorld) terminal() { w.deps.Terminal = true }

func (w *iapWorld) handle(_ context.Context, c run.Cmd) run.Result {
	w.mu.Lock()
	defer w.mu.Unlock()
	args := strings.Join(c.Args, " ")
	switch {
	case c.Name == "ssh" && len(c.Args) == 2 && c.Args[0] == "-G":
		return run.Result{Stdout: "host " + c.Args[1] + "\n" + w.entry}
	case args == "auth print-access-token":
		if !w.valid {
			return run.Result{Code: 1, Stderr: "ERROR: Reauthentication required."}
		}
		return run.Result{Stdout: "fake-token-never-printed\n"}
	case args == "auth login":
		if w.loginFails {
			return run.Result{Code: 1}
		}
		w.valid = true
		return run.Result{}
	case strings.HasPrefix(args, "compute instances describe "):
		return run.Result{Stdout: w.instance}
	case strings.HasPrefix(args, "compute instances list"):
		return run.Result{Stdout: jsonList(w.instance)}
	case strings.HasPrefix(args, "compute start-iap-tunnel "):
		w.tries++
		if w.tunnelCode != nil {
			return w.tunnelCode(w.tries)
		}
		return run.Result{}
	}
	return run.Result{}
}

func (w *iapWorld) run(args ...string) (int, string, string) {
	w.t.Helper()
	return runCLI(w.t, w.deps, args...)
}

func TestGCETunnelUsesTheDefaultHostAndLooksUpTheIP(t *testing.T) {
	t.Parallel()
	w := newIAPWorld(t)

	code, _, errOut := w.run("gcp", "gce", "tunnel")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if got := callsStarting(w.r, "ssh -G"); len(got) == 0 || got[0] != "ssh -G gce-tunnel" {
		t.Errorf("ssh -G calls = %v, want gce-tunnel", got)
	}
	if got := callsStarting(w.r, "ssh -N"); len(got) != 1 || !strings.HasSuffix(got[0], " gce-tunnel") {
		t.Errorf("ssh -N calls = %v", got)
	}
	// The host entry has no project flag. The ProxyCommand supplies the project and the zone.
	want := "gcloud compute instances describe my-instance --zone us-central1-a --format=json --project my-project"
	if got := callsStarting(w.r, "gcloud compute instances describe"); len(got) != 1 || got[0] != want {
		t.Errorf("describe calls = %v, want %q", got, want)
	}
	if !strings.Contains(errOut, "34.0.0.2") || !strings.Contains(errOut, "public") {
		t.Errorf("banner lacks the public IP:\n%s", errOut)
	}
}

func TestGCETunnelTakesAHostArgument(t *testing.T) {
	t.Parallel()
	w := newIAPWorld(t)

	code, _, errOut := w.run("gcp", "gce", "tunnel", "gce-dev")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if got := callsStarting(w.r, "ssh -N"); len(got) != 1 || !strings.HasSuffix(got[0], " gce-dev") {
		t.Errorf("ssh -N calls = %v", got)
	}
}

func TestGCETunnelFlagsBeatTheProxyCommand(t *testing.T) {
	t.Parallel()
	w := newIAPWorld(t)

	code, _, errOut := w.run("gcp", "gce", "tunnel", "--project", "other-project", "--zone", "europe-west1-b")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	want := "gcloud compute instances describe my-instance --zone europe-west1-b --format=json --project other-project"
	if got := callsStarting(w.r, "gcloud compute instances describe"); len(got) != 1 || got[0] != want {
		t.Errorf("describe calls = %v, want %q", got, want)
	}
}

func TestGCETunnelFindsTheZoneWhenNoOneNamesIt(t *testing.T) {
	t.Parallel()
	w := newIAPWorld(t)
	w.entry = strings.Replace(iapEntry, " --project my-project --zone us-central1-a", "", 1)

	code, _, errOut := w.run("gcp", "gce", "tunnel")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if got := callsStarting(w.r, "gcloud compute instances list --filter name=my-instance"); len(got) != 1 {
		t.Errorf("list calls = %v, want one lookup by name", got)
	}
	if !strings.Contains(errOut, "34.0.0.2") {
		t.Errorf("banner lacks the IP:\n%s", errOut)
	}
}

func TestGCETunnelShowsTheInternalIPWhenThereIsNoExternalOne(t *testing.T) {
	t.Parallel()
	w := newIAPWorld(t)
	w.instance = instanceJSON("my-instance", "1111", "us-central1-a", "RUNNING", "10.0.0.2", "", "{}")

	code, _, errOut := w.run("gcp", "gce", "tunnel")

	if code != 0 || !strings.Contains(errOut, "10.0.0.2") || !strings.Contains(errOut, "private") {
		t.Errorf("code = %d; want the private IP in the banner:\n%s", code, errOut)
	}
}

func TestGCETunnelGoesOnWhenTheIPLookupFails(t *testing.T) {
	t.Parallel()
	w := newIAPWorld(t)
	w.instance = "not json"

	code, _, errOut := w.run("gcp", "gce", "tunnel")

	if code != 0 || !strings.Contains(errOut, "<unknown>") {
		t.Errorf("code = %d; want the tunnel to start with an unknown IP:\n%s", code, errOut)
	}
}

func TestGCETunnelRejectsEntriesThatAreNotIAP(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		entry string
		want  string
	}{
		{"an AWS entry", strings.Replace(iapEntry, "gcloud compute start-iap-tunnel %h 22", "aws ssm start-session --target %h", 1), "start-iap-tunnel"},
		{"no ProxyCommand", strings.Replace(iapEntry, "proxycommand", "#", 1), "start-iap-tunnel"},
		{"an address as the HostName", strings.Replace(iapEntry, "hostname my-instance", "hostname 10.0.0.2", 1), "not an instance name"},
		{"a name with capitals as the HostName", strings.Replace(iapEntry, "hostname my-instance", "hostname My_Instance", 1), "not an instance name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newIAPWorld(t)
			w.entry = tt.entry

			code, _, errOut := w.run("gcp", "gce", "tunnel")

			if code != 1 || !strings.Contains(errOut, tt.want) || !strings.Contains(errOut, "ck doctor --host gce-tunnel") {
				t.Errorf("code = %d, stderr = %q; want 1, %q, and the doctor hint", code, errOut, tt.want)
			}
			if len(callsStarting(w.r, "ssh -N")) != 0 {
				t.Error("the tunnel started for a bad entry")
			}
		})
	}
}

func TestGCETunnelNeedsARemoteForward(t *testing.T) {
	t.Parallel()
	w := newIAPWorld(t)
	w.entry = strings.Replace(iapEntry, "remoteforward", "#", 1)

	code, _, errOut := w.run("gcp", "gce", "tunnel")

	if code != 1 || !strings.Contains(errOut, "no RemoteForward") {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
}

func TestGCECredentials(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		valid      bool
		terminal   bool
		loginFails bool
		wantCode   int
		wantErr    string
		wantLogins int
	}{
		{name: "valid", valid: true, wantCode: 0},
		{name: "expired, then the login works", terminal: true, wantCode: 0, wantLogins: 1},
		{name: "expired, then the login fails", terminal: true, loginFails: true, wantCode: 1, wantErr: "gcloud auth login failed", wantLogins: 1},
		{name: "expired and no terminal", wantCode: 1, wantErr: "Run: gcloud auth login"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newIAPWorld(t)
			w.valid, w.loginFails = tt.valid, tt.loginFails
			if tt.terminal {
				w.terminal()
			}

			code, _, errOut := w.run("gcp", "gce", "tunnel")

			if code != tt.wantCode || !strings.Contains(errOut, tt.wantErr) {
				t.Errorf("code = %d, stderr = %q; want %d and %q", code, errOut, tt.wantCode, tt.wantErr)
			}
			logins := callsStarting(w.r, "gcloud auth login")
			if len(logins) != tt.wantLogins {
				t.Errorf("logins = %v, want %d", logins, tt.wantLogins)
			}
			if tt.wantCode != 0 && len(callsStarting(w.r, "ssh -N")) != 0 {
				t.Error("the tunnel started with bad credentials")
			}
			for _, c := range w.r.Calls() {
				if c.Name == "gcloud" && strings.Join(c.Args, " ") == "auth login" && !c.Foreground {
					t.Error("the login did not run in the foreground")
				}
			}
		})
	}
}

func TestGCESyncPassesTheFlagsToRsync(t *testing.T) {
	t.Parallel()
	w := newIAPWorld(t)
	src := apptest.LocalDir(t)

	code, _, errOut := w.run("gcp", "gce", "sync", "--exclude=node_modules", "--exclude", ".git", "--delete", src, "gce-sync:/data")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	got := callsStarting(w.r, "rsync")
	if len(got) != 1 || !strings.Contains(got[0], "--exclude node_modules --exclude .git --delete "+src+" gce-sync:/data") {
		t.Errorf("rsync calls = %v", got)
	}
	if len(callsStarting(w.r, "gcloud auth print-access-token")) != 1 {
		t.Error("sync did not check the credentials")
	}
}

func TestGCESyncUsageErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"no arguments", []string{}, "accepts 2 arg(s)"},
		{"an unknown flag", []string{"--bogus", "a", "b"}, "unknown flag: --bogus"},
		{"two local paths", []string{"a", "b"}, "both local"},
		{"watch with dry run", []string{"--watch", "--dry-run", "a", "gce-sync:b"}, "do not work together"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newIAPWorld(t)

			code, _, errOut := w.run(append([]string{"gcp", "gce", "sync"}, tt.args...)...)

			if code != 1 || !strings.Contains(errOut, tt.want) {
				t.Errorf("code = %d, stderr = %q; want 1 and %q", code, errOut, tt.want)
			}
			if len(callsStarting(w.r, "rsync")) != 0 {
				t.Error("rsync ran after a usage error")
			}
		})
	}
}

func TestGCEPortForward(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"with a local port", []string{"--remote", "8080", "--local", "9090"},
			"gcloud compute start-iap-tunnel my-instance 8080 --local-host-port=localhost:9090 --zone us-central1-a"},
		{"local defaults to remote", []string{"--remote", "5432"},
			"gcloud compute start-iap-tunnel my-instance 5432 --local-host-port=localhost:5432 --zone us-central1-a"},
		{"with the project and the zone", []string{"--remote", "22", "--project", "my-project", "--zone", "europe-west1-b"},
			"gcloud compute start-iap-tunnel my-instance 22 --local-host-port=localhost:22 --zone europe-west1-b --project my-project"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newIAPWorld(t)
			// The first tunnel run ends at once. The loop must start it again until Ctrl+C.
			ctx, cancel := context.WithCancel(context.Background())
			w.tunnelCode = func(try int) run.Result {
				if try == 2 {
					cancel()
					return run.Result{Err: context.Canceled}
				}
				return run.Result{}
			}

			var out strings.Builder
			deps := w.deps
			deps.Stdout, deps.Stderr, deps.Stdin = &out, &out, strings.NewReader("")
			code := execute(ctx, deps, append([]string{"gcp", "gce", "port-forward", "my-instance"}, tt.args...))

			if code != 0 {
				t.Errorf("code = %d, want 0 after Ctrl+C\n%s", code, out.String())
			}
			if w.tries != 2 {
				t.Errorf("tries = %d, want 2: an ended tunnel starts again", w.tries)
			}
			if got := callsStarting(w.r, "gcloud compute start-iap-tunnel"); len(got) == 0 || got[0] != tt.want {
				t.Errorf("tunnel call = %v\nwant %s", got, tt.want)
			}
			if !strings.Contains(out.String(), "Port forward closed.") {
				t.Errorf("output lacks the close message:\n%s", out.String())
			}
		})
	}
}

func TestGCEPortForwardFindsTheZoneFromTheName(t *testing.T) {
	t.Parallel()
	w := newIAPWorld(t)
	ctx, cancel := context.WithCancel(context.Background())
	w.tunnelCode = func(int) run.Result { cancel(); return run.Result{Err: context.Canceled} }
	var out strings.Builder
	deps := w.deps
	deps.Stdout, deps.Stderr, deps.Stdin = &out, &out, strings.NewReader("")

	code := execute(ctx, deps, []string{"gcp", "gce", "port-forward", "my-instance", "--remote", "8080"})

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, out.String())
	}
	want := "gcloud compute start-iap-tunnel my-instance 8080 --local-host-port=localhost:8080 --zone us-central1-a"
	if got := callsStarting(w.r, "gcloud compute start-iap-tunnel"); len(got) != 1 || got[0] != want {
		t.Errorf("tunnel calls = %v, want %q", got, want)
	}
}

func TestGCEPortForwardShowsTheGCPBadgeOnTheRail(t *testing.T) {
	t.Parallel()
	w := newIAPWorld(t)
	ctx, cancel := context.WithCancel(context.Background())
	w.tunnelCode = func(int) run.Result { cancel(); return run.Result{Err: context.Canceled} }
	var out strings.Builder
	deps := w.deps
	deps.Stdout, deps.Stderr, deps.Stdin = &out, &out, strings.NewReader("")
	deps.Progress, deps.Color, deps.ErrColor = true, true, true
	deps.Width = func() int { return 100 }

	code := execute(ctx, deps, []string{"gcp", "gce", "port-forward", "my-instance", "--remote", "8080", "--zone", "us-central1-a"})

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, out.String())
	}
	plain := ansi.Strip(out.String())
	for _, want := range []string{"╭  GCP  gce port-forward  my-instance", "◐ my-instance  connecting  :8080 → my-instance:8080", "╰ ■ my-instance  closed after "} {
		if !strings.Contains(plain, want) {
			t.Errorf("output lacks %q:\n%s", want, plain)
		}
	}
}

func TestGCEPortForwardStopsAfterFiveFailedTries(t *testing.T) {
	t.Parallel()
	w := newIAPWorld(t)
	w.tunnelCode = func(int) run.Result { return run.Result{Code: 1} }

	code, _, errOut := w.run("gcp", "gce", "port-forward", "my-instance", "--remote", "8080", "--zone", "us-central1-a")

	if code != 1 || w.tries != 5 {
		t.Errorf("code = %d, tries = %d; want 1 and 5", code, w.tries)
	}
	if !strings.Contains(errOut, "Giving up after 5 failed tries") {
		t.Errorf("stderr = %q", errOut)
	}
}

func TestGCEPortForwardUsageErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"no remote port", []string{"my-instance"}, "--remote needs a port"},
		{"a remote port that is too large", []string{"my-instance", "--remote", "70000"}, "--remote needs a port"},
		{"a bad local port", []string{"my-instance", "--remote", "80", "--local", "-1"}, "--local needs a port"},
		{"no instance, no terminal", []string{"--remote", "80"}, "name the instance"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newIAPWorld(t)

			code, _, errOut := w.run(append([]string{"gcp", "gce", "port-forward"}, tt.args...)...)

			if code != 1 || !strings.Contains(errOut, tt.want) {
				t.Errorf("code = %d, stderr = %q; want 1 and %q", code, errOut, tt.want)
			}
			if w.tries != 0 {
				t.Error("a tunnel started after a usage error")
			}
		})
	}
}

func TestGCEPortForwardChecksTheCredentialsFirst(t *testing.T) {
	t.Parallel()
	w := newIAPWorld(t)
	w.valid = false

	code, _, errOut := w.run("gcp", "gce", "port-forward", "my-instance", "--remote", "8080", "--zone", "us-central1-a")

	if code != 1 || !strings.Contains(errOut, "gcloud auth login") || w.tries != 0 {
		t.Errorf("code = %d, tries = %d, stderr = %q; want 1, no tunnel, and the fix", code, w.tries, errOut)
	}
}

func TestGCEPortForwardWithNoMatchNamesTheListCommand(t *testing.T) {
	t.Parallel()
	w := newIAPWorld(t)
	w.instance = "[]"
	w.r.Handle = func(ctx context.Context, c run.Cmd) run.Result {
		if strings.Join(c.Args, " ") == "compute instances list --filter name=nope --format=json" {
			return run.Result{Stdout: "[]"}
		}
		return w.handle(ctx, c)
	}

	code, _, errOut := w.run("gcp", "gce", "port-forward", "nope", "--remote", "8080")

	if code != 1 || !strings.Contains(errOut, `no instance named "nope"`) || w.tries != 0 {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
}
