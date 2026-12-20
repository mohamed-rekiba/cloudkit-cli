package job

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

func (b *builder) sshCmd() *cobra.Command {
	t := b.text("ssh", Text{Short: "Open a shell, or run one command", Example: b.example("ssh my-instance", "ssh my-instance \"uptime\"")})
	cmd := &cobra.Command{
		Use:     "ssh [instance]",
		Short:   t.Short,
		Long:    t.Long + "\n\n" + app.InstanceArgText(false, b.listHint()),
		Example: t.Example,
		RunE: func(cmd *cobra.Command, args []string) error {
			ref, command, err := splitCommand(cmd, args, b.info.Path+" ssh")
			if err != nil {
				return err
			}
			return b.runSSH(cmd.Context(), ref, command, b.values(cmd, "ssh"))
		},
	}
	b.addFlags(cmd, "ssh")
	b.complete(cmd)
	MarkInteractive(cmd)
	return cmd
}

// splitCommand splits the arguments of ssh at --. At most one instance may come
// before it. The words after it are one command for the remote shell.
func splitCommand(cmd *cobra.Command, args []string, path string) (ref, command string, err error) {
	if dash := cmd.ArgsLenAtDash(); dash >= 0 {
		if dash > 1 {
			return "", "", errors.New("name at most one instance before --")
		}
		if dash == 1 {
			ref = args[0]
		}
		return ref, strings.Join(args[dash:], " "), nil
	}
	switch {
	case len(args) > 1:
		return "", "", ui.Hint(errors.New("put the command after --"), fmt.Sprintf("%s %s -- %s", path, args[0], strings.Join(args[1:], " ")))
	case len(args) == 1:
		ref = args[0]
	}
	return ref, "", nil
}

func (b *builder) runSSH(ctx context.Context, ref, command string, opts Values) error {
	u := b.f.UI()
	if err := Need(NewPrompter(b.f, u), b.instanceLookup(u, map[string]Instance{}), ref); err != nil {
		return err
	}
	if err := b.needTools(true); err != nil {
		return err
	}
	b.begin(u, "ssh", ref)
	inst, err := b.pick(ctx, u, ref, StateRunning)
	if err != nil {
		return err
	}
	c, err := b.c.Shell(inst, command, opts)
	if err != nil {
		return err
	}
	if b.f.G.Explain {
		return app.Explain(u, c.Step())
	}
	// The tool takes the terminal, so the rail must end before it starts.
	name := app.FirstOf(inst.Name, inst.ID)
	text := "Opening a shell on " + name + ". Type exit to leave."
	if command != "" {
		text = "Running one command on " + name
	}
	end(u, ui.MarkNote, text, "")
	return b.f.Runner().Run(ctx, run.Cmd{
		Name: c.Tool, Args: c.Args,
		Stdin: u.In, Stdout: b.f.Deps.Stdout, Stderr: u.Err, Foreground: true,
	})
}

func (b *builder) portForwardCmd() *cobra.Command {
	var remote, local int
	t := b.text("port-forward", Text{Short: "Forward a local port", Example: b.example("port-forward my-instance --remote 5432")})
	cmd := &cobra.Command{
		Use:     "port-forward [instance]",
		Short:   t.Short,
		Long:    t.Long + "\n\n" + app.InstanceArgText(false, b.listHint()),
		Example: t.Example,
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			in := Forward{Remote: remote, Local: local, Opts: b.values(cmd, "port-forward")}
			return b.runForward(cmd.Context(), cmd, app.FirstArg(args), in)
		},
	}
	cmd.Flags().IntVar(&remote, "remote", 0, "the port on the instance"+b.remoteHelp())
	cmd.Flags().IntVar(&local, "local", 0, "the port on this machine (default: --remote"+b.localHelp()+")")
	b.addFlags(cmd, "port-forward")
	b.complete(cmd)
	return cmd
}

// remoteHelp and localHelp add to the help of --remote and --local what a flag
// of the cloud changes. A flag that excludes --remote gives the port itself.
func (b *builder) remoteHelp() string {
	names := b.suppliers()
	if len(names) == 0 {
		return " (required)"
	}
	return ", or on --host (required without --" + strings.Join(names, " or --") + ")"
}

func (b *builder) localHelp() string {
	if len(b.suppliers()) == 0 {
		return ""
	}
	return ", or the port of the --" + strings.Join(b.suppliers(), " or --") + " destination"
}

// suppliers names the flags of port-forward that give the remote port, such
// as --rds and --cache. It is empty when the cloud has no such flag.
func (b *builder) suppliers() []string {
	var out []string
	for _, fl := range b.flags {
		if fl.Job == "port-forward" && contains(fl.Exclusive, "remote") {
			out = append(out, fl.Name)
		}
	}
	return out
}

// supplied says whether the user set a flag that gives the remote port.
func (b *builder) supplied(v Values) bool {
	for _, name := range b.suppliers() {
		if len(v[name]) > 0 {
			return true
		}
	}
	return false
}

func contains(l []string, s string) bool {
	for _, v := range l {
		if v == s {
			return true
		}
	}
	return false
}

func (b *builder) runForward(ctx context.Context, cmd *cobra.Command, ref string, in Forward) error {
	u := b.f.UI()
	if err := Need(NewPrompter(b.f, u), b.instanceLookup(u, map[string]Instance{}), ref); err != nil {
		return err
	}
	if err := b.needBare(u, cmd, "port-forward"); err != nil {
		return err
	}
	supplied := b.supplied(in.Opts)
	if !supplied {
		if err := app.CheckPort("--remote", in.Remote); err != nil {
			return err
		}
		if in.Local == 0 {
			in.Local = in.Remote
		}
	}
	if in.Local != 0 || !supplied {
		if err := app.CheckPort("--local", in.Local); err != nil {
			return err
		}
	}
	if err := b.needTools(true); err != nil {
		return err
	}
	b.begin(u, "port-forward", ref)
	// The check only says yes or no. Under --explain it runs only before a
	// call that fills in the command, so an expired session fails with the
	// login hint and not with an error of the SDK.
	var err error
	if !b.f.G.Explain || supplied || !b.refIsEnough(ref) {
		err = b.call(ctx, u, "Checking the credentials", func(ctx context.Context, p *ui.Progress) error {
			p.Result("Checked the credentials  " + b.c.Place())
			return b.c.Login(ctx)
		})
	}
	if err != nil {
		return err
	}
	// The instance comes first, then the list of a bare flag such as --rds.
	inst, err := b.pick(ctx, u, ref, StateRunning)
	if err != nil {
		return err
	}
	if err := b.pickBare(ctx, u, cmd, "port-forward", in.Opts); err != nil {
		return err
	}
	// Only a flag that gives the port, such as --rds or --cache, needs a cloud
	// call here.
	dest := func(ctx context.Context, _ *ui.Progress) error {
		var err error
		in, err = b.c.Destination(ctx, in)
		return err
	}
	if supplied {
		err = b.call(ctx, u, "Looking up the destination", dest)
	} else {
		err = dest(ctx, nil)
	}
	if err != nil {
		return err
	}
	if in.Local == 0 {
		in.Local = in.Remote
	}
	fwd, err := b.c.ForwardCommand(inst, in)
	if err != nil {
		return err
	}
	if b.f.G.Explain {
		// One run of the command, with no reconnect loop: the loop is ck's own.
		return app.Explain(u, fwd.Step())
	}
	name := app.FirstOf(inst.Name, inst.ID)
	to := name
	if in.Host != "" {
		to = in.Host + " through " + name
	}
	u.Info("Forwarding localhost:%d -> %s:%d%s. Press Ctrl+C to close.", in.Local, to, in.Remote, b.info.PortVia)
	ports := fmt.Sprintf(":%d → %s:%d", in.Local, to, in.Remote)
	return b.f.SSH.ForwardLoopOn(ctx, u, b.info.Key, fwd.Tool, name, ports, fwd.Args)
}
