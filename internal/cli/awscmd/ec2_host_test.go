package awscmd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/app/apptest"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshsetup"
)

// setupEnv is a temp home with a fake ssh-keygen and a fake ssh -G, so no test
// touches the real ~/.ssh.
type setupEnv struct {
	home string
	// dirs holds the SSH folders as the product finds them. They differ by OS.
	dirs sshsetup.Dirs
	deps Deps
	r    *run.Fake
}

// newSetupEnv makes deps with HOME in a temp folder. The fake ssh-keygen writes
// the key pair that -f names. The fake ssh -G knows a host entry only after the
// cloudkit SSH file holds it, so doctor sees what ck wrote.
func newSetupEnv(t *testing.T) *setupEnv {
	t.Helper()
	home := t.TempDir()
	e := &setupEnv{home: home, dirs: apptest.HostDirs(t, home)}
	e.r = &run.Fake{Handle: func(_ context.Context, c run.Cmd) run.Result {
		switch {
		case c.Name == "ssh-keygen":
			file := c.Args[slices.Index(c.Args, "-f")+1]
			if err := os.WriteFile(file, []byte("PRIVATE"), 0o600); err != nil {
				return run.Result{Err: err}
			}
			if err := os.WriteFile(file+".pub", []byte("ssh-ed25519 AAAANEW ck\n"), 0o600); err != nil {
				return run.Result{Err: err}
			}
		case c.Name == "ssh" && len(c.Args) == 3 && c.Args[0] == "-G" && c.Args[1] == "-F":
			return run.Result{Stdout: "host " + c.Args[2] + "\nuser me\nhostname " + c.Args[2] + "\nidentityfile ~/.ssh/id_rsa\n"}
		case c.Name == "ssh" && len(c.Args) == 2 && c.Args[0] == "-G":
			text, err := os.ReadFile(e.dirs.HostFile())
			if err != nil || !strings.Contains(string(text), "Host "+c.Args[1]+"\n") {
				return run.Result{Stdout: "host " + c.Args[1] + "\nuser me\nhostname " + c.Args[1] + "\n"}
			}
			return run.Result{Stdout: "host " + c.Args[1] + "\nuser tunnel\nhostname i-0123456789abcdef0\nidentityfile ~/.ssh/cloudkit/" + c.Args[1] +
				"\nproxycommand ck aws ec2 proxy %h %p --user %r --key ~/.ssh/cloudkit/" + c.Args[1] + ".pub --profile my-profile --region us-east-1\n"}
		}
		return run.Result{}
	}}
	e.deps = Deps{Deps: app.Deps{Runner: e.r,
		Getenv: func(k string) string {
			if k == "HOME" {
				return home
			}
			return ""
		},
	},
		AWSConnect: func(context.Context, aws.Target) (*aws.API, error) {
			return &aws.API{STS: okSTS{}, EC2: &fakeEC2{}, Region: "eu-west-1"}, nil
		},
	}
	return e
}

func (e *setupEnv) path(parts ...string) string {
	return filepath.Join(append([]string{e.home}, parts...)...)
}

func (e *setupEnv) read(t *testing.T, parts ...string) string {
	t.Helper()
	b, err := os.ReadFile(e.path(parts...))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (e *setupEnv) readHostFile(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(e.dirs.HostFile())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (e *setupEnv) hostFileExists() bool {
	_, err := os.Stat(e.dirs.HostFile())
	return err == nil
}

// includeLine is the line that setup puts in ~/.ssh/config.
func (e *setupEnv) includeLine() string { return e.dirs.IncludeLine() }

func (e *setupEnv) exists(parts ...string) bool {
	_, err := os.Stat(e.path(parts...))
	return err == nil
}

const wantTunnelEntry = `Host ec2-tunnel
    HostName i-0123456789abcdef0
    User tunnel
    IdentityFile ~/.ssh/cloudkit/ec2-tunnel
    RemoteForward 0.0.0.0:8080 localhost:8080
    ServerAliveInterval 30
    ExitOnForwardFailure yes
    ProxyCommand ck aws ec2 proxy %h %p --user %r --key ~/.ssh/cloudkit/ec2-tunnel.pub --profile my-profile --region us-east-1
`

func TestSetupTunnelWritesTheKeyTheEntryAndTheInclude(t *testing.T) {
	t.Parallel()
	e := newSetupEnv(t)

	code, out, errOut := runCLI(t, e.deps, "aws", "ec2", "host", "add", "--tunnel", "i-0123456789abcdef0", "--yes", "--profile", "my-profile", "--region", "us-east-1")

	if code != 0 {
		t.Fatalf("code = %d\nstdout: %s\nstderr: %s", code, out, errOut)
	}
	if got := e.readHostFile(t); got != wantTunnelEntry {
		t.Errorf("entry =\n%s\nwant\n%s", got, wantTunnelEntry)
	}
	if got := e.read(t, ".ssh", "config"); got != e.includeLine()+"\n" {
		t.Errorf("~/.ssh/config = %q", got)
	}
	if !e.exists(".ssh", "cloudkit", "ec2-tunnel") || !e.exists(".ssh", "cloudkit", "ec2-tunnel.pub") {
		t.Error("the key pair is missing")
	}
	keygen := callsStarting(e.r, "ssh-keygen")
	if len(keygen) != 1 || !strings.Contains(keygen[0], "-t ed25519") {
		t.Errorf("ssh-keygen calls = %v, want one ed25519 key", keygen)
	}
	// ck reads the new host entry back with ssh -G, as doctor does.
	if got := callsStarting(e.r, "ssh -G ec2-tunnel"); len(got) == 0 {
		t.Error("doctor did not read the entry")
	}
	for _, w := range []string{"ok    key pair", "ok    host entry", "ok    Include line"} {
		if !strings.Contains(errOut, w) {
			t.Errorf("stderr lacks the step %q:\n%s", w, errOut)
		}
	}
	if !strings.Contains(errOut, "ok    ec2-tunnel: ProxyCommand") || !strings.Contains(errOut, "Next: ck aws ec2 tunnel ec2-tunnel") || out != "" {
		t.Errorf("the steps and the next command are not on stderr alone.\nstdout: %s\nstderr: %s", out, errOut)
	}
}

func TestSetupSyncUsesEc2UserAndNoRemoteForward(t *testing.T) {
	t.Parallel()
	e := newSetupEnv(t)

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "host", "add", "tunnel", "--yes", "--profile", "my-profile")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	got := e.readHostFile(t)
	for _, want := range []string{"Host ec2-sync\n", "HostName i-0123456789abcdef0\n", "User ec2-user\n", "IdentityFile ~/.ssh/cloudkit/ec2-sync\n",
		"--key ~/.ssh/cloudkit/ec2-sync.pub --profile my-profile --region eu-west-1\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("entry does not hold %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "RemoteForward") {
		t.Errorf("a sync entry has a RemoteForward:\n%s", got)
	}
}

func TestSetupTakesTheProfileFromTheEnvironmentAndTheRegionFromTheSDK(t *testing.T) {
	t.Parallel()
	e := newSetupEnv(t)
	e.deps.Getenv = func(k string) string {
		switch k {
		case "HOME":
			return e.home
		case "AWS_PROFILE":
			return "env-profile"
		}
		return ""
	}

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "host", "add", "i-0123456789abcdef0", "--yes")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if got := e.readHostFile(t); !strings.Contains(got, "--profile env-profile --region eu-west-1\n") {
		t.Errorf("entry =\n%s", got)
	}
}

func TestSetupOptions(t *testing.T) {
	t.Parallel()
	e := newSetupEnv(t)

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "host", "add", "--tunnel", "i-0123456789abcdef0", "--yes",
		"--host", "my-box", "--user", "svc", "--port", "9090")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	got := e.readHostFile(t)
	for _, want := range []string{"Host my-box\n", "User svc\n", "RemoteForward 0.0.0.0:9090 localhost:9090\n", "--key ~/.ssh/cloudkit/my-box.pub"} {
		if !strings.Contains(got, want) {
			t.Errorf("entry does not hold %q:\n%s", want, got)
		}
	}
	if !e.exists(".ssh", "cloudkit", "my-box") {
		t.Error("the key is not named after the host")
	}
}

func TestSetupTwiceChangesNothingTheSecondTime(t *testing.T) {
	t.Parallel()
	e := newSetupEnv(t)
	args := []string{"aws", "ec2", "host", "add", "--tunnel", "i-0123456789abcdef0", "--yes", "--profile", "my-profile", "--region", "us-east-1"}
	if code, _, errOut := runCLI(t, e.deps, args...); code != 0 {
		t.Fatalf("first run: code = %d\n%s", code, errOut)
	}
	key := e.read(t, ".ssh", "cloudkit", "ec2-tunnel")

	code, _, errOut := runCLI(t, e.deps, args...)

	if code != 0 {
		t.Fatalf("second run: code = %d\n%s", code, errOut)
	}
	if got := e.read(t, ".ssh", "config"); strings.Count(got, e.includeLine()+"\n") != 1 { // the temp folder holds the test name, so count whole lines
		t.Errorf("~/.ssh/config = %q, want one Include line", got)
	}
	if got := e.readHostFile(t); got != wantTunnelEntry {
		t.Errorf("entry changed:\n%s", got)
	}
	if e.read(t, ".ssh", "cloudkit", "ec2-tunnel") != key {
		t.Error("the key changed")
	}
	if got := callsStarting(e.r, "ssh-keygen"); len(got) != 1 {
		t.Errorf("ssh-keygen calls = %v, want only the one of the first run", got)
	}
}

func TestSetupKeepsAnExistingKey(t *testing.T) {
	t.Parallel()
	e := newSetupEnv(t)
	if err := os.MkdirAll(e.path(".ssh", "cloudkit"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.path(".ssh", "cloudkit", "ec2-tunnel"), []byte("MINE"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.path(".ssh", "cloudkit", "ec2-tunnel.pub"), []byte("ssh-ed25519 AAAAMINE\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "host", "add", "--tunnel", "i-0123456789abcdef0", "--yes")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if e.read(t, ".ssh", "cloudkit", "ec2-tunnel") != "MINE" {
		t.Error("the private key changed")
	}
	if got := callsStarting(e.r, "ssh-keygen"); len(got) != 0 {
		t.Errorf("ssh-keygen ran: %v", got)
	}
}

func TestSetupAddsTheIncludeAtTheTopOfAConfigThatExists(t *testing.T) {
	t.Parallel()
	e := newSetupEnv(t)
	if err := os.MkdirAll(e.path(".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	seed := "Host work\n    HostName work.example.com\n"
	if err := os.WriteFile(e.path(".ssh", "config"), []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "host", "add", "i-0123456789abcdef0", "--yes")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if got, want := e.read(t, ".ssh", "config"), e.includeLine()+"\n\n"+seed; got != want {
		t.Errorf("~/.ssh/config =\n%s\nwant\n%s", got, want)
	}
}

func TestSetupDryRunChangesNothing(t *testing.T) {
	t.Parallel()
	e := newSetupEnv(t)

	code, out, errOut := runCLI(t, e.deps, "aws", "ec2", "host", "add", "--tunnel", "i-0123456789abcdef0", "--dry-run", "--profile", "my-profile", "--region", "us-east-1")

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
	if got := callsStarting(e.r, "ssh-keygen"); len(got) != 0 {
		t.Errorf("ssh-keygen ran: %v", got)
	}
	if got := callsStarting(e.r, "ssh -G"); len(got) != 0 {
		t.Errorf("doctor ran in a dry run: %v", got)
	}
	for _, want := range []string{"[dry-run]", "key pair", "RemoteForward 0.0.0.0:8080 localhost:8080", e.includeLine()} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr does not show %q:\n%s", want, errOut)
		}
	}
	if out != "" {
		t.Errorf("stdout = %q, want nothing", out)
	}
}

func TestSetupAsksBeforeTheIncludeAndFailsFirstWithNoTerminal(t *testing.T) {
	t.Parallel()
	e := newSetupEnv(t)

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "host", "add", "--tunnel", "i-0123456789abcdef0")

	if code != 1 || !strings.Contains(errOut, "--yes") {
		t.Errorf("code = %d, stderr = %q; want 1 and the --yes hint", code, errOut)
	}
	entries, _ := os.ReadDir(e.home)
	if len(entries) != 0 {
		t.Errorf("setup changed %d things before the question", len(entries))
	}
	if got := callsStarting(e.r, "ssh-keygen"); len(got) != 0 {
		t.Errorf("ssh-keygen ran before the question: %v", got)
	}
}

func TestSetupDoesNotAskWhenTheIncludeIsThere(t *testing.T) {
	t.Parallel()
	e := newSetupEnv(t)
	if err := os.MkdirAll(e.path(".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.path(".ssh", "config"), []byte(e.includeLine()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "host", "add", "--tunnel", "i-0123456789abcdef0", "--profile", "my-profile", "--region", "us-east-1")

	if code != 0 {
		t.Fatalf("code = %d, want 0 with no question and no terminal\n%s", code, errOut)
	}
}

func TestSetupFindsAnInstanceByName(t *testing.T) {
	t.Parallel()
	e := newSetupEnv(t)

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "host", "add", "tunnel", "--yes")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if got := e.readHostFile(t); !strings.Contains(got, "HostName i-0123456789abcdef0\n") {
		t.Errorf("the HostName is not the instance ID:\n%s", got)
	}
}

func TestSetupUsageErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"--port on a sync", []string{"i-0123456789abcdef0", "--port", "9090"}, "--port"},
		{"a port that is too high", []string{"--tunnel", "i-0123456789abcdef0", "--port", "70000"}, "--port"},
		{"a host name with a slash", []string{"--tunnel", "i-0123456789abcdef0", "--host", "../x"}, "host name"},
		{"a user with a space", []string{"--tunnel", "i-0123456789abcdef0", "--user", "a b"}, "--user"},
		{"a profile with a newline", []string{"--tunnel", "i-0123456789abcdef0", "--profile", "a\nHost x"}, "profile"},
		{"no instance, no terminal", []string{"--tunnel"}, "name the instance"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newSetupEnv(t)

			code, _, errOut := runCLI(t, e.deps, append([]string{"aws", "ec2", "host", "add"}, append(tt.args, "--yes")...)...)

			if code != 1 || !strings.Contains(errOut, tt.want) {
				t.Errorf("code = %d, stderr = %q; want 1 and %q", code, errOut, tt.want)
			}
			if entries, _ := os.ReadDir(e.home); len(entries) != 0 {
				t.Errorf("setup changed files after a usage error")
			}
		})
	}
}

func TestSetupStopsWhenSSHKeygenIsMissing(t *testing.T) {
	t.Parallel()
	e := newSetupEnv(t)
	e.r.Missing = []string{"ssh-keygen"}

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "host", "add", "--tunnel", "i-0123456789abcdef0", "--yes")

	if code != 1 || !strings.Contains(errOut, "ssh-keygen is not installed") {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
	if e.hostFileExists() {
		t.Error("an entry was written with no key")
	}
}

func TestSetupDoctorFailureGivesExitCodeOne(t *testing.T) {
	t.Parallel()
	e := newSetupEnv(t)
	e.deps.AWSConnect = func(context.Context, aws.Target) (*aws.API, error) {
		return &aws.API{STS: badSTS{}, EC2: &fakeEC2{}}, nil
	}

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "host", "add", "--tunnel", "i-0123456789abcdef0", "--yes", "--profile", "my-profile", "--region", "us-east-1")

	if code != 1 || !strings.Contains(errOut, "fail  AWS credentials") || strings.Contains(errOut, "Next:") {
		t.Errorf("code = %d; want 1, the failed credentials step, and no next command:\n%s", code, errOut)
	}
	if !e.hostFileExists() {
		t.Error("the entry is gone: doctor only reports")
	}
}

func setupTunnel(t *testing.T, e *setupEnv, host string) {
	t.Helper()
	args := []string{"aws", "ec2", "host", "add", "--tunnel", "i-0123456789abcdef0", "--yes", "--host", host, "--profile", "my-profile", "--region", "us-east-1"}
	if code, _, errOut := runCLI(t, e.deps, args...); code != 0 {
		t.Fatalf("setup %s: code = %d\n%s", host, code, errOut)
	}
}

func TestSetupRemoveDeletesTheKeyTheEntryAndTheLastInclude(t *testing.T) {
	t.Parallel()
	e := newSetupEnv(t)
	setupTunnel(t, e, "one")
	setupTunnel(t, e, "two")

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "host", "rm", "one", "--yes")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if e.exists(".ssh", "cloudkit", "one") || e.exists(".ssh", "cloudkit", "one.pub") {
		t.Error("the key pair of one is still there")
	}
	if !e.exists(".ssh", "cloudkit", "two") {
		t.Error("the key of two is gone")
	}
	cfg := e.readHostFile(t)
	if strings.Contains(cfg, "Host one") || !strings.Contains(cfg, "Host two") {
		t.Errorf("entries =\n%s", cfg)
	}
	if !strings.Contains(e.read(t, ".ssh", "config"), "Include") {
		t.Error("the Include went while an entry is left")
	}

	code, _, errOut = runCLI(t, e.deps, "aws", "ec2", "host", "rm", "two", "--yes")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if got := e.read(t, ".ssh", "config"); strings.Contains(got, "Include") {
		t.Errorf("~/.ssh/config = %q, want no Include when no entry is left", got)
	}
}

func TestSetupRemoveAsksFirst(t *testing.T) {
	t.Parallel()
	e := newSetupEnv(t)
	setupTunnel(t, e, "one")

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "host", "rm", "one")

	if code != 1 || !strings.Contains(errOut, "--yes") {
		t.Errorf("code = %d, stderr = %q; want 1 and the --yes hint", code, errOut)
	}
	if !e.exists(".ssh", "cloudkit", "one") || !strings.Contains(e.readHostFile(t), "Host one") {
		t.Error("remove deleted something before the answer")
	}
}

func TestSetupRemoveOfAnUnknownHost(t *testing.T) {
	t.Parallel()
	e := newSetupEnv(t)
	setupTunnel(t, e, "one")

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "host", "rm", "nope", "--yes")

	if code != 1 || !strings.Contains(errOut, `"nope"`) || !strings.Contains(errOut, "one") {
		t.Errorf("code = %d, stderr = %q; want 1, the unknown host, and the known hosts", code, errOut)
	}
	if !e.exists(".ssh", "cloudkit", "one") {
		t.Error("remove deleted the key of another host")
	}
}

func TestSetupWithJSONPrintsOnlyTheChecksOnStdout(t *testing.T) {
	t.Parallel()
	e := newSetupEnv(t)

	code, out, errOut := runCLI(t, e.deps, "aws", "ec2", "host", "add", "--tunnel", "i-0123456789abcdef0", "--yes", "-o", "json", "--profile", "my-profile", "--region", "us-east-1")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	var checks []map[string]string
	if err := json.Unmarshal([]byte(out), &checks); err != nil || len(checks) == 0 {
		t.Fatalf("stdout is not the JSON of the checks: %v\n%s", err, out)
	}
	if !strings.Contains(errOut, "ok    ") || strings.Contains(errOut, "\x1b[") {
		t.Errorf("stderr should hold the plain step list:\n%s", errOut)
	}
}

func TestHostLsListsTheEntriesOfThisCloud(t *testing.T) {
	t.Parallel()
	e := newSetupEnv(t)
	apptest.WriteHostFile(t, e.home, apptest.BothCloudsHostFile)

	code, out, errOut := runCLI(t, e.deps, "aws", "ec2", "host", "ls")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	want := "HOST        INSTANCE             USER      KIND\n" +
		"ec2-sync    i-0123456789abcdef0  ec2-user  sync\n" +
		"ec2-tunnel  i-0123456789abcdef0  tunnel    tunnel\n"
	if out != want {
		t.Errorf("stdout =\n%s\nwant\n%s", out, want)
	}
}

func TestHostLsJSON(t *testing.T) {
	t.Parallel()
	e := newSetupEnv(t)
	apptest.WriteHostFile(t, e.home, apptest.BothCloudsHostFile)

	code, out, errOut := runCLI(t, e.deps, "aws", "ec2", "host", "ls", "-o", "json")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	var got []map[string]string
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	if len(got) != 2 || got[1]["host"] != "ec2-tunnel" || got[1]["kind"] != "tunnel" || got[1]["instance"] != "i-0123456789abcdef0" || got[1]["user"] != "tunnel" {
		t.Errorf("JSON = %v, want the two EC2 entries with host, instance, user, and kind", got)
	}
	if _, ok := got[0]["ProxyCommand"]; ok {
		t.Error("the JSON holds the ProxyCommand: it is not a column")
	}
}

func TestHostLsWithNoFileSaysHowToAddOne(t *testing.T) {
	t.Parallel()
	e := newSetupEnv(t)

	code, out, _ := runCLI(t, e.deps, "aws", "ec2", "host", "ls", "-o", "json")

	if code != 0 || strings.TrimSpace(out) != "[]" {
		t.Errorf("code = %d, stdout = %q; want 0 and an empty list", code, out)
	}
	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "host", "ls")
	if code != 0 || !strings.Contains(errOut, "ck aws ec2 host add") {
		t.Errorf("code = %d, stderr = %q; want 0 and the add command", code, errOut)
	}
}

func TestHostLsWithNoEntryOnATerminalHasTheMarksAndNoTable(t *testing.T) {
	t.Parallel()
	e := newSetupEnv(t)

	code, out, errOut := runCLI(t, railDeps(e.deps, 100), "aws", "ec2", "host", "ls")

	plain := escapeCodes.ReplaceAllString(errOut, "")
	if code != 0 || out != "" || plain != "▲ No host entry\n● Add one with: ck aws ec2 host add\n" {
		t.Errorf("code = %d\nstdout: %q\nstderr: %q", code, out, plain)
	}
}

func TestTheSetupGroupIsGone(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"aws", "ec2", "setup"}, {"aws", "ec2", "setup", "sync", "web"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			code, _, errOut := runCLI(t, Deps{}, args...)
			if code != 1 || !strings.Contains(errOut, `unknown command "setup"`) {
				t.Errorf("code = %d, stderr = %q; want an unknown command", code, errOut)
			}
		})
	}
}
