package gcpcmd

import (
	"context"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/gcp"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/doctor"
)

// gcpCloud makes the cloud part for IAP calls. Cobra fills the flags after it
// builds the tree, so the values must be read when a command runs, not before.
func (a *env) gcpCloud(f *gcpFlags) *gcp.Cloud {
	return &gcp.Cloud{
		Project: f.project,
		Zone:    f.zone,
		Runner:  a.Runner(),
		UI:      a.UI(),
		Timeout: a.Timeout(),
		Owns:    (&Cloud{a: a}).OwnsProxy,
		NoLogin: a.G.Explain,
	}
}

// gcpCredentialsCheck asks gcloud for a token. It never starts a login, because
// a check must not change anything. The caller picks the level of a failure with
// bad: a missing token fails a host check, but only warns in a plain run.
func gcpCredentialsCheck(ctx context.Context, a *env, bad func(string, string) doctor.Check) doctor.Check {
	const name = "GCP credentials"
	const hint = "gcloud auth login"
	if err := a.gcpCloud(&gcpFlags{}).CheckToken(ctx); err != nil {
		c := bad(name, "not valid: "+err.Error()+". Run: "+hint)
		c.Cloud, c.Hint = "GCP", hint
		return c
	}
	c := doctor.OK(name, "gcloud returns an access token")
	c.Cloud, c.Info = "GCP", "gcloud returns an access token"
	return c
}
