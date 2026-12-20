// Package gcpcmd builds ck gcp: Compute Engine, managed instance groups, and
// gcloud sessions. It also gives the root the GCP cloud part for ck sync and
// ck doctor.
package gcpcmd

import (
	"context"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/gcp"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/doctor"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshrun"
)

// env gives each command of ck gcp the Factory.
type env struct{ *app.Factory }

// Cloud is the GCP cloud that the root mounts next to the other clouds.
type Cloud struct{ a *env }

// New returns the GCP cloud on top of f.
func New(f *app.Factory) *Cloud { return &Cloud{a: &env{f}} }

// Command builds the ck gcp command tree.
func (c *Cloud) Command() *cobra.Command { return newGCPCmd(c.a) }

// SSH gives ck sync a cloud part with no project or zone, and the tools that it
// must find first.
func (c *Cloud) SSH() (sshrun.Reacher, []run.Tool) { return c.a.gcpCloud(&gcpFlags{}), gcp.Tools }

// cloudKey is the one spelling of the cloud in a badge, in job.Info, and in the
// Cloud field of an instance.
const cloudKey = "gcp"

// Key returns cloudKey.
func (c *Cloud) Key() string { return cloudKey }

// OwnsProxy reports whether a ProxyCommand goes through IAP. A host entry for
// IAP runs `gcloud compute start-iap-tunnel`, and that text is how ck knows the
// entry belongs to GCP.
func (c *Cloud) OwnsProxy(proxy string) bool { return strings.Contains(proxy, "start-iap-tunnel") }

// Label is the short name of the route that doctor prints for a host entry.
func (c *Cloud) Label() string { return "GCP IAP" }

// HostNameProblem accepts every name. The host name is only an SSH alias. The
// real instance name sits in the ProxyCommand.
func (c *Cloud) HostNameProblem(string) string { return "" }

// Tools checks for gcloud, the only tool that GCP needs.
func (c *Cloud) Tools(context.Context) []doctor.Check {
	return []doctor.Check{doctor.ToolCheck(c.a.Runner(), run.GCloud)}
}

// Credentials checks the gcloud token. A check of a host entry fails when the
// token is bad. A plain run only warns. Without gcloud, a plain run skips the
// check, because the tool row already reports it.
func (c *Cloud) Credentials(ctx context.Context, h *sshrun.Host) []doctor.Check {
	if h != nil {
		return []doctor.Check{gcpCredentialsCheck(ctx, c.a, doctor.Fail)}
	}
	if _, err := c.a.Runner().LookPath(run.GCloud.Name); err != nil {
		return nil
	}
	return []doctor.Check{gcpCredentialsCheck(ctx, c.a, doctor.Warn)}
}

// gcpFlags holds the target flags. They are persistent flags of ck gcp, so every
// command below it reads the same copy.
type gcpFlags struct {
	project string
	zone    string
}

func newGCPCmd(a *env) *cobra.Command {
	f := &gcpFlags{}
	cmd := &cobra.Command{
		Use:   "gcp",
		Short: "Google Cloud: instances, groups, and sessions",
	}
	cmd.PersistentFlags().StringVar(&f.project, "project", "", "Project (default: the active gcloud config)")
	cmd.PersistentFlags().StringVar(&f.zone, "zone", "", "Zone (default: found from the name)")
	a.registerLookups(cmd, f)
	app.AddGroup(cmd, "Sessions", app.MarkExplainAll(app.ExplainShows, newGCPSessionCmd(a), newGCPSwitchCmd(a), newGCPLogoutCmd(a))...)
	app.AddGroup(cmd, "Services", job.Instances(a.Factory, newGCEPart(a, f), &Cloud{a: a}), newMIGCmd(a, f))
	a.PassThrough.Add(cmd, gcpPassThrough())
	return cmd
}

func (a *env) gcloud(f *gcpFlags) *gcp.GCloud {
	return &gcp.GCloud{Runner: a.Runner(), Project: f.project}
}
