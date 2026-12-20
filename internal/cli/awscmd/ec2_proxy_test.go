package awscmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2instanceconnect"
	ictypes "github.com/aws/aws-sdk-go-v2/service/ec2instanceconnect/types"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

// events records the key push and the session in order, so a test can check them.
type events struct {
	mu   sync.Mutex
	list []string
}

func (e *events) add(s string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.list = append(e.list, s)
}

type pushFake struct {
	ev     *events
	inputs []*ec2instanceconnect.SendSSHPublicKeyInput
	err    error
	target aws.Target
}

func (p *pushFake) SendSSHPublicKey(_ context.Context, in *ec2instanceconnect.SendSSHPublicKeyInput, _ ...func(*ec2instanceconnect.Options)) (*ec2instanceconnect.SendSSHPublicKeyOutput, error) {
	p.ev.add("push")
	p.inputs = append(p.inputs, in)
	if p.err != nil {
		return nil, p.err
	}
	return &ec2instanceconnect.SendSSHPublicKeyOutput{Success: true}, nil
}

// proxyDeps makes deps with a fake key push and a fake aws tool. The fake session
// prints an SSH banner on stdout and exits with sessionCode.
func proxyDeps(t *testing.T, push *pushFake, sessionCode int) (Deps, *run.Fake, string) {
	t.Helper()
	home := t.TempDir()
	r := &run.Fake{Handle: func(_ context.Context, c run.Cmd) run.Result {
		if c.Name == "aws" && len(c.Args) > 1 && c.Args[1] == "start-session" {
			push.ev.add("session")
			return run.Result{Stdout: "SSH-2.0-OpenSSH_9.9\r\n", Code: sessionCode}
		}
		return run.Result{}
	}}
	return Deps{Deps: app.Deps{Runner: r,
		Getenv: func(k string) string {
			if k == "HOME" {
				return home
			}
			return ""
		},
	},
		AWSConnect: func(_ context.Context, tg aws.Target) (*aws.API, error) {
			push.target = tg
			return &aws.API{InstanceConnect: push}, nil
		},
	}, r, home
}

func writePubKey(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "k.pub")
	if err := os.WriteFile(path, []byte("ssh-ed25519 AAAAC3Nza ck-ec2-tunnel\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestEC2ProxyPushesTheKeyThenOpensTheSession(t *testing.T) {
	t.Parallel()
	push := &pushFake{ev: &events{}}
	deps, r, home := proxyDeps(t, push, 0)
	key := writePubKey(t, home)

	code, out, errOut := runCLI(t, deps, "aws", "ec2", "proxy", "i-0123456789abcdef0", "22",
		"--user", "tunnel", "--key", key, "--profile", "my-profile", "--region", "us-east-1")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if got := strings.Join(push.ev.list, ","); got != "push,session" {
		t.Errorf("order = %s, want push,session", got)
	}
	in := push.inputs[0]
	if sdk.ToString(in.InstanceId) != "i-0123456789abcdef0" || sdk.ToString(in.InstanceOSUser) != "tunnel" || sdk.ToString(in.SSHPublicKey) != "ssh-ed25519 AAAAC3Nza ck-ec2-tunnel" {
		t.Errorf("push = %s, %s, %s", sdk.ToString(in.InstanceId), sdk.ToString(in.InstanceOSUser), sdk.ToString(in.SSHPublicKey))
	}
	if push.target != (aws.Target{Profile: "my-profile", Region: "us-east-1"}) {
		t.Errorf("target = %+v", push.target)
	}
	want := "aws ssm start-session --target i-0123456789abcdef0 --document-name AWS-StartSSHSession --parameters portNumber=22 --profile my-profile --region us-east-1"
	got := callsStarting(r, "aws ssm")
	if len(got) != 1 || got[0] != want {
		t.Errorf("session calls = %q, want %q", got, want)
	}
	if out != "SSH-2.0-OpenSSH_9.9\r\n" {
		t.Errorf("stdout = %q, want only the bytes of the session", out)
	}
}

func TestEC2ProxyPassesStdinToTheSession(t *testing.T) {
	t.Parallel()
	push := &pushFake{ev: &events{}}
	deps, r, home := proxyDeps(t, push, 0)
	deps.Stdin = strings.NewReader("client bytes")
	key := writePubKey(t, home)

	code, _, errOut := runCLI(t, deps, "aws", "ec2", "proxy", "i-0123456789abcdef0", "22", "--user", "tunnel", "--key", key)

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	c := r.Calls()[len(r.Calls())-1]
	if c.Stdin != deps.Stdin {
		t.Errorf("stdin of the session is not the stdin of ck")
	}
	if c.Stdout == nil {
		t.Errorf("stdout of the session is not set")
	}
	if got := callsStarting(r, "aws ssm"); len(got) != 1 || strings.Contains(got[0], "--profile") || strings.Contains(got[0], "--region") {
		t.Errorf("session = %q, want no profile and no region when no flag is set", got)
	}
}

func TestEC2ProxyExpandsTheHomeFolderInTheKeyPath(t *testing.T) {
	t.Parallel()
	push := &pushFake{ev: &events{}}
	deps, _, home := proxyDeps(t, push, 0)
	if err := os.MkdirAll(filepath.Join(home, ".ssh", "cloudkit"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".ssh", "cloudkit", "ec2-tunnel.pub"), []byte("ssh-ed25519 AAAA\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	code, _, errOut := runCLI(t, deps, "aws", "ec2", "proxy", "i-0123456789abcdef0", "22", "--user", "tunnel", "--key", "~/.ssh/cloudkit/ec2-tunnel.pub")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if len(push.inputs) != 1 {
		t.Fatalf("pushes = %d, want 1", len(push.inputs))
	}
}

func TestEC2ProxyFailures(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		args      func(key string) []string
		push      error
		wantErr   string
		wantPush  int
		wantAWS   int
		missingBy string
	}{
		{
			name: "a failed push stops before the session",
			args: func(key string) []string {
				return []string{"i-0123456789abcdef0", "22", "--user", "tunnel", "--key", key}
			},
			push:     &ictypes.AuthException{Message: sdk.String("not allowed for ec2:osuser")},
			wantErr:  "not allowed for ec2:osuser",
			wantPush: 1,
		},
		{
			name: "a throttle stops with one call and no new try",
			args: func(key string) []string {
				return []string{"i-0123456789abcdef0", "22", "--user", "tunnel", "--key", key}
			},
			push:     &ictypes.ThrottlingException{Message: sdk.String("Rate exceeded")},
			wantErr:  "throttled",
			wantPush: 1,
		},
		{
			name: "a key file that does not exist",
			args: func(string) []string {
				return []string{"i-0123456789abcdef0", "22", "--user", "tunnel", "--key", "/no/such/key.pub"}
			},
			wantErr: "/no/such/key.pub",
		},
		{
			name:    "no user",
			args:    func(key string) []string { return []string{"i-0123456789abcdef0", "22", "--key", key} },
			wantErr: `"user"`,
		},
		{
			name: "a port that is not a number",
			args: func(key string) []string {
				return []string{"i-0123456789abcdef0", "ssh", "--user", "tunnel", "--key", key}
			},
			wantErr: "port",
		},
		{
			name:    "a name in place of an instance ID",
			args:    func(key string) []string { return []string{"web-1", "22", "--user", "tunnel", "--key", key} },
			wantErr: "instance ID",
		},
		{
			name: "no aws tool",
			args: func(key string) []string {
				return []string{"i-0123456789abcdef0", "22", "--user", "tunnel", "--key", key}
			},
			wantErr:   "aws is not installed",
			missingBy: "aws",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			push := &pushFake{ev: &events{}, err: tt.push}
			deps, r, home := proxyDeps(t, push, 0)
			if tt.missingBy != "" {
				r.Missing = []string{tt.missingBy}
			}
			args := append([]string{"aws", "ec2", "proxy"}, tt.args(writePubKey(t, home))...)

			code, out, errOut := runCLI(t, deps, args...)

			if code != 1 || !strings.Contains(errOut, tt.wantErr) {
				t.Errorf("code = %d, stderr = %q; want 1 and %q", code, errOut, tt.wantErr)
			}
			if out != "" {
				t.Errorf("stdout = %q, want nothing: ssh reads it", out)
			}
			if len(push.inputs) != tt.wantPush {
				t.Errorf("pushes = %d, want %d", len(push.inputs), tt.wantPush)
			}
			if got := callsStarting(r, "aws ssm"); len(got) != 0 {
				t.Errorf("a session ran after the failure: %v", got)
			}
		})
	}
}

func TestEC2ProxyPassesOnTheExitCodeOfTheSession(t *testing.T) {
	t.Parallel()
	push := &pushFake{ev: &events{}}
	deps, _, home := proxyDeps(t, push, 254)

	code, _, _ := runCLI(t, deps, "aws", "ec2", "proxy", "i-0123456789abcdef0", "22", "--user", "tunnel", "--key", writePubKey(t, home))

	if code != 254 {
		t.Errorf("code = %d, want 254", code)
	}
}
