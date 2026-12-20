package cli

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/ec2instanceconnect"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app/apptest"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

// Public keys of the two entries. They are test keys, and no private half exists.
const (
	keyEC2 = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIEC2EC2EC2EC2EC2EC2EC2EC2EC2EC2EC2EC2EC2EC2 me@laptop"
	keyGCE = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGCEGCEGCEGCEGCEGCEGCEGCEGCEGCEGCEGCEGCEGCEG gce@laptop"

	remoteBase = "rsync -az --partial -e 'ssh -o StrictHostKeyChecking=accept-new -o ConnectTimeout=20'"
)

// pushRecorder is the fake EC2 Instance Connect. It writes to the log of the fake
// ssh, so a test can check the order of events.
type pushRecorder struct{ w *directWorld }

func (p pushRecorder) SendSSHPublicKey(_ context.Context, in *ec2instanceconnect.SendSSHPublicKeyInput, _ ...func(*ec2instanceconnect.Options)) (*ec2instanceconnect.SendSSHPublicKeyOutput, error) {
	p.w.log("push " + sdk.ToString(in.InstanceId) + " " + sdk.ToString(in.InstanceOSUser) + " " + sdk.ToString(in.SSHPublicKey))
	return &ec2instanceconnect.SendSSHPublicKeyOutput{Success: true}, nil
}

// directWorld adds what --direct needs to syncWorld: the agent, the port test on A,
// the addresses, and the key push.
type directWorld struct {
	*syncWorld
	home string

	// Answers of the fakes.
	agentOut    string // what ssh-add -L prints
	agentCode   int
	portCode    int // exit code of the port test
	portStderr  string
	privateIP   string
	publicIP    string
	gcePrivate  string
	gcePublic   string
	agentSocket string

	mu   sync.Mutex
	logs []string
}

func newDirectWorld(t *testing.T) *directWorld {
	t.Helper()
	w := &directWorld{
		syncWorld: newSyncWorld(t), home: t.TempDir(),
		agentOut: keyEC2 + "\n" + keyGCE + "\n", privateIP: "10.0.0.5", publicIP: "203.0.113.7",
		gcePrivate: "10.1.0.9", gcePublic: "198.51.100.4", agentSocket: "/tmp/agent.sock",
	}
	w.writeKey(".ssh/k.pub", keyEC2)
	w.writeKey(".ssh/google_compute_engine.pub", keyGCE)
	w.r.Handle = w.handleDirect
	base := w.deps.Getenv
	w.deps.Getenv = func(k string) string {
		switch k {
		case "HOME":
			return w.home
		case "SSH_AUTH_SOCK":
			return w.agentSocket
		}
		return base(k)
	}
	w.deps.Clouds = withAWS(func(context.Context, aws.Target) (*aws.API, error) {
		inst := ec2types.Instance{InstanceId: sdk.String("i-0123456789abcdef0"), PrivateIpAddress: nonEmpty(w.privateIP), PublicIpAddress: nonEmpty(w.publicIP)}
		return &aws.API{STS: okSTS{}, EC2: &fakeEC2{Instances: []ec2types.Instance{inst}}, InstanceConnect: pushRecorder{w}}, nil
	})
	return w
}

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return sdk.String(s)
}

func (w *directWorld) writeKey(rel, content string) {
	w.t.Helper()
	path := filepath.Join(w.home, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content+"\n"), 0o600); err != nil {
		w.t.Fatal(err)
	}
}

func (w *directWorld) log(s string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.logs = append(w.logs, s)
}

func (w *directWorld) order() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.logs)
}

func (w *directWorld) handleDirect(ctx context.Context, c run.Cmd) run.Result {
	last := ""
	if len(c.Args) > 0 {
		last = c.Args[len(c.Args)-1]
	}
	switch {
	case c.Name == "ssh-add":
		w.log("ssh-add")
		return run.Result{Stdout: w.agentOut, Code: w.agentCode}
	case c.Name == "ssh" && strings.Contains(last, "/dev/tcp/"):
		w.log("port-test " + last)
		return run.Result{Code: w.portCode, Stderr: w.portStderr}
	case c.Name == "ssh" && slices.Contains(c.Args, "-A"):
		w.log("ssh-rsync")
		return run.Result{}
	case c.Name == "ssh" && slices.Equal(c.Args[:min(3, len(c.Args))], []string{"-G", "-F", "none"}):
		return run.Result{Stdout: "host x\nidentityfile ~/.ssh/id_rsa\n"}
	case c.Name == "gcloud" && slices.Contains(c.Args, "describe"):
		return run.Result{Stdout: `{"name":"my-instance","networkInterfaces":[{"networkIP":"` + w.gcePrivate + `","accessConfigs":[{"natIP":"` + w.gcePublic + `"}]}]}`}
	}
	return w.handle(ctx, c)
}

// remoteCommands returns the command that ssh runs on A for each rsync call.
func (w *directWorld) remoteCommands() []string {
	var out []string
	for _, c := range w.r.Calls() {
		if c.Name == "ssh" && slices.Contains(c.Args, "-A") {
			out = append(out, c.Args[len(c.Args)-1])
		}
	}
	return out
}

func (w *directWorld) portTests() []string {
	var out []string
	for _, e := range w.order() {
		if rest, ok := strings.CutPrefix(e, "port-test "); ok {
			out = append(out, rest)
		}
	}
	return out
}

func TestDirectSyncRunsRsyncOnAWithTheAgentAndThePrivateAddress(t *testing.T) {
	t.Parallel()
	w := newDirectWorld(t)

	code, errOut := w.run("sync", "--direct", "ec2-a:/srv/app", "ec2-b:/data")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	want := remoteBase + " /srv/app/ ec2-user@10.0.0.5:/data/"
	if got := w.remoteCommands(); !slices.Equal(got, []string{want}) {
		t.Errorf("command on A = %q\nwant        %q", got, want)
	}
	var ssh []string
	for _, c := range w.r.Calls() {
		if c.Name == "ssh" && slices.Contains(c.Args, "-A") {
			ssh = c.Args
		}
	}
	if wantArgs := []string{"-A", "-o", "ServerAliveInterval=10", "-o", "ServerAliveCountMax=3", "-o", "ConnectTimeout=20", "ec2-a"}; !slices.Equal(ssh[:len(ssh)-1], wantArgs) {
		t.Errorf("ssh args = %q, want %q and the command", ssh, wantArgs)
	}
	if got := w.portTests(); !slices.Equal(got, []string{"timeout 5 bash -c '</dev/tcp/10.0.0.5/22'"}) {
		t.Errorf("port tests = %q", got)
	}
	if n := w.count("rsync"); n != 0 {
		t.Errorf("rsync ran %d times on this machine, want 0: the data does not pass through it", n)
	}
	if _, err := os.Stat(filepath.Join(w.cache, "cloudkit", "relay")); err == nil {
		t.Error("a direct sync made a relay folder")
	}
}

func TestDirectSyncUsesThePublicAddressWithViaPublic(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, from, to, ip string
		via                []string
	}{
		{"ec2 default is private", "ec2-a", "ec2-b", "10.0.0.5", nil},
		{"ec2 private", "ec2-a", "ec2-b", "10.0.0.5", []string{"--via", "private"}},
		{"ec2 public", "ec2-a", "ec2-b", "203.0.113.7", []string{"--via", "public"}},
		{"gce default is private", "gce-a", "gce-b", "10.1.0.9", nil},
		{"gce public", "gce-a", "gce-b", "198.51.100.4", []string{"--via=public"}},
		{"ec2 to gce public", "ec2-a", "gce-b", "198.51.100.4", []string{"--via", "public"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newDirectWorld(t)

			args := append([]string{"sync", "--direct"}, tt.via...)
			code, errOut := w.run(append(args, tt.from+":/a", tt.to+":/b")...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			if got := w.portTests(); !slices.Equal(got, []string{"timeout 5 bash -c '</dev/tcp/" + tt.ip + "/22'"}) {
				t.Errorf("port tests = %q, want the address %s", got, tt.ip)
			}
			cmds := w.remoteCommands()
			if len(cmds) != 1 || !strings.HasSuffix(cmds[0], "@"+tt.ip+":/b/") {
				t.Errorf("command on A = %q, want a destination at %s", cmds, tt.ip)
			}
		})
	}
}

func TestDirectSyncWithNoAddressOfTheKindNamesTheOtherVia(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, via, other string
		noPrivate        bool
	}{
		{"no public", "public", "private", false},
		{"no private", "private", "public", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newDirectWorld(t)
			if tt.noPrivate {
				w.privateIP = ""
			} else {
				w.publicIP = ""
			}

			code, errOut := w.run("sync", "--direct", "--via", tt.via, "ec2-a:/a", "ec2-b:/b")

			if code != 1 || !strings.Contains(errOut, "no "+tt.via+" IP address") || !strings.Contains(errOut, "--via "+tt.other) {
				t.Errorf("code = %d, stderr = %q", code, errOut)
			}
			if len(w.order()) != 0 {
				t.Errorf("calls after the address error: %q", w.order())
			}
		})
	}
}

func TestDirectSyncRefusesAnAddressThatIsNotAnIP(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"10.0.0.5; rm -rf /", "$(id)", "10.0.0.5' ; id #", "fe80::1%eth0", "example.com"} {
		t.Run(bad, func(t *testing.T) {
			t.Parallel()
			w := newDirectWorld(t)
			w.privateIP = bad

			code, errOut := w.run("sync", "--direct", "ec2-a:/a", "ec2-b:/b")

			if code != 1 || !strings.Contains(errOut, "is not an IP address") {
				t.Errorf("code = %d, stderr = %q", code, errOut)
			}
			if len(w.order()) != 0 {
				t.Errorf("ssh ran with a bad address: %q", w.order())
			}
		})
	}
}

func TestDirectSyncStopsOnAPortThatDoesNotAnswer(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		code   int
		stderr string
		want   string
		exit   int
	}{
		{"refused", 1, "bash: connect: Connection refused\n", "VPC peering or a VPN", 1},
		{"timeout", 124, "", "VPC peering or a VPN", 1},
		{"no /dev/tcp", 1, "bash: /dev/tcp/10.0.0.5/22: No such file or directory\n", "cannot open /dev/tcp", 1},
		{"ssh to A fails", 255, "Permission denied (publickey).\n", "cannot connect to ec2-a", 255},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newDirectWorld(t)
			w.portCode, w.portStderr = tt.code, tt.stderr

			code, errOut := w.run("sync", "--direct", "ec2-a:/a", "ec2-b:/b")

			if code != tt.exit || !strings.Contains(errOut, tt.want) {
				t.Errorf("code = %d, stderr = %q, want %q", code, errOut, tt.want)
			}
			if tt.want == "VPC peering or a VPN" {
				for _, s := range []string{"network path to ec2-b", "public IP on ec2-b with port 22 open to ec2-a"} {
					if !strings.Contains(errOut, s) {
						t.Errorf("stderr does not contain %q: %q", s, errOut)
					}
				}
			}
			for _, e := range w.order() {
				if strings.HasPrefix(e, "push") || e == "ssh-rsync" || e == "ssh-add" {
					t.Errorf("%q ran after the port test failed", e)
				}
			}
		})
	}
}

func TestDirectSyncStopsWhenTheKeyIsNotInTheAgent(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		out   string
		code  int
		sock  string
		want  string
		noAdd bool
	}{
		{"another key", keyGCE + "\n", 0, "/tmp/agent.sock", "ssh-add ~/.ssh/k", false},
		{"no keys", "The agent has no identities.\n", 1, "/tmp/agent.sock", "ssh-add ~/.ssh/k", false},
		{"no agent", "", 2, "/tmp/agent.sock", "cannot reach the ssh-agent", false},
		{"SSH_AUTH_SOCK empty", "", 0, "", "no ssh-agent is running", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if runtime.GOOS == "windows" && tt.sock == "" {
				// The Windows agent is a named pipe, so an empty SSH_AUTH_SOCK is no error
				// there. ck asks the agent, and the agent holds no key.
				tt.want, tt.noAdd = "does not hold the key", false
			}
			w := newDirectWorld(t)
			w.agentOut, w.agentCode, w.agentSocket = tt.out, tt.code, tt.sock

			code, errOut := w.run("sync", "--direct", "ec2-a:/a", "ec2-b:/b")

			if code != 1 || !strings.Contains(errOut, tt.want) || !strings.Contains(errOut, "ssh-add ~/.ssh/k") {
				t.Errorf("code = %d, stderr = %q, want %q and the ssh-add command", code, errOut, tt.want)
			}
			for _, e := range w.order() {
				if strings.HasPrefix(e, "push") || e == "ssh-rsync" {
					t.Errorf("%q ran with no key in the agent", e)
				}
			}
			if tt.noAdd && slices.Contains(w.order(), "ssh-add") {
				t.Error("ssh-add ran with no SSH_AUTH_SOCK")
			}
		})
	}
}

func TestDirectSyncComparesTheKeyOfB(t *testing.T) {
	t.Parallel()
	w := newDirectWorld(t)
	w.agentOut = keyEC2 + "\n" // the key of the GCE host B is not in the agent

	code, errOut := w.run("sync", "--direct", "ec2-a:/a", "gce-b:/b")

	if code != 1 || !strings.Contains(errOut, "ssh-add ~/.ssh/google_compute_engine") {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
}

func TestDirectSyncPushesTheKeyOfAnEC2BJustBeforeRsync(t *testing.T) {
	t.Parallel()
	w := newDirectWorld(t)

	code, errOut := w.run("sync", "--direct", "gce-a:/a", "ec2-b:/b")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	got := w.order()
	i := slices.Index(got, "push i-0123456789abcdef0 ec2-user "+keyEC2)
	if i < 0 || i+1 >= len(got) || got[i+1] != "ssh-rsync" {
		t.Errorf("order = %q, want the push of the key of B directly before the rsync", got)
	}
	if slices.Index(got, "ssh-add") > i || i < 2 {
		t.Errorf("order = %q, want the port test and the agent check before the push", got)
	}
}

func TestDirectSyncPushesNothingForAGCEB(t *testing.T) {
	t.Parallel()
	w := newDirectWorld(t)

	code, errOut := w.run("sync", "--direct", "ec2-a:/a", "gce-b:/b")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	for _, e := range w.order() {
		if strings.HasPrefix(e, "push") {
			t.Errorf("pushed a key for a GCE B: %q", e)
		}
	}
	if cmds := w.remoteCommands(); len(cmds) != 1 || !strings.Contains(cmds[0], "my-user@10.1.0.9:/b/") {
		t.Errorf("command on A = %q, want the user and the private address of the GCE entry", cmds)
	}
}

func TestDirectSyncPushesAgainOnEachTry(t *testing.T) {
	t.Parallel()
	w := newDirectWorld(t)
	tries := 0
	inner := w.r.Handle
	w.r.Handle = func(ctx context.Context, c run.Cmd) run.Result {
		if c.Name == "ssh" && slices.Contains(c.Args, "-A") {
			tries++
			if tries == 1 {
				w.log("ssh-rsync")
				return run.Result{Code: 255}
			}
		}
		return inner(ctx, c)
	}

	code, errOut := w.run("sync", "--direct", "gce-a:/a", "ec2-b:/b")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	pushes := 0
	for _, e := range w.order() {
		if strings.HasPrefix(e, "push") {
			pushes++
		}
	}
	if pushes != 2 {
		t.Errorf("pushes = %d, want 2: the key lives 60 seconds, so each try pushes it", pushes)
	}
}

func TestDirectSyncPassesTheFlagsToRsyncOnA(t *testing.T) {
	t.Parallel()
	w := newDirectWorld(t)

	code, errOut := w.run("sync", "--direct", "--delete", "--dry-run", "--exclude", "*.log", "--exclude", "my dir", "ec2-a:~/app", "ec2-b:")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	want := remoteBase + " --exclude '*.log' --exclude 'my dir' --delete --dry-run ~/app/ ec2-user@10.0.0.5:./"
	if got := w.remoteCommands(); !slices.Equal(got, []string{want}) {
		t.Errorf("command on A = %q\nwant        %q", got, want)
	}
}

func TestDirectSyncWorksFromEachSyncCommand(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		cmd      []string
		from, to string
	}{
		{[]string{"aws", "ec2", "sync"}, "ec2-a", "ec2-b"},
		{[]string{"gcp", "gce", "sync"}, "gce-a", "gce-b"},
	} {
		t.Run(strings.Join(tt.cmd, " "), func(t *testing.T) {
			t.Parallel()
			w := newDirectWorld(t)

			code, errOut := w.run(append(tt.cmd, "--direct", tt.from+":/a", tt.to+":/b")...)

			if code != 0 || len(w.remoteCommands()) != 1 {
				t.Errorf("code = %d, commands = %q\n%s", code, w.remoteCommands(), errOut)
			}
		})
	}
}

func TestDirectSyncWithWatchFailsBeforeAnyConnection(t *testing.T) {
	t.Parallel()
	w := newDirectWorld(t)

	code, errOut := w.run("sync", "--direct", "--watch", "ec2-a:/a", "ec2-b:/b")

	if code != 1 || !strings.Contains(errOut, "--watch does not work between two instances") {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
	if n := len(w.r.Calls()); n != 0 {
		t.Errorf("%d tool calls before the --watch error, want none", n)
	}
}

func TestViaNeedsDirectAndTakesPrivateOrPublic(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"via without direct", []string{"sync", "--via", "public", "ec2-a:/a", "ec2-b:/b"}, "--via works only with --direct"},
		{"via without direct, default value", []string{"sync", "--via", "private", "ec2-a:/a", "ec2-b:/b"}, "--via works only with --direct"},
		{"unknown via", []string{"sync", "--direct", "--via", "vpn", "ec2-a:/a", "ec2-b:/b"}, "is not an address kind"},
		{"direct with a local path", []string{"sync", "--direct", "./x", "ec2-b:/b"}, "--direct needs two remote paths"},
		{"direct with one remote path", []string{"aws", "ec2", "sync", "--direct", "ec2-a:/a", "./x"}, "--direct needs two remote paths"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newDirectWorld(t)

			code, errOut := w.run(tt.args...)

			if code != 1 || !strings.Contains(errOut, tt.want) {
				t.Errorf("code = %d, stderr = %q, want %q", code, errOut, tt.want)
			}
			if n := len(w.r.Calls()); n != 0 {
				t.Errorf("%d tool calls before the error, want none", n)
			}
		})
	}
}

func TestDirectSyncNeverReadsAPrivateKey(t *testing.T) {
	t.Parallel()
	w := newDirectWorld(t)
	// The test makes this private key file unreadable, so any read of it fails.
	priv := filepath.Join(w.home, ".ssh", "k")
	if err := os.WriteFile(priv, []byte("PRIVATE"), 0o000); err != nil {
		t.Fatal(err)
	}

	code, errOut := w.run("sync", "--direct", "ec2-a:/a", "ec2-b:/b")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
}

func TestDirectSyncNeedsThePublicKeyFile(t *testing.T) {
	t.Parallel()
	w := newDirectWorld(t)
	if err := os.Remove(filepath.Join(w.home, ".ssh", "k.pub")); err != nil {
		t.Fatal(err)
	}

	code, errOut := w.run("sync", "--direct", "ec2-a:/a", "ec2-b:/b")

	if code != 1 || !strings.Contains(errOut, "needs the .pub file next to ~/.ssh/k") {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
}

func TestDirectSyncDrawsTheRailWithOneDoneLineForEachCheck(t *testing.T) {
	t.Parallel()
	for _, cols := range []int{60, 100, 120} {
		w := newDirectWorld(t)

		code, out, errOut := runCLI(t, terminalDeps(w.deps, cols), "sync", "--direct", "ec2-a:/srv/app", "ec2-b:/data")

		plain := escapeCodes.ReplaceAllString(errOut, "")
		if code != 0 || out != "" {
			t.Fatalf("width %d: code = %d\nstdout: %q\nstderr: %s", cols, code, out, plain)
		}
		last := -1
		for _, want := range []string{"╭ ", " sync  ec2-a:/srv/app → ec2-b:/data", "✔ Found the private address of ec2-b", "✔ Checked from ec2-a that port 22", "✔ Checked the ssh-agent", "▲ the forwarded ssh-agent is open", "✔ Copied ec2-a:/srv/app to ec2-b:/data", "╰\n"} {
			i := strings.Index(plain, want)
			if i <= last {
				t.Errorf("width %d: %q is missing or out of order:\n%s", cols, want, plain)
			}
			last = max(last, i)
		}
		if strings.Contains(plain, "Starting sync") {
			t.Errorf("width %d: the plain Starting lines show on the rail:\n%s", cols, plain)
		}
		apptest.CheckRailWidth(t, cols, plain)
	}
}
