package sshrun

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// fakeCloud stands in for a cloud part, so no test calls a cloud.
type fakeCloud struct {
	hostErr  error
	credsErr error
	ip       IP
	ipErr    error

	mu        sync.Mutex
	credsSeen []string
}

func (c *fakeCloud) CheckHost(h Host) error {
	if c.hostErr != nil {
		return c.hostErr
	}
	if !strings.HasPrefix(h.HostName, "i-") {
		return errors.New("HostName is not an instance ID (got '" + h.HostName + "')")
	}
	return nil
}

func (c *fakeCloud) CheckCredentials(_ context.Context, h Host) error {
	c.mu.Lock()
	c.credsSeen = append(c.credsSeen, h.Alias)
	c.mu.Unlock()
	return c.credsErr
}

func (c *fakeCloud) LookupIP(context.Context, Host) (IP, error) { return c.ip, c.ipErr }

func (c *fakeCloud) Addresses(context.Context, Host) (Addresses, error) { return Addresses{}, nil }

func (c *fakeCloud) PushKey(context.Context, Host, string, string) error { return nil }

func (c *fakeCloud) KeyFile() string { return "" }

const syncEntry = `host ec2-sync
user ec2-user
hostname i-0123456789abcdef0
identityfile ~/.ssh/k
proxycommand sh -c "aws ssm start-session --target %h --document-name AWS-StartSSHSession --parameters 'portNumber=%p' --region us-east-1 --profile my-profile"
`

type harness struct {
	t      *testing.T
	runner *run.Fake
	cloud  *fakeCloud
	errOut *bytes.Buffer
	dir    string
	client *Client
	// tool picks the result of a call of ssh -N or rsync.
	tool func(ctx context.Context, c run.Cmd) run.Result
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{t: t, cloud: &fakeCloud{ip: IP{Address: "203.0.113.7"}}, errOut: &bytes.Buffer{}, dir: t.TempDir()}
	h.runner = &run.Fake{Handle: func(ctx context.Context, c run.Cmd) run.Result {
		line := c.String()
		switch {
		case strings.HasPrefix(line, "ssh -G ec2-tunnel"):
			return run.Result{Stdout: tunnelConfig}
		case strings.HasPrefix(line, "ssh -G ec2-sync"):
			return run.Result{Stdout: syncEntry}
		case strings.HasPrefix(line, "ssh -G "):
			alias := c.Args[len(c.Args)-1]
			return run.Result{Stdout: "host " + alias + "\nhostname " + alias + "\n"}
		}
		if h.tool != nil {
			return h.tool(ctx, c)
		}
		return run.Result{}
	}}
	u := &ui.UI{Out: &bytes.Buffer{}, Err: h.errOut, In: strings.NewReader("")}
	h.client = &Client{
		Runner: h.runner,
		Cloud:  h.cloud,
		CloudOf: func(proxy string) string {
			if strings.Contains(proxy, "ssm start-session") {
				return "aws"
			}
			return ""
		},
		Tools:   []run.Tool{run.AWS},
		UI:      u,
		LockDir: h.dir,
		Loop: &Loop{UI: u, Jitter: func() float64 { return 0 },
			Sleep: func(ctx context.Context, _ time.Duration) error { return ctx.Err() }},
	}
	return h
}

func (h *harness) calls(prefix string) []string {
	var out []string
	for _, c := range h.runner.Calls() {
		if strings.HasPrefix(c.String(), prefix) {
			out = append(out, c.String())
		}
	}
	return out
}

func TestTunnelRunsSSHWithTheForwardAndTheBanner(t *testing.T) {
	t.Parallel()
	h := newHarness(t)

	err := h.client.Tunnel(context.Background(), "ec2-tunnel")

	if err != nil {
		t.Fatalf("Tunnel = %v", err)
	}
	got := h.calls("ssh -N")
	want := "ssh -N -o ServerAliveInterval=10 -o ServerAliveCountMax=3 -o ExitOnForwardFailure=yes -o ConnectTimeout=20 ec2-tunnel"
	if len(got) != 1 || got[0] != want {
		t.Errorf("ssh calls = %v, want [%s]", got, want)
	}
	for _, s := range []string{"i-0123456789abcdef0", "profile: my-profile", "203.0.113.7:8080", "localhost:8080", "Press Ctrl+C"} {
		if !strings.Contains(h.errOut.String(), s) {
			t.Errorf("banner does not contain %q:\n%s", s, h.errOut.String())
		}
	}
	if strings.Contains(h.errOut.String(), "loopback") {
		t.Errorf("banner has the loopback note for a 0.0.0.0 forward:\n%s", h.errOut.String())
	}
}

func TestTunnelConfigErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, alias, want string
		missing           []string
	}{
		{"no entry", "nohost", "not an instance ID", nil},
		{"no RemoteForward", "ec2-sync", "no RemoteForward", nil},
		{"ssh missing", "ec2-tunnel", "ssh is not installed", []string{"ssh"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			h.runner.Missing = tt.missing

			err := h.client.Tunnel(context.Background(), tt.alias)

			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want it to contain %q", err, tt.want)
			}
			if len(h.calls("ssh -N")) != 0 {
				t.Error("the tunnel started after a config error")
			}
		})
	}
}

func TestTunnelStopsWhenTheCredentialsFail(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.cloud.credsErr = errors.New("the SSO login failed")

	err := h.client.Tunnel(context.Background(), "ec2-tunnel")

	if err == nil || !strings.Contains(err.Error(), "SSO login failed") {
		t.Errorf("err = %v", err)
	}
	if len(h.calls("ssh -N")) != 0 {
		t.Error("the tunnel started with bad credentials")
	}
}

func TestTunnelGoesOnWhenTheIPLookupFails(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.cloud.ipErr = errors.New("throttled")

	if err := h.client.Tunnel(context.Background(), "ec2-tunnel"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.errOut.String(), "<unknown>") {
		t.Errorf("banner = %q, want <unknown> for the IP", h.errOut.String())
	}
}

func TestTunnelIsRefusedWhileAnotherHoldsTheLock(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	held, err := Acquire(filepath.Join(h.dir, TunnelLock("ec2-tunnel")))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Release() }()

	err = h.client.Tunnel(context.Background(), "ec2-tunnel")

	if err == nil || !strings.Contains(err.Error(), "already running") || !strings.Contains(err.Error(), "kill ") {
		t.Errorf("err = %v, want the running tunnel and the kill command", err)
	}
	if len(h.calls("ssh -N")) != 0 {
		t.Error("a second tunnel started")
	}
}

func TestCtrlCStopsTheTunnelAndReleasesTheLock(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	h.tool = func(ctx context.Context, _ run.Cmd) run.Result {
		close(started)
		<-ctx.Done()
		return run.Result{Err: ctx.Err()}
	}
	done := make(chan error, 1)
	go func() { done <- h.client.Tunnel(ctx, "ec2-tunnel") }()
	<-started

	cancel()

	if err := <-done; err != nil {
		t.Errorf("Tunnel after Ctrl+C = %v, want nil: Ctrl+C is the normal close", err)
	}
	assertNoLockFile(t, h.dir)
	if !strings.Contains(h.errOut.String(), "Tunnel closed") {
		t.Errorf("stderr = %q, want 'Tunnel closed'", h.errOut.String())
	}
}

func TestSyncPushAndPull(t *testing.T) {
	t.Parallel()
	src := localDir(t) + "/"
	tests := []struct {
		name, from, to, direction string
	}{
		{"push", src, "ec2-sync:/data", "push"},
		{"pull", "ec2-sync:/data/", localDir(t), "pull"},
		{"an empty remote path is the home folder", src, "ec2-sync:", "push"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)

			err := h.client.Sync(context.Background(), SyncOptions{Source: tt.from, Dest: tt.to})

			if err != nil {
				t.Fatal(err)
			}
			got := h.calls("rsync")
			want := `rsync -az --partial -e 'ssh -o ServerAliveInterval=10 -o ServerAliveCountMax=3 -o ConnectTimeout=20' ` + shellWord(tt.from) + " " + shellWord(tt.to)
			if len(got) != 1 || got[0] != want {
				t.Errorf("rsync = %v\nwant [%s]", got, want)
			}
			if !strings.Contains(h.errOut.String(), tt.direction) || !strings.Contains(h.errOut.String(), "i-0123456789abcdef0") {
				t.Errorf("banner = %q", h.errOut.String())
			}
		})
	}
}

func TestSyncPassesItsFlagsToRsync(t *testing.T) {
	t.Parallel()
	h := newHarness(t)

	err := h.client.Sync(context.Background(), SyncOptions{
		Source: localDir(t), Dest: "ec2-sync:/data",
		Delete: true, DryRun: true, Excludes: []string{"node_modules", ".git"},
	})

	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(h.calls("rsync"), "")
	for _, want := range []string{"--exclude node_modules --exclude .git", "--delete", "--dry-run"} {
		if !strings.Contains(got, want) {
			t.Errorf("rsync %q does not contain %q", got, want)
		}
	}
}

func TestSyncRefusesBadArguments(t *testing.T) {
	t.Parallel()
	local := localDir(t)
	tests := []struct {
		name string
		opts SyncOptions
		want string
	}{
		{"two local paths", SyncOptions{Source: local, Dest: localDir(t)}, "both local"},
		{"two remote paths of one entry", SyncOptions{Source: "ec2-sync:/a", Dest: "ec2-sync:/b"}, "two different entries"},
		{"a missing local source", SyncOptions{Source: local + "/nope", Dest: "ec2-sync:/data"}, "does not exist"},
		{"watch with dry run", SyncOptions{Source: local, Dest: "ec2-sync:/data", Watch: true, DryRun: true}, "--watch and --dry-run"},
		{"an unknown host", SyncOptions{Source: local, Dest: "nohost:/data"}, "not an instance ID"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)

			err := h.client.Sync(context.Background(), tt.opts)

			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want it to contain %q", err, tt.want)
			}
			if len(h.calls("rsync")) != 0 {
				t.Error("rsync ran after a bad argument")
			}
		})
	}
}

func TestSyncNeedsRsyncAndValidCredentials(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.runner.Missing = []string{"rsync"}
	if err := h.client.Sync(context.Background(), SyncOptions{Source: localDir(t), Dest: "ec2-sync:/d"}); err == nil || !strings.Contains(err.Error(), "rsync is not installed") {
		t.Errorf("err = %v, want rsync named", err)
	}

	h = newHarness(t)
	h.cloud.credsErr = errors.New("credentials are not valid")
	if err := h.client.Sync(context.Background(), SyncOptions{Source: localDir(t), Dest: "ec2-sync:/d"}); err == nil {
		t.Error("Sync ran with bad credentials")
	}
	if len(h.calls("rsync")) != 0 {
		t.Error("rsync ran with bad credentials")
	}
}

func TestSyncLocks(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		heldPath string
		opts     func(local string) SyncOptions
		blocked  bool
	}{
		{"the same remote path is refused", "/data", func(l string) SyncOptions { return SyncOptions{Source: l, Dest: "ec2-sync:/data"} }, true},
		{"a trailing slash shares the lock", "/data", func(l string) SyncOptions { return SyncOptions{Source: l, Dest: "ec2-sync:/data/"} }, true},
		{"a pull of a pushed path is refused", "/data", func(l string) SyncOptions { return SyncOptions{Source: "ec2-sync:/data", Dest: l} }, true},
		{"another path runs", "/other", func(l string) SyncOptions { return SyncOptions{Source: l, Dest: "ec2-sync:/data"} }, false},
		{"an unsafe character makes another lock", "/a_b", func(l string) SyncOptions { return SyncOptions{Source: l, Dest: "ec2-sync:/a/b"} }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			held, err := Acquire(filepath.Join(h.dir, SyncLock("ec2-sync", tt.heldPath)))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = held.Release() }()

			err = h.client.Sync(context.Background(), tt.opts(localDir(t)))

			if tt.blocked && (err == nil || !strings.Contains(err.Error(), "already running")) {
				t.Errorf("err = %v, want the sync refused", err)
			}
			if !tt.blocked && err != nil {
				t.Errorf("err = %v, want the sync to run", err)
			}
		})
	}
}

func TestSyncReleasesTheLockOnSuccessAndOnError(t *testing.T) {
	t.Parallel()
	for _, code := range []int{0, 23} {
		h := newHarness(t)
		h.tool = func(context.Context, run.Cmd) run.Result { return run.Result{Code: code} }

		err := h.client.Sync(context.Background(), SyncOptions{Source: localDir(t), Dest: "ec2-sync:/data"})

		if run.ExitCode(err) != code {
			t.Errorf("exit = %d, want %d", run.ExitCode(err), code)
		}
		assertNoLockFile(t, h.dir)
	}
}

func TestCtrlCStopsAWatchAndReleasesTheLock(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	ctx, cancel := context.WithCancel(context.Background())
	var once sync.Once
	started := make(chan struct{})
	h.tool = func(ctx context.Context, _ run.Cmd) run.Result {
		once.Do(func() { close(started) })
		<-ctx.Done()
		return run.Result{Err: ctx.Err()}
	}
	src := localDir(t)
	done := make(chan error, 1)
	go func() {
		done <- h.client.Sync(ctx, SyncOptions{Source: src, Dest: "ec2-sync:/data", Watch: true})
	}()
	<-started

	cancel()

	if err := <-done; err != nil {
		t.Errorf("Sync --watch after Ctrl+C = %v, want nil", err)
	}
	assertNoLockFile(t, h.dir)
}

func TestCtrlCStopsAOneShotSyncWithCode130(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	ctx, cancel := context.WithCancel(context.Background())
	h.tool = func(context.Context, run.Cmd) run.Result {
		cancel()
		return run.Result{Err: context.Canceled}
	}

	err := h.client.Sync(ctx, SyncOptions{Source: localDir(t), Dest: "ec2-sync:/data"})

	if run.ExitCode(err) != 130 {
		t.Errorf("exit = %d, want 130", run.ExitCode(err))
	}
	assertNoLockFile(t, h.dir)
}

// localDir makes a folder that Sync reads as a local path on every OS. A
// t.TempDir path on Windows starts with C:\, and IsRemote reads that as the
// host C, as rsync does. A relative name has no colon, so it stays local. The
// folder is under the folder of the test, and the test removes it at the end.
func localDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp(".", "local-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	// Windows reads ./x as well, and a path with no backslash needs no quotes
	// in the rsync command that a test compares.
	return filepath.ToSlash(dir)
}

func TestIsRemoteReadsADriveLetterAsAHost(t *testing.T) {
	t.Parallel()
	tests := []struct {
		path string
		want bool
	}{
		{"ec2-sync:/data", true},
		{"ec2-sync:", true},
		{`C:\Users\me`, true},
		{"C:/Users/me", true},
		{`./C:\Users\me`, false},
		{"./a:b", false},
		{"/data", false},
		{"data", false},
	}
	for _, tt := range tests {
		if got := IsRemote(tt.path); got != tt.want {
			t.Errorf("IsRemote(%q) = %v, want %v", tt.path, got, tt.want)
		}
	}
}

func assertNoLockFile(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".lock") {
			t.Errorf("lock file %s is left after the end", e.Name())
		}
	}
}

// shellWord quotes s the way the log of --verbose does, so a test can match
// a logged line.
func shellWord(s string) string {
	return strings.TrimPrefix(run.Cmd{Name: "x", Args: []string{s}}.String(), "x ")
}

func TestTunnelNeverRunsACommandOnTheInstance(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	tries := 0
	h.tool = func(context.Context, run.Cmd) run.Result {
		tries++
		if tries < 3 {
			return run.Result{Code: 255}
		}
		return run.Result{}
	}

	if err := h.client.Tunnel(context.Background(), "ec2-tunnel"); err != nil {
		t.Fatal(err)
	}

	if got := h.calls("ssh -o ClearAllForwardings=yes"); len(got) != 0 {
		t.Errorf("calls that run a command on the instance = %v, want none", got)
	}
	if got := len(h.calls("ssh -N")); got != 3 {
		t.Errorf("ssh -N tries = %d, want 3", got)
	}
}

func TestTunnelStopsAtOnceWhenThePortIsTaken(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.tool = func(context.Context, run.Cmd) run.Result {
		return run.Result{Code: 255, Stderr: "Warning: remote port forwarding failed for listen port 8080\n"}
	}

	err := h.client.Tunnel(context.Background(), "ec2-tunnel")

	if err == nil || !strings.Contains(err.Error(), "another session holds port 8080") || !strings.Contains(err.Error(), "90 seconds") {
		t.Errorf("err = %v, want a message about another session and 90 seconds", err)
	}
	if got := len(h.calls("ssh -N")); got != 1 {
		t.Errorf("ssh -N tries = %d, want 1: a port failure must not try again", got)
	}
	if strings.Contains(h.errOut.String(), "Reconnecting") {
		t.Errorf("stderr = %q, want no reconnect", h.errOut.String())
	}
	if !strings.Contains(h.errOut.String(), "remote port forwarding failed") {
		t.Errorf("stderr = %q, want the ssh message on the terminal too", h.errOut.String())
	}
	assertNoLockFile(t, h.dir)
}

func TestTunnelStillReconnectsOnANormalDrop(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	tries := 0
	h.tool = func(context.Context, run.Cmd) run.Result {
		tries++
		if tries == 1 {
			return run.Result{Code: 255, Stderr: "Connection to i-0123456789abcdef0 closed by remote host.\n"}
		}
		return run.Result{}
	}

	if err := h.client.Tunnel(context.Background(), "ec2-tunnel"); err != nil {
		t.Fatal(err)
	}

	if got := len(h.calls("ssh -N")); got != 2 {
		t.Errorf("ssh -N tries = %d, want 2", got)
	}
}

func TestTheLockComesBeforeTheCredentialCheck(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		lock string
		run  func(h *harness) error
	}{
		{"tunnel", TunnelLock("ec2-tunnel"), func(h *harness) error {
			return h.client.Tunnel(context.Background(), "ec2-tunnel")
		}},
		{"sync", SyncLock("ec2-sync", "/data"), func(h *harness) error {
			return h.client.Sync(context.Background(), SyncOptions{Source: localDir(t), Dest: "ec2-sync:/data"})
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			h.cloud.credsErr = errors.New("the SSO session expired")
			held, err := Acquire(filepath.Join(h.dir, tt.lock))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = held.Release() }()

			err = tt.run(h)

			if _, ok := errors.AsType[*HeldError](err); !ok {
				t.Errorf("err = %v, want a *HeldError", err)
			}
			if len(h.cloud.credsSeen) != 0 {
				t.Errorf("credentials were checked %d times with the lock held, want 0: a login would run", len(h.cloud.credsSeen))
			}
		})
	}
}
