package job

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/doctor"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshsetup"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

func (b *builder) hostCmd() *cobra.Command {
	t := b.text("host", Text{Short: "Host entries of SSH, for sync and tunnel"})
	cmd := &cobra.Command{Use: "host", Short: t.Short, Long: t.Long}
	ls := b.lsHostsCmd()
	MarkLists(ls)
	// host ls reads the local SSH config only, so it runs under --explain.
	app.MarkExplain(ls, app.ExplainRuns)
	add, rm := b.hostAddCmd(), b.hostRmCmd()
	app.MarkExplain(add, app.ExplainShows)
	app.MarkExplain(rm, app.ExplainShows)
	cmd.AddCommand(add, rm, ls)
	return app.Group(cmd)
}

func (b *builder) hostAddCmd() *cobra.Command {
	var p HostParams
	var dryRun bool
	t := b.text("host add", Text{Short: "Add an SSH host entry for sync or a tunnel", Example: b.example("host add my-instance")})
	cmd := &cobra.Command{
		Use:     "add [instance]",
		Short:   t.Short,
		Long:    t.Long + "\n\n" + app.InstanceArgText(false, b.listHint()),
		Example: t.Example,
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return b.runHostAdd(cmd.Context(), app.FirstArg(args), p, cmd.Flags().Changed("port"), dryRun)
		},
	}
	cmd.Flags().BoolVar(&p.Tunnel, "tunnel", false, "make an entry for a tunnel, with a RemoteForward")
	cmd.Flags().StringVar(&p.Host, "host", "", b.info.HostHelp)
	cmd.Flags().StringVar(&p.User, "user", "", b.info.UserHelp)
	cmd.Flags().IntVar(&p.Port, "port", 8080, "with --tunnel, the port to forward from the instance to the same port on this machine")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show each change, and change nothing")
	b.complete(cmd)
	MarkWrites(cmd)
	return cmd
}

func (b *builder) runHostAdd(ctx context.Context, ref string, p HostParams, portSet, dryRun bool) error {
	// --explain is the dry run: it shows each change and changes nothing.
	dryRun = dryRun || b.f.G.Explain
	u := b.f.UI()
	if err := Need(NewPrompter(b.f, u), b.instanceLookup(u, map[string]Instance{}), ref); err != nil {
		return err
	}
	if p.Host == "" {
		p.Host = b.c.DefaultHost(p.Tunnel)
	}
	if !p.Tunnel && portSet {
		return errors.New("--port is for --tunnel: a sync entry has no RemoteForward")
	}
	if p.Tunnel {
		if err := app.CheckPort("--port", p.Port); err != nil {
			return err
		}
	}
	if err := sshsetup.ValidHost(p.Host); err != nil {
		return err
	}
	chosen := p.User == ""
	userNote := ""
	if chosen {
		var note string
		var err error
		if p.User, note, err = b.c.DefaultUser(p.Tunnel); err != nil {
			return err
		}
		if note != "" {
			userNote = note
		}
	}
	if err := sshsetup.ValidWord("--user", p.User); err != nil {
		if chosen {
			return fmt.Errorf("%w. Your local user name is the default: pass --user", err)
		}
		return err
	}
	if err := b.needTools(false); err != nil {
		return err
	}
	right := p.Host
	if dryRun {
		right += "  dry run"
	}
	b.begin(u, "host add", right)
	if userNote != "" {
		u.Info("%s", userNote)
	}
	inst, err := b.pick(ctx, u, ref, StateRunning)
	if err != nil {
		return err
	}
	var plan HostPlan
	if err := b.call(ctx, u, "Reading the target", func(ctx context.Context, pr *ui.Progress) error {
		var err error
		plan, err = b.c.HostPlan(ctx, inst, p)
		pr.Result("Read the target  " + b.c.Place())
		return err
	}); err != nil {
		return err
	}
	su, err := b.f.SSH.Setup(dryRun)
	if err != nil {
		return err
	}
	cloud := b.info.Path
	next, kind := fmt.Sprintf("%s sync ./folder %s:/path/on/instance", cloud, p.Host), "sync"
	if p.Tunnel {
		next, kind = cloud+" tunnel "+p.Host, "tunnel"
	}
	return addHostEntry(ctx, b.f, u, hostAdd{
		Clouds: []doctor.Checker{b.owner},
		Setup:  su,
		Entry:  plan.Entry,
		Cloud:  b.info.Badge,
		Kind:   kind,
		DryRun: dryRun,
		Prepare: func(ctx context.Context, add stepAdder) error {
			if b.info.OwnKey {
				_, err := su.EnsureKey(ctx, p.Host) // adds its own step
				return err
			}
			if plan.KeyFile != "" {
				return checkKeyFile(add, plan)
			}
			return nil
		},
		Next: next,
		Note: plan.Note,
	})
}

// checkKeyFile adds a step for a key that the cloud owns. A missing key is a
// warning, not an error: the entry is still valid, and the cloud tool makes the key.
func checkKeyFile(add stepAdder, plan HostPlan) error {
	_, err := os.Stat(plan.KeyFile)
	switch {
	case err == nil:
		add(ui.ResultOK, "cloud key", fmt.Sprintf("The key %s of the cloud exists. setup does not change it.", plan.KeyFile))
	case errors.Is(err, os.ErrNotExist):
		add(ui.ResultWarn, "cloud key", fmt.Sprintf("The key %s of the cloud is missing. %s", plan.KeyFile, plan.Warning))
	default:
		return fmt.Errorf("check the key of the cloud: %w", err)
	}
	return nil
}

func (b *builder) hostRmCmd() *cobra.Command {
	t := b.text("host rm", Text{Short: "Delete a host entry", Example: b.example("host rm my-host")})
	cmd := &cobra.Command{
		Use:               "rm [host]",
		Short:             t.Short,
		Long:              t.Long,
		Example:           t.Example,
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completeHosts(b.f),
		RunE: func(cmd *cobra.Command, args []string) error {
			return b.runHostRm(cmd.Context(), app.FirstArg(args))
		},
	}
	MarkWrites(cmd)
	MarkArg(cmd, KindHost)
	return cmd
}

func (b *builder) runHostRm(ctx context.Context, ref string) error {
	u := b.f.UI()
	b.begin(u, "host rm", ref)
	host, err := b.pickHost(ctx, u, ref)
	if err != nil {
		return err
	}
	question := func(su *sshsetup.Setup) string {
		if b.info.OwnKey {
			return fmt.Sprintf("Delete the host entry %s and the key pair %s?", host, su.Dirs.KeyPath(host))
		}
		return fmt.Sprintf("Delete the host entry %s? The key of the cloud stays.", host)
	}
	var after func(*sshsetup.Setup, string) error
	if b.info.OwnKey {
		after = func(su *sshsetup.Setup, host string) error { return su.RemoveKey(ctx, host) }
	}
	return removeHostEntry(ctx, b.f, u, host, question, after)
}
