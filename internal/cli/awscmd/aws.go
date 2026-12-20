// Package awscmd builds ck aws: the session commands, ec2, and ecs. It also
// gives the cloud part that ck sync and ck doctor call.
package awscmd

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/doctor"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshrun"
)

// ConnectFunc makes the AWS SDK clients for a target. A test passes a fake.
type ConnectFunc func(ctx context.Context, t aws.Target) (*aws.API, error)

// env holds what every command of ck aws shares.
type env struct {
	*app.Factory
	connect ConnectFunc
}

// Cloud is the AWS part of Cloud Kit that the root command mounts.
type Cloud struct{ a *env }

// New returns the AWS cloud. A nil connect gives the real SDK clients.
func New(f *app.Factory, connect ConnectFunc) *Cloud {
	if connect == nil {
		connect = aws.Connect
	}
	return &Cloud{a: &env{Factory: f, connect: connect}}
}

// Command returns the ck aws command tree.
func (c *Cloud) Command() *cobra.Command { return newAWSCmd(c.a) }

// SSH returns the part that reaches hosts for ck sync, and the tools it runs.
func (c *Cloud) SSH() (sshrun.Reacher, []run.Tool) { return c.a.awsCloud(&awsFlags{}), aws.Tools }

// PassThrough describes how ck aws hands unknown words to the aws tool.
func (c *Cloud) PassThrough() app.PassThrough { return awsPassThrough() }

// cloudKey is the short name of the cloud. It shows up in the Info of the
// part and in the Cloud field of each instance.
const cloudKey = "aws"

// Key returns the short name of the cloud.
func (c *Cloud) Key() string { return cloudKey }

// ckProxy matches `ck aws ec2 proxy` in a ProxyCommand. The binary may have a
// path, quotes, or an .exe ending, as on Windows.
var ckProxy = regexp.MustCompile(`(^|[\s/\\"'])ck(\.exe)?["']?\s+aws\s+ec2\s+proxy(\s|$)`)

// OwnsProxy reports whether a ProxyCommand reaches an instance over AWS. The
// command may call aws directly, or call ck, which calls aws.
func (c *Cloud) OwnsProxy(proxy string) bool {
	return strings.Contains(proxy, "ssm start-session") || ckProxy.MatchString(proxy)
}

// Label tells how a host entry of this cloud reaches the instance.
func (c *Cloud) Label() string { return "AWS SSM" }

// HostNameProblem explains why a HostName is not an instance ID, and returns
// "" when it is one. The ProxyCommand passes the HostName as the instance.
func (c *Cloud) HostNameProblem(name string) string {
	if aws.IsInstanceID(name) {
		return ""
	}
	return fmt.Sprintf("%q is not an instance ID such as i-0123456789abcdef0", name)
}

// Tools checks the AWS CLI and the Session Manager plugin. The AWS CLI must
// be v2, which the other commands assume.
func (c *Cloud) Tools(ctx context.Context) []doctor.Check {
	r := c.a.Runner()
	return []doctor.Check{
		doctor.ToolCheck(r, run.AWS),
		doctor.ToolCheck(r, run.SessionManagerPlugin),
		awsVersionCheck(ctx, c.a, r),
	}
}

// Credentials checks the credentials for h, or for the default target when h
// is nil. A missing default is a warning, because the user may not use AWS.
func (c *Cloud) Credentials(ctx context.Context, h *sshrun.Host) []doctor.Check {
	if h == nil {
		return []doctor.Check{awsCredentialsCheck(ctx, c.a, aws.Target{}, doctor.Warn)}
	}
	return []doctor.Check{awsCredentialsCheck(ctx, c.a, c.a.awsCloud(&awsFlags{}).HostTarget(*h), doctor.Fail)}
}

// awsFlags holds the values of --profile and --region. Both are persistent.
type awsFlags struct {
	profile string
	region  string
}

func (f *awsFlags) target() aws.Target { return aws.Target{Profile: f.profile, Region: f.region} }

func newAWSCmd(a *env) *cobra.Command {
	f := &awsFlags{}
	cmd := &cobra.Command{
		Use:   "aws",
		Short: "Instances, containers, and sessions on AWS",
	}
	cmd.PersistentFlags().StringVar(&f.profile, "profile", "", "Profile (default: host entry or env)")
	cmd.PersistentFlags().StringVar(&f.region, "region", "", "Region (default: host entry or env)")
	a.completeAWSTargetFlags(cmd)
	app.AddGroup(cmd, "Sessions", app.MarkExplainAll(app.ExplainShows, newAWSSessionCmd(a, f), newAWSSwitchCmd(a, f), newAWSLoginCmd(a, f), newAWSLogoutCmd(a), newAWSRegionCmd(a), newAWSWhoamiCmd(a, f))...)
	app.AddGroup(cmd, "Services", job.Instances(a.Factory, newEC2Part(a, f), &Cloud{a: a}), newECSCmd(a, f))
	a.PassThrough.Add(cmd, awsPassThrough())
	return cmd
}

func (a *env) awsCloud(f *awsFlags) *aws.Cloud {
	return &aws.Cloud{
		Target:  f.target(),
		Runner:  a.Runner(),
		UI:      a.UI(),
		Getenv:  a.Getenv,
		Connect: a.connect,
		Timeout: a.Timeout(),
		Owns:    (&Cloud{a: a}).OwnsProxy,
		NoLogin: a.G.Explain,
	}
}
