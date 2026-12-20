package plugin

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/doctor"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/plugin/cloudv1"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshrun"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// Verify starts the program once and asks the plugin to describe itself. It
// returns e with the version, protocol, and manifest that `ck plugin add`
// saves in plugins.json. It also rejects a plugin whose key or path clashes
// with a built-in cloud. The caller passes the built-in keys in taken,
// because this package must not name any cloud.
func Verify(ctx context.Context, dir string, e Entry, taken ...string) (Entry, error) {
	p, err := Launch(dir, e)
	if err != nil {
		return e, err
	}
	defer p.Close()
	d, err := p.Describe(ctx)
	if err != nil {
		return e, fmt.Errorf("plugin %s: the plugin did not answer Describe: %w", e.Name, err)
	}
	if err := checkInfo(e.Name, d, taken); err != nil {
		return e, err
	}
	raw, err := protojson.Marshal(d)
	if err != nil {
		return e, err
	}
	e.Manifest = raw
	e.Version = d.GetVersion()
	e.Protocol = ProtocolVersion
	return e, nil
}

// checkInfo rejects bad names early. ck builds its commands, hints, and host
// entries from them, so a bad name would break those later and far away.
func checkInfo(name string, d *cloudv1.DescribeResponse, taken []string) error {
	i := d.GetInfo()
	switch {
	case i.GetKey() == "" || i.GetBadge() == "" || i.GetGroup() == "":
		return fmt.Errorf("plugin %s: Info needs a key, a badge, and a group", name)
	case slices.Contains(taken, i.GetKey()):
		return fmt.Errorf("plugin %s: the key %q belongs to a cloud that ck builds in", name, i.GetKey())
	case i.GetPath() != "ck "+name+" "+i.GetGroup():
		return fmt.Errorf("plugin %s: the path must be %q, and the plugin says %q", name, "ck "+name+" "+i.GetGroup(), i.GetPath())
	}
	return nil
}

// manifest decodes the description that `ck plugin add` saved, so ck can build
// the commands without it starting the program.
func (e Entry) manifest() (*cloudv1.DescribeResponse, error) {
	if len(e.Manifest) == 0 {
		return nil, errors.New("plugins.json has no description of the plugin")
	}
	d := &cloudv1.DescribeResponse{}
	if err := protojson.Unmarshal(e.Manifest, d); err != nil {
		return nil, fmt.Errorf("plugins.json has a bad description of the plugin: %w", err)
	}
	return d, nil
}

// Connect returns the cloud part of a plugin and a func that stops it. The
// program starts at the first call. Tests of the cloud parts use Connect.
// The commands of ck use NewCloud.
func Connect(store Store, e Entry) (job.Parts, func(), error) {
	d, err := e.manifest()
	if err != nil {
		return nil, nil, err
	}
	s := &shared{open: func() (*Process, error) { return Launch(store.Dir, e) }}
	return newClient(s, d), s.Close, nil
}

// Cloud is one plugin as an entry in cli.Clouds. Building its commands needs
// only the manifest in plugins.json, so a ck run that never calls the cloud
// never starts the program. The first call starts it, after the SHA-256 check
// of go-plugin.
type Cloud struct {
	f     *app.Factory
	store Store
	entry Entry
	// err is set when the manifest is missing or bad. The command of the
	// cloud then fails with this error, which names the fix.
	err    error
	info   job.Info
	shared *shared
	part   job.Parts
	// one starts a plugin for a single call. Sync and doctor keep no handle to
	// close a shared plugin.
	one perCall
	// taken holds the built-in keys that the plugin may not use.
	taken []string
}

// NewCloud builds the cloud of the plugin in e. A bad manifest does not fail
// here: it gives a cloud whose command shows the error, so the other clouds
// of ck still work. taken holds the built-in keys.
func NewCloud(f *app.Factory, store Store, e Entry, taken ...string) *Cloud {
	c := &Cloud{f: f, store: store, entry: e, taken: taken}
	open := func() (*Process, error) { return Launch(store.Dir, e) }
	c.one = perCall{open}
	c.shared = &shared{open: open}
	d, err := e.manifest()
	if err == nil {
		err = checkInfo(e.Name, d, taken)
	}
	if err != nil {
		c.err = ui.Hint(fmt.Errorf("plugin %s: %w", e.Name, err), "ck plugin rm "+e.Name)
		c.info = job.Info{Key: e.Name, Badge: strings.ToUpper(e.Name)}
		return c
	}
	c.part = newClient(c.shared, d)
	c.info = c.part.Info()
	return c
}

// Command returns `ck <name>` with the shared instance commands from
// job.Instances.
func (c *Cloud) Command() *cobra.Command {
	cmd := &cobra.Command{
		Use:   c.entry.Name,
		Short: c.info.Badge + ": instances, by the " + c.entry.Name + " plugin",
	}
	if c.err != nil {
		cmd.RunE = func(*cobra.Command, []string) error { return c.err }
		cmd.Args = cobra.ArbitraryArgs
		cmd.DisableFlagParsing = true
		return cmd
	}
	app.AddGroup(cmd, "Services", job.Instances(c.f, c.part, c))
	c.closeAfter(cmd)
	return app.Group(cmd)
}

// closeAfter wraps each command and completion function so that the plugin
// stops when it ends. A plugin must not outlive the ck run.
func (c *Cloud) closeAfter(cmd *cobra.Command) {
	if inner := cmd.RunE; inner != nil {
		cmd.RunE = func(cmd *cobra.Command, args []string) error {
			defer c.shared.Close()
			return inner(cmd, args)
		}
	}
	if inner := cmd.ValidArgsFunction; inner != nil {
		cmd.ValidArgsFunction = func(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
			defer c.shared.Close()
			return inner(cmd, args, toComplete)
		}
	}
	for _, child := range cmd.Commands() {
		c.closeAfter(child)
	}
}

// SSH returns the cloud part of `ck sync` and the tools it needs. Each call
// starts its own plugin, because sync keeps no handle to close a shared one.
func (c *Cloud) SSH() (sshrun.Reacher, []run.Tool) { return sshPart{c.one}, c.info.Tools }

// PassThrough returns a minimal app.PassThrough. ck keeps no session for a
// plugin and runs no tool of its cloud, so only the name and a hint remain.
func (c *Cloud) PassThrough() app.PassThrough {
	return app.PassThrough{Cloud: c.entry.Name, SessionHint: "ck doctor"}
}

// Key returns the key that the plugin gave in Info.
func (c *Cloud) Key() string { return c.info.Key }

// OwnsProxy is always false. The protocol cannot say which ProxyCommand a
// plugin writes, so ck cannot match a host entry to a plugin.
func (c *Cloud) OwnsProxy(string) bool { return false }

// Label tells a reader how the ProxyCommand of a host entry reaches the instance.
func (c *Cloud) Label() string { return strings.TrimSpace(c.info.Badge + " " + c.info.Via) }

// HostNameProblem asks the plugin. A cloud with a bad manifest has no plugin to
// ask, so it finds no problem.
func (c *Cloud) HostNameProblem(name string) string {
	if c.err != nil {
		return ""
	}
	return (&client{c: c.one}).HostNameProblem(name)
}

// Tools is the row of ck doctor for the plugin: its state. It starts the
// plugin, so it shows what a command would meet.
func (c *Cloud) Tools(ctx context.Context) []doctor.Check {
	name := "plugin " + c.entry.Name
	if c.err != nil {
		return []doctor.Check{failed(name, c.err)}
	}
	sctx, cancel := c.f.Short(ctx)
	defer cancel()
	e, err := Verify(sctx, c.store.Dir, c.entry, c.taken...)
	if err != nil {
		return []doctor.Check{failed(name, err)}
	}
	return []doctor.Check{doctor.OK(name, fmt.Sprintf("%s · protocol %d", orDash(e.Version), e.Protocol))}
}

func orDash(s string) string {
	if s == "" {
		return "no version"
	}
	return s
}

func failed(name string, err error) doctor.Check {
	c := doctor.Fail(name, err.Error())
	c.Hint = ui.HintOf(err)
	return c
}

// Credentials checks the credentials of the cloud through the plugin. With
// no host, a bad credential is a warning. With a host entry, it fails. A
// plugin that does not start has its own row, so this check says nothing.
func (c *Cloud) Credentials(ctx context.Context, h *sshrun.Host) []doctor.Check {
	if c.err != nil {
		return nil
	}
	name := c.info.Badge + " credentials"
	bad := doctor.Warn
	var host sshrun.Host
	if h != nil {
		bad, host = doctor.Fail, *h
	}
	sctx, cancel := c.f.Short(ctx)
	defer cancel()
	err := sshPart{c.one}.CheckCredentials(sctx, host)
	if _, ok := errors.AsType[*LoadError](err); ok {
		return nil
	}
	if err != nil {
		ch := bad(name, "not valid: "+err.Error())
		ch.Cloud = c.info.Badge
		return []doctor.Check{ch}
	}
	ch := doctor.OK(name, "the plugin accepts the credentials")
	ch.Cloud, ch.Info = c.info.Badge, "the plugin accepts the credentials"
	return []doctor.Check{ch}
}
