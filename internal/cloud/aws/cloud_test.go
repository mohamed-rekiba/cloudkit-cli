package aws

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/sts"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshrun"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// fakeSTS models an SSO session: calls fail until a login sets valid.
type fakeSTS struct {
	mu    sync.Mutex
	valid bool
	calls int
}

func (f *fakeSTS) GetCallerIdentity(context.Context, *sts.GetCallerIdentityInput, ...func(*sts.Options)) (*sts.GetCallerIdentityOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if !f.valid {
		return nil, errors.New("the SSO session has expired or is invalid")
	}
	return &sts.GetCallerIdentityOutput{Account: sdk.String("111111111111"), Arn: sdk.String("arn:aws:sts::111111111111:assumed-role/Admin/me")}, nil
}

type fakeEC2 struct {
	EC2       // the nil interface: a call that this fake leaves out panics, so a test cannot miss it
	instances []ec2types.Instance
	err       error
	seen      []string
}

func (f *fakeEC2) DescribeInstances(_ context.Context, in *ec2.DescribeInstancesInput, _ ...func(*ec2.Options)) (*ec2.DescribeInstancesOutput, error) {
	f.seen = append(f.seen, in.InstanceIds...)
	if f.err != nil {
		return nil, f.err
	}
	return &ec2.DescribeInstancesOutput{Reservations: []ec2types.Reservation{{Instances: f.instances}}}, nil
}

type cloudHarness struct {
	cloud   *Cloud
	sts     *fakeSTS
	ec2     *fakeEC2
	runner  *run.Fake
	targets []Target
	errOut  *bytes.Buffer
}

func newCloudHarness(t *testing.T, config string, loginWorks bool) *cloudHarness {
	t.Helper()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config")
	if err := os.WriteFile(cfgPath, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	h := &cloudHarness{sts: &fakeSTS{}, ec2: &fakeEC2{}, errOut: &bytes.Buffer{}}
	h.runner = &run.Fake{Handle: func(_ context.Context, c run.Cmd) run.Result {
		if c.Name == "aws" && len(c.Args) > 1 && c.Args[0] == "sso" && c.Args[1] == "login" {
			if !loginWorks {
				return run.Result{Code: 1}
			}
			h.sts.mu.Lock()
			h.sts.valid = true
			h.sts.mu.Unlock()
		}
		return run.Result{}
	}}
	var mu sync.Mutex
	h.cloud = &Cloud{
		Runner: h.runner,
		UI:     &ui.UI{Out: &bytes.Buffer{}, Err: h.errOut, In: strings.NewReader("")},
		Getenv: func(k string) string {
			if k == "AWS_CONFIG_FILE" {
				return cfgPath
			}
			if k == "AWS_SHARED_CREDENTIALS_FILE" {
				return filepath.Join(dir, "none")
			}
			return ""
		},
		Connect: func(_ context.Context, t Target) (*API, error) {
			mu.Lock()
			h.targets = append(h.targets, t)
			mu.Unlock()
			return &API{STS: h.sts, EC2: h.ec2}, nil
		},
	}
	return h
}

const ssoConfig = "[profile my-profile]\nsso_session = corp\nsso_account_id = 1\nsso_role_name = r\n[sso-session corp]\nsso_start_url = https://x\nsso_region = us-east-1\n[profile role-on-sso]\nrole_arn = arn:aws:iam::1:role/x\nsource_profile = my-profile\n[profile keys]\naws_access_key_id = AKIAEXAMPLE\n"

func hostWith(profile string) sshrun.Host {
	return sshrun.Host{
		Alias:        "ec2-tunnel",
		HostName:     "i-0123456789abcdef0",
		ProxyCommand: `sh -c "aws ssm start-session --target %h --region us-east-1 --profile ` + profile + `"`,
	}
}

// ownsSSM copies the rule that the command package gives Cloud.Owns.
func ownsSSM(proxy string) bool { return strings.Contains(proxy, "ssm start-session") }

func TestCheckHost(t *testing.T) {
	t.Parallel()
	c := &Cloud{Owns: ownsSSM}
	tests := []struct {
		host string
		ok   bool
	}{
		{"i-0123456789abcdef0", true},
		{"mi-0123456789abcdef0", true},
		{"ec2-tunnel", false},
		{"my-instance", false},
	}
	for _, tt := range tests {
		t.Run(tt.host, func(t *testing.T) {
			t.Parallel()
			err := c.CheckHost(sshrun.Host{Alias: "x", HostName: tt.host, ProxyCommand: "aws ssm start-session --target %h"})
			if (err == nil) != tt.ok {
				t.Errorf("CheckHost(%s) = %v, want ok=%v", tt.host, err, tt.ok)
			}
		})
	}
}

func TestCheckHostRefusesAnEntryOfAnotherCloud(t *testing.T) {
	t.Parallel()
	c := &Cloud{Owns: ownsSSM}
	for name, proxy := range map[string]string{
		"a GCE entry":        "gcloud compute start-iap-tunnel %h 22 --listen-on-stdin",
		"no ProxyCommand":    "",
		"an unknown command": "nc %h %p",
	} {
		err := c.CheckHost(sshrun.Host{Alias: "x", HostName: "i-0123456789abcdef0", ProxyCommand: proxy})
		if err == nil || !strings.Contains(err.Error(), "aws ssm start-session") {
			t.Errorf("%s: CheckHost = %v, want an error that names the AWS ProxyCommand", name, err)
		}
	}
}

func TestCheckCredentialsUsesTheProxyCommandTarget(t *testing.T) {
	t.Parallel()
	h := newCloudHarness(t, ssoConfig, true)
	h.sts.valid = true

	err := h.cloud.CheckCredentials(context.Background(), hostWith("my-profile"))

	if err != nil {
		t.Fatal(err)
	}
	if len(h.targets) != 1 || h.targets[0] != (Target{Profile: "my-profile", Region: "us-east-1"}) {
		t.Errorf("targets = %+v, want the profile and region of the ProxyCommand", h.targets)
	}
	if len(h.runner.Calls()) != 0 {
		t.Errorf("calls = %v, want no login for valid credentials", h.runner.Names())
	}
}

func TestFlagsWinOverTheProxyCommand(t *testing.T) {
	t.Parallel()
	h := newCloudHarness(t, ssoConfig, true)
	h.sts.valid = true
	h.cloud.Target = Target{Profile: "keys", Region: "eu-west-1"}

	_ = h.cloud.CheckCredentials(context.Background(), hostWith("my-profile"))

	if h.targets[0] != (Target{Profile: "keys", Region: "eu-west-1"}) {
		t.Errorf("target = %+v, want the flags", h.targets[0])
	}
}

func TestExpiredSSOLogsInThenWorks(t *testing.T) {
	t.Parallel()
	for _, profile := range []string{"my-profile", "role-on-sso"} {
		h := newCloudHarness(t, ssoConfig, true)

		err := h.cloud.CheckCredentials(context.Background(), hostWith(profile))

		if err != nil {
			t.Fatalf("%s: err = %v, want nil after the login", profile, err)
		}
		calls := h.runner.Calls()
		if len(calls) != 1 || calls[0].String() != "aws sso login --profile my-profile" {
			t.Errorf("%s: calls = %v, want one login for the SSO root profile", profile, calls)
		}
		if !calls[0].Foreground {
			t.Errorf("%s: the login must own the terminal", profile)
		}
	}
}

func TestExpiredSSOWithAFailedLoginStops(t *testing.T) {
	t.Parallel()
	h := newCloudHarness(t, ssoConfig, false)

	err := h.cloud.CheckCredentials(context.Background(), hostWith("my-profile"))

	if err == nil || !strings.Contains(err.Error(), "aws sso login") {
		t.Errorf("err = %v, want the failed login named", err)
	}
}

func TestInvalidKeysDoNotStartALogin(t *testing.T) {
	t.Parallel()
	h := newCloudHarness(t, ssoConfig, true)

	err := h.cloud.CheckCredentials(context.Background(), hostWith("keys"))

	if err == nil || !strings.Contains(err.Error(), "not valid for profile 'keys'") || ui.HintOf(err) != "aws configure list --profile keys" {
		t.Errorf("err = %v, want the invalid profile and the command to check it", err)
	}
	if len(h.runner.Calls()) != 0 {
		t.Errorf("calls = %v, want no SSO login for a keys profile", h.runner.Names())
	}
}

func TestLookupIP(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		instance ec2types.Instance
		want     sshrun.IP
	}{
		{"the public IP first", ec2types.Instance{PublicIpAddress: sdk.String("203.0.113.7"), PrivateIpAddress: sdk.String("10.0.0.5")}, sshrun.IP{Address: "203.0.113.7"}},
		{"else the private IP", ec2types.Instance{PrivateIpAddress: sdk.String("10.0.0.5")}, sshrun.IP{Address: "10.0.0.5", Private: true}},
		{"else nothing", ec2types.Instance{}, sshrun.IP{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newCloudHarness(t, ssoConfig, true)
			h.ec2.instances = []ec2types.Instance{tt.instance}

			ip, err := h.cloud.LookupIP(context.Background(), hostWith("my-profile"))

			if err != nil || ip != tt.want {
				t.Errorf("LookupIP = %+v, %v; want %+v", ip, err, tt.want)
			}
			if len(h.ec2.seen) != 1 || h.ec2.seen[0] != "i-0123456789abcdef0" {
				t.Errorf("described %v, want the instance of the entry", h.ec2.seen)
			}
		})
	}
}

func TestRole(t *testing.T) {
	t.Parallel()
	tests := []struct{ arn, want string }{
		{"arn:aws:sts::111111111111:assumed-role/Admin/me", "Admin"},
		{"arn:aws:sts::111111111111:assumed-role/AWSReservedSSO_Admin_0123456789abcdef/me@example.com", "AWSReservedSSO_Admin_0123456789abcdef"},
		{"arn:aws:iam::111111111111:user/me", ""},
		{"arn:aws:iam::111111111111:root", ""},
		{"", ""},
	}
	for _, tt := range tests {
		if got := Role(tt.arn); got != tt.want {
			t.Errorf("Role(%q) = %q, want %q", tt.arn, got, tt.want)
		}
	}
}

func TestAccountID(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		valid   bool
		want    string
		wantErr bool
	}{
		{name: "valid credentials give the account", valid: true, want: "111111111111"},
		{name: "an sts error is returned", valid: false, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			api := &API{STS: &fakeSTS{valid: tt.valid}}

			got, err := AccountID(context.Background(), api)

			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("account = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCheckHostWithNoRuleOwnsNoEntry(t *testing.T) {
	t.Parallel()
	err := (&Cloud{}).CheckHost(sshrun.Host{Alias: "x", HostName: "i-0123456789abcdef0", ProxyCommand: "aws ssm start-session --target %h"})
	if err == nil {
		t.Error("CheckHost with no Owns rule = nil, want an error")
	}
}
