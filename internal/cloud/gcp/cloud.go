package gcp

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshrun"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// Cloud is the GCP side of `ck gcp gce tunnel` and `ck gcp gce sync`. It
// implements sshrun.Reacher, and every call to the instance goes over IAP.
type Cloud struct {
	// Project and Zone hold the values of --project and --zone. A field that
	// is empty takes its value from the ProxyCommand of the host entry. If
	// that has no project either, gcloud uses the active configuration.
	Project string
	Zone    string
	Runner  run.Runner
	UI      *ui.UI
	Timeout time.Duration
	// Owns tells whether the ProxyCommand of a host entry belongs to GCP. The
	// command package owns the rule, so this package does not parse the text.
	// A nil Owns accepts no entry.
	Owns func(proxy string) bool
	// NoLogin makes Login fail with the login command instead of running it.
	// --explain sets it: a login changes the files of gcloud.
	NoLogin bool
}

// CheckHost implements sshrun.Reacher. It rejects a host entry that another
// cloud made, and one whose HostName is an address: the lookup needs an
// instance name.
func (c *Cloud) CheckHost(h sshrun.Host) error {
	if c.Owns == nil || !c.Owns(h.ProxyCommand) {
		return errors.New("the ProxyCommand does not run `gcloud compute start-iap-tunnel`")
	}
	if !resourceName.MatchString(h.HostName) {
		return fmt.Errorf("HostName is not an instance name (got %q)", h.HostName)
	}
	return nil
}

// CheckCredentials implements sshrun.Reacher. Any host entry needs the same
// login, so it ignores the host and calls Login.
func (c *Cloud) CheckCredentials(ctx context.Context, _ sshrun.Host) error {
	return c.Login(ctx)
}

// Login makes sure the gcloud token works. A dead token in a terminal starts
// `gcloud auth login` and checks again. Without a terminal, a prompt cannot
// run, so the error names the command for the user.
func (c *Cloud) Login(ctx context.Context) error {
	err := c.CheckToken(ctx)
	if err == nil {
		return nil
	}
	if !c.UI.Terminal || c.NoLogin {
		return fmt.Errorf("gcloud credentials are not valid: %w. Run: gcloud auth login", err)
	}
	c.UI.Info("The gcloud login has expired. Logging in...")
	g := &GCloud{Runner: c.Runner}
	if err := g.Login(ctx, "", c.UI.In, c.UI.Err); err != nil {
		return err
	}
	if err := c.CheckToken(ctx); err != nil {
		return fmt.Errorf("failed to authenticate with gcloud after the login: %w", err)
	}
	return nil
}

// CheckToken tests the token with a call that has a time limit. Unlike Login,
// it never starts a login.
func (c *Cloud) CheckToken(ctx context.Context) error {
	ctx, cancel := run.WithTimeout(ctx, c.Timeout)
	defer cancel()
	return (&GCloud{Runner: c.Runner}).CheckToken(ctx, "")
}

// LookupIP implements sshrun.Reacher. A public address wins. An instance with
// only a private address returns it marked Private, so the caller knows the
// address works only from inside the network.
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

// Addresses implements sshrun.Reacher. A flag beats the ProxyCommand for the
// project and the zone. With no zone, it searches every zone, because gcloud
// describe needs one. A name that two zones share is an error: Cloud Kit
// cannot pick for the user.
func (c *Cloud) Addresses(ctx context.Context, h sshrun.Host) (sshrun.Addresses, error) {
	ctx, cancel := run.WithTimeout(ctx, c.Timeout)
	defer cancel()
	project := c.Project
	if project == "" {
		project = sshrun.ProxyFlag(h.ProxyCommand, "--project")
	}
	zone := c.Zone
	if zone == "" {
		zone = sshrun.ProxyFlag(h.ProxyCommand, "--zone")
	}
	g := &GCloud{Runner: c.Runner, Project: project}

	var inst Instance
	if zone == "" {
		found, err := g.FindInstances(ctx, h.HostName)
		if err != nil {
			return sshrun.Addresses{}, err
		}
		if len(found) != 1 {
			return sshrun.Addresses{}, fmt.Errorf("%d instances are named %s. Pass --zone", len(found), h.HostName)
		}
		inst = found[0]
	} else {
		var raw rawInstance
		if err := g.readJSON(ctx, &raw, "compute", "instances", "describe", h.HostName, "--zone", zone); err != nil {
			return sshrun.Addresses{}, err
		}
		inst = raw.instance()
	}
	return sshrun.Addresses{Private: inst.PrivateIP, Public: inst.PublicIP}, nil
}

// PushKey implements sshrun.Reacher. It does nothing, because gcloud sends its
// own key through OS Login or the metadata of the instance.
func (c *Cloud) PushKey(context.Context, sshrun.Host, string, string) error { return nil }

// KeyFile implements sshrun.Reacher. It names the key that gcloud makes for
// `gcloud compute ssh`.
func (c *Cloud) KeyFile() string { return KeyRef }
