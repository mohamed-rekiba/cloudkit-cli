package sshrun

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

const tunnelConfig = `host ec2-tunnel
user ec2-user
hostname i-0123456789abcdef0
port 22
remoteforward [0.0.0.0]:8080 [localhost]:8080
remoteforward 9090 [127.0.0.1]:9091
identityfile ~/.ssh/id_ed25519
proxycommand sh -c "aws ssm start-session --target %h --document-name AWS-StartSSHSession --parameters 'portNumber=%p' --region us-east-1 --profile my-profile"
`

func TestReadHostParsesTheEntry(t *testing.T) {
	t.Parallel()
	r := &run.Fake{Handle: func(context.Context, run.Cmd) run.Result {
		return run.Result{Stdout: tunnelConfig}
	}}

	h, err := ReadHost(context.Background(), r, "ec2-tunnel")

	if err != nil {
		t.Fatal(err)
	}
	if got := r.Calls()[0].String(); got != "ssh -G ec2-tunnel" {
		t.Errorf("call = %q, want ssh -G ec2-tunnel", got)
	}
	if h.HostName != "i-0123456789abcdef0" || h.User != "ec2-user" {
		t.Errorf("host = %+v", h)
	}
	if !slices.Equal(h.IdentityFiles, []string{"~/.ssh/id_ed25519"}) {
		t.Errorf("identity files = %v", h.IdentityFiles)
	}
	want := []Forward{
		{Bind: "0.0.0.0", Port: "8080", Target: "localhost:8080"},
		{Bind: "", Port: "9090", Target: "127.0.0.1:9091"},
	}
	if !slices.Equal(h.RemoteForwards, want) {
		t.Errorf("forwards = %+v, want %+v", h.RemoteForwards, want)
	}
	if !strings.HasPrefix(h.ProxyCommand, "sh -c \"aws ssm start-session") {
		t.Errorf("proxy command = %q", h.ProxyCommand)
	}
}

func TestReadHostWithoutAnEntry(t *testing.T) {
	t.Parallel()
	// With no matching entry, ssh -G answers with the alias as the hostname.
	r := &run.Fake{Handle: func(context.Context, run.Cmd) run.Result {
		return run.Result{Stdout: "host nohost\nuser me\nhostname nohost\nport 22\n"}
	}}

	h, err := ReadHost(context.Background(), r, "nohost")

	if err != nil {
		t.Fatal(err)
	}
	if h.Found() {
		t.Errorf("Found() = true for a host with no entry: %+v", h)
	}
}

func TestReadHostRejectsAnAliasThatLooksLikeAFlag(t *testing.T) {
	t.Parallel()
	r := &run.Fake{}

	_, err := ReadHost(context.Background(), r, "-oProxyCommand=evil")

	if err == nil {
		t.Fatal("ReadHost accepted an alias that starts with -")
	}
	if len(r.Calls()) != 0 {
		t.Errorf("ssh ran with a bad alias: %v", r.Calls())
	}
}

func TestProxyFlag(t *testing.T) {
	t.Parallel()
	tests := []struct {
		proxy, flag, want string
	}{
		{`sh -c "aws ssm start-session --target %h --region us-east-1 --profile my-profile"`, "--profile", "my-profile"},
		{`sh -c "aws ssm start-session --target %h --region us-east-1 --profile my-profile"`, "--region", "us-east-1"},
		{`aws ssm start-session --profile=dev --target %h`, "--profile", "dev"},
		{`gcloud compute start-iap-tunnel %h 22 --listen-on-stdin --project my-project --zone us-central1-a`, "--zone", "us-central1-a"},
		{`aws ssm start-session --profile 'quoted' --target %h`, "--profile", "quoted"},
		{`aws ssm start-session --target %h`, "--profile", ""},
		{`aws ssm start-session --profiles x --target %h`, "--profile", ""},
	}
	for _, tt := range tests {
		t.Run(tt.flag+" in "+tt.proxy, func(t *testing.T) {
			t.Parallel()
			if got := ProxyFlag(tt.proxy, tt.flag); got != tt.want {
				t.Errorf("ProxyFlag(%q, %q) = %q, want %q", tt.proxy, tt.flag, got, tt.want)
			}
		})
	}
}
