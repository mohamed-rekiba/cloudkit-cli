package aws

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/sts"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshrun"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// Tools lists the programs that an SSM session needs on the PATH. The
// doctor and the commands check them before the first call.
var Tools = []run.Tool{run.AWS, run.SessionManagerPlugin}

// instanceID matches an EC2 instance ID (i-...) or a managed node ID (mi-...).
// A host entry with any other HostName is not an AWS host.
var instanceID = regexp.MustCompile(`^m?i-[0-9a-f]+$`)

// Cloud is the AWS part of the reconnect commands `ck aws ec2 tunnel` and
// `ck aws ec2 sync`. Both reach the instance over SSM. The fields are plain
// so a test can swap each one.
type Cloud struct {
	// Target holds --profile and --region. An empty field takes the flag from
	// the ProxyCommand of the host entry. When that has none, the SDK reads
	// the environment and the config files.
	Target  Target
	Runner  run.Runner
	UI      *ui.UI
	Getenv  func(string) string
	Connect func(ctx context.Context, t Target) (*API, error)
	Timeout time.Duration
	// Owns tells whether the ProxyCommand of a host entry reaches AWS. The
	// command package sets the rule, so this package does not parse command
	// lines. nil owns no entry.
	Owns func(proxy string) bool
	// NoLogin makes Login fail with the login command instead of running it.
	// --explain sets it: a login changes the files of the cloud tool.
	NoLogin bool
}

// CheckHost implements sshrun.Reacher. It stops the loop early on a host
// entry that does not reach AWS: the ProxyCommand must open an SSM session,
// and the HostName must be an instance ID.
func (c *Cloud) CheckHost(h sshrun.Host) error {
	if c.Owns == nil || !c.Owns(h.ProxyCommand) {
		return errors.New("the ProxyCommand runs neither `aws ssm start-session` nor `ck aws ec2 proxy`")
	}
	if !instanceID.MatchString(h.HostName) {
		return fmt.Errorf("HostName is not an instance ID (got %q)", h.HostName)
	}
	return nil
}

// target picks the profile and region for a host entry. A flag of the user
// wins over the flags that the ProxyCommand holds.
func (c *Cloud) target(h sshrun.Host) Target {
	t := c.Target
	if t.Profile == "" {
		t.Profile = sshrun.ProxyFlag(h.ProxyCommand, "--profile")
	}
	if t.Region == "" {
		t.Region = sshrun.ProxyFlag(h.ProxyCommand, "--region")
	}
	return t
}

// CheckCredentials implements sshrun.Reacher. It logs in when the session
// has expired, so a long loop can start again after a night.
func (c *Cloud) CheckCredentials(ctx context.Context, h sshrun.Host) error {
	_, err := c.Login(ctx, c.target(h))
	return err
}

// Identity names the account and principal behind a set of credentials.
type Identity struct {
	Account string
	ARN     string
	UserID  string
}

// Login makes sure the credentials for t work. A failed STS call may mean an
// expired SSO session, so Login follows the profile chain to its root. For an
// SSO root, it runs `aws sso login` and checks again. For any other root, a
// login cannot help, so it fails with a hint.
func (c *Cloud) Login(ctx context.Context, t Target) (Identity, error) {
	id, err := c.Identity(ctx, t)
	if err == nil {
		return id, nil
	}
	name := ProfileOf(t.Profile, c.getenv)
	if name == "" {
		name = "default"
	}
	configPath, credentialsPath, perr := DefaultFiles(c.getenv)
	if perr != nil {
		return Identity{}, perr
	}
	profiles, perr := LoadProfiles(configPath, credentialsPath)
	if perr != nil {
		return Identity{}, perr
	}
	root, rerr := profiles.Root(name)
	if rerr != nil || root.Kind != KindSSO {
		return Identity{}, ui.Hint(fmt.Errorf("AWS credentials are not valid for profile '%s': %w", name, err), "aws configure list --profile "+name)
	}

	if c.NoLogin {
		return Identity{}, ui.Hint(fmt.Errorf("the AWS SSO session of profile '%s' has expired, and --explain does not log in: %w", root.Name, err), "aws sso login --profile "+root.Name)
	}
	c.UI.Info("The AWS SSO session has expired. Logging in with profile %s...", root.Name)
	if err := c.SSOLogin(ctx, root.Name); err != nil {
		return Identity{}, err
	}
	id, err = c.Identity(ctx, t)
	if err != nil {
		return Identity{}, fmt.Errorf("failed to authenticate with profile '%s' after the SSO login: %w", name, err)
	}
	return id, nil
}

// SSOLogin runs `aws sso login` on the terminal, because the user must open a
// browser and approve it. The output goes to stderr, so stdout stays clean for
// data.
func (c *Cloud) SSOLogin(ctx context.Context, profile string) error {
	login := run.Cmd{Name: "aws", Args: []string{"sso", "login", "--profile", profile}, Foreground: true, Stdin: c.UI.In, Stdout: c.UI.Err, Stderr: c.UI.Err}
	if err := c.Runner.Run(ctx, login); err != nil {
		return fmt.Errorf("aws sso login --profile %s failed: %w", profile, err)
	}
	return nil
}

// Identity asks STS who the caller is for t. Unlike Login, it never starts a
// login.
func (c *Cloud) Identity(ctx context.Context, t Target) (Identity, error) {
	ctx, cancel := run.WithTimeout(ctx, c.Timeout)
	defer cancel()
	api, err := c.Connect(ctx, t)
	if err != nil {
		return Identity{}, err
	}
	out, err := api.STS.GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil {
		return Identity{}, err
	}
	return Identity{Account: sdk.ToString(out.Account), ARN: sdk.ToString(out.Arn), UserID: sdk.ToString(out.UserId)}, nil
}

// Expiry returns when the credentials for t stop working. The result is the
// zero time when they never expire, or when the API has no credentials
// provider.
func (c *Cloud) Expiry(ctx context.Context, t Target) (time.Time, error) {
	ctx, cancel := run.WithTimeout(ctx, c.Timeout)
	defer cancel()
	api, err := c.Connect(ctx, t)
	if err != nil {
		return time.Time{}, err
	}
	if api.Credentials == nil {
		return time.Time{}, nil
	}
	creds, err := api.Credentials.Retrieve(ctx)
	if err != nil {
		return time.Time{}, fmt.Errorf("read the credentials: %w", err)
	}
	if !creds.CanExpire {
		return time.Time{}, nil
	}
	return creds.Expires, nil
}

// HostTarget exposes the choice of profile and region for a host entry, so a
// caller outside this type can show it.
func (c *Cloud) HostTarget(h sshrun.Host) Target { return c.target(h) }

// LookupIP implements sshrun.Reacher. It prefers the public address. A
// private address is marked, because the user may need a VPN to reach it.
func (c *Cloud) LookupIP(ctx context.Context, h sshrun.Host) (sshrun.IP, error) {
	a, err := c.Addresses(ctx, h)
	switch {
	case err != nil:
		return sshrun.IP{}, err
	case a.Public != "":
		return sshrun.IP{Address: a.Public}, nil
	case a.Private != "":
		return sshrun.IP{Address: a.Private, Private: true}, nil
	}
	return sshrun.IP{}, nil
}

// Addresses implements sshrun.Reacher. An instance ID is unique, so the first
// instance in the answer is the one.
func (c *Cloud) Addresses(ctx context.Context, h sshrun.Host) (sshrun.Addresses, error) {
	ctx, cancel := run.WithTimeout(ctx, c.Timeout)
	defer cancel()
	api, err := c.Connect(ctx, c.target(h))
	if err != nil {
		return sshrun.Addresses{}, err
	}
	out, err := api.EC2.DescribeInstances(ctx, &ec2.DescribeInstancesInput{InstanceIds: []string{h.HostName}})
	if err != nil {
		return sshrun.Addresses{}, fmt.Errorf("describe %s: %w", h.HostName, err)
	}
	for _, r := range out.Reservations {
		for _, i := range r.Instances {
			return sshrun.Addresses{Private: sdk.ToString(i.PrivateIpAddress), Public: sdk.ToString(i.PublicIpAddress)}, nil
		}
	}
	return sshrun.Addresses{}, nil
}

// PushKey implements sshrun.Reacher by sending the key through EC2 Instance
// Connect.
func (c *Cloud) PushKey(ctx context.Context, h sshrun.Host, user, publicKey string) error {
	ctx, cancel := run.WithTimeout(ctx, c.Timeout)
	defer cancel()
	api, err := c.Connect(ctx, c.target(h))
	if err != nil {
		return err
	}
	return PushKey(ctx, api.InstanceConnect, h.HostName, user, publicKey)
}

// KeyFile implements sshrun.Reacher. It returns "" because the host entry
// already names the key in its IdentityFile.
func (c *Cloud) KeyFile() string { return "" }

// getenv reads the environment through the hook, so a test needs no real
// variables. A nil hook means an empty environment.
func (c *Cloud) getenv(k string) string {
	if c.Getenv == nil {
		return ""
	}
	return c.Getenv(k)
}
