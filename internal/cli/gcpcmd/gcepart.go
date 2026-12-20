package gcpcmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/gcp"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshrun"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshsetup"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// gcePart connects Compute Engine to the instance builder. It has no Preparer
// and no Proxier: gcloud puts the key on the instance, and IAP does the proxy
// work. Its only extra interface is Flagger, for --iap and the filters.
type gcePart struct {
	a *env
	f *gcpFlags
}

var (
	_ job.Parts   = (*gcePart)(nil)
	_ job.Flagger = (*gcePart)(nil)
)

func newGCEPart(a *env, f *gcpFlags) *gcePart { return &gcePart{a: a, f: f} }

func (p *gcePart) Info() job.Info {
	return job.Info{
		Key: cloudKey, Badge: "GCP", Group: "gce", Path: "ck gcp gce",
		Short: "Instances, IAP shells, tunnels, and sync",
		Long: `Compute Engine instances. An <instance> is a name or an ID. Without --zone,
Cloud Kit finds the zone from the name. When two zones hold an instance of
that name, Cloud Kit shows a list.`,
		Tools:     gcp.Tools,
		CallsTool: true,
		PortVia:   " through IAP",
		HostHelp:  "the Host name of the entry (default: gce-sync, or gce-tunnel with --tunnel)",
		UserHelp:  "the OS user on the instance (default: your local user name)",
		Text:      gceText,
	}
}

func (p *gcePart) Place() string { return app.JoinDots(p.f.project, p.f.zone) }

func (p *gcePart) Flags() []job.Flag {
	return []job.Flag{
		{Job: "ls", Name: "name", Type: job.FlagString, Usage: "only instances whose name matches this regular expression"},
		{Job: "ls", Name: "label", Type: job.FlagStrings, Usage: "only instances with this label, as k=v (repeat for more)"},
		{Job: "ssh", Name: "iap", Type: job.FlagBool, Usage: "go through Identity-Aware Proxy"},
	}
}

func toJob(i gcp.Instance) job.Instance {
	return job.Instance{
		Cloud: cloudKey, Name: i.Name, ID: i.ID, State: mapState(i.State), Type: i.Type,
		PrivateIP: i.PrivateIP, PublicIP: i.PublicIP, Zone: i.Zone, Created: i.Created, Labels: i.Labels,
	}
}

// mapState folds the states of Compute Engine into the states of job. Suspended
// counts as stopped, because both are off and both can start. It never returns
// terminated: Compute Engine does not list a deleted instance, and package gcp
// already turns TERMINATED into stopped.
func mapState(s string) job.State {
	switch s {
	case "running", "stopping", "stopped":
		return job.State(s)
	case "suspending":
		return job.StateStopping
	case "suspended":
		return job.StateStopped
	}
	return job.StatePending // provisioning, staging, and repairing all mean "not ready yet"
}

func (p *gcePart) List(ctx context.Context, f job.ListFilter) ([]job.Instance, error) {
	labels, err := job.ParsePairs("label", f.Opts.Strings("label"))
	if err != nil {
		return nil, err
	}
	list, err := app.Call(ctx, p.a.Factory, func(ctx context.Context) ([]gcp.Instance, error) {
		return p.a.gcloud(p.f).ListInstances(ctx, gcp.InstanceFilter{Zone: p.f.zone, State: f.State, Name: f.Opts.String("name"), Labels: labels})
	})
	if err != nil {
		return nil, err
	}
	return job.MapAll(list, toJob), nil
}

// Find makes no call when --zone is set. The name and the zone are all that
// gcloud needs, and a call would only add a delay.
func (p *gcePart) Find(ctx context.Context, ref string) ([]job.Instance, error) {
	if p.f.zone != "" {
		return []job.Instance{{Cloud: cloudKey, Name: ref, Zone: p.f.zone}}, nil
	}
	list, err := app.Call(ctx, p.a.Factory, func(ctx context.Context) ([]gcp.Instance, error) {
		return p.a.gcloud(p.f).FindInstances(ctx, ref)
	})
	if err != nil {
		return nil, err
	}
	return job.MapAll(list, toJob), nil
}

func (p *gcePart) Power(ctx context.Context, inst job.Instance, a job.Action, wait bool) (job.Change, error) {
	// gcloud prints its own progress. Text from it would break a rail that is
	// open on stderr, so hold it. With -o json or no color, pass it through.
	out := p.a.Deps.Stderr
	if p.a.Deps.ErrColor && !p.a.G.Output.JSON() {
		out = &bytes.Buffer{}
	}
	if err := p.a.gcloud(p.f).PowerInstance(ctx, out, string(a), inst.Name, inst.Zone, wait); err != nil {
		return job.Change{}, err
	}
	return job.Change{Fields: []job.ChangeField{
		{Key: "instance", Header: "INSTANCE", Value: inst.Name},
		{Key: "zone", Header: "ZONE", Value: inst.Zone},
		{Key: "action", Header: "ACTION", Value: string(a)},
		{Key: "waited", Header: "WAITED", Value: p.Waits(a, wait)},
	}}, nil
}

func (p *gcePart) ExplainPower(inst job.Instance, a job.Action, wait bool) ([]job.Step, error) {
	c, err := p.a.gcloud(p.f).PowerCmd(string(a), inst.Name, inst.Zone, wait)
	if err != nil {
		return nil, err
	}
	return []job.Step{app.CmdStep(c)}, nil
}

func (p *gcePart) ExplainList(job.ListFilter) ([]job.Step, error) {
	return []job.Step{app.CmdStep(p.a.gcloud(p.f).ListCmd(p.f.zone))}, nil
}

// ExplainFind takes the name as it is when --zone is set, as Find does: the
// name and the zone are all that gcloud needs.
func (p *gcePart) ExplainFind(ref string) (job.Instance, bool) {
	if ref == "" || p.f.zone == "" {
		return job.Instance{}, false
	}
	return job.Instance{Cloud: cloudKey, Name: ref, Zone: p.f.zone}, true
}

// Waits says if the command waited. gcloud always waits for a restart (a hard
// reset), so the result must say waited even without --wait.
func (p *gcePart) Waits(a job.Action, wait bool) bool { return gcp.PowerWaits(string(a), wait) }

func (p *gcePart) Shell(inst job.Instance, command string, opts job.Values) (job.Command, error) {
	return job.Command{Tool: "gcloud", Args: p.a.gcloud(p.f).SSHArgs(inst.Name, inst.Zone, opts.Bool("iap"), command)}, nil
}

// Login starts the gcloud login for a forward. The part is made before cobra
// reads the flags, so each call builds a fresh gcp.Cloud.
func (p *gcePart) Login(ctx context.Context) error { return p.cloud().Login(ctx) }

func (p *gcePart) Destination(_ context.Context, in job.Forward) (job.Forward, error) { return in, nil }

func (p *gcePart) ForwardCommand(inst job.Instance, f job.Forward) (job.Command, error) {
	return job.Command{Tool: "gcloud", Args: p.a.gcloud(p.f).IAPTunnelArgs(inst.Name, inst.Zone, f.Remote, f.Local)}, nil
}

// SSH gives tunnel and sync the cloud part that tests if a host is reachable.
func (p *gcePart) SSH() sshrun.Reacher { return p.cloud() }

// cloud reads the flags at call time. See Login.
func (p *gcePart) cloud() *gcp.Cloud { return p.a.gcpCloud(p.f) }

func (p *gcePart) DefaultHost(tunnel bool) string {
	if tunnel {
		return "gce-tunnel"
	}
	return "gce-sync"
}

func (p *gcePart) DefaultUser(bool) (string, string, error) {
	user := p.a.Getenv("USER")
	if user == "" {
		user = p.a.Getenv("USERNAME")
	}
	if user == "" {
		return "", "", errors.New("cannot find your local user name. Pass --user")
	}
	return user, fmt.Sprintf("Using the user %s, your local user name. Pass --user for another one, such as the OS Login name.", user), nil
}

func (p *gcePart) HostPlan(ctx context.Context, inst job.Instance, hp job.HostParams) (job.HostPlan, error) {
	project := p.f.project
	if project == "" {
		var err error
		if project, err = p.activeProject(ctx); err != nil {
			return job.HostPlan{}, err
		}
	}
	if err := sshsetup.ValidWords(
		sshsetup.Word{What: "--project", Value: p.f.project},
		sshsetup.Word{What: "--zone", Value: p.f.zone},
		sshsetup.Word{What: "the zone", Value: inst.Zone},
		sshsetup.Word{What: "the project", Value: project},
		sshsetup.Word{What: "the instance name", Value: inst.Name},
	); err != nil {
		return job.HostPlan{}, err
	}
	dirs, err := sshsetup.NewDirs(p.a.GOOS(), p.a.Getenv)
	if err != nil {
		return job.HostPlan{}, err
	}
	return job.HostPlan{
		Entry:   gcp.HostEntry(gcp.EntryParams{Host: hp.Host, User: hp.User, Tunnel: hp.Tunnel, Port: hp.Port, Instance: inst.Name, Zone: inst.Zone, Project: project}),
		KeyFile: dirs.GCloudKeyPath(),
		Warning: fmt.Sprintf("Make it with: gcloud compute ssh %s --zone %s --project %s", inst.Name, inst.Zone, project),
	}, nil
}

// activeProject is the fallback for a missing --project. The ProxyCommand of a
// host entry must name a project, and gcloud keeps the default in its active
// configuration.
func (p *gcePart) activeProject(ctx context.Context) (string, error) {
	configs, err := app.Call(ctx, p.a.Factory, func(ctx context.Context) ([]gcp.Configuration, error) {
		return p.a.gcloud(&gcpFlags{}).Configurations(ctx)
	})
	if err != nil {
		return "", err
	}
	for _, c := range configs {
		if c.Active && c.Project != "" {
			return c.Project, nil
		}
	}
	return "", ui.Hint(errors.New("the active gcloud configuration has no project. Pass --project"), "gcloud config set project <project>")
}
