package job

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

func (b *builder) prepareCmd(p Preparer) *cobra.Command {
	var params PrepareParams
	var dryRun bool
	t := b.text("prepare", Text{Short: "Prepare the instance for a tunnel", Example: b.example("prepare my-instance")})
	cmd := &cobra.Command{
		Use:     "prepare [instance]",
		Short:   t.Short,
		Long:    t.Long + "\n\n" + app.InstanceArgText(false, b.listHint()),
		Example: t.Example,
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return b.runPrepare(cmd.Context(), p, app.FirstArg(args), params, dryRun)
		},
	}
	cmd.Flags().StringVar(&params.User, "tunnel-user", "tunnel", "the OS user that opens tunnels")
	cmd.Flags().IntVar(&params.Port, "port", 8080, "the one port that the tunnel user may listen on")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print the script, and change nothing")
	b.complete(cmd)
	MarkWrites(cmd)
	MarkCloudOnly(cmd, "only EC2 needs it: gcloud puts the key on a GCE instance")
	return cmd
}

func (b *builder) runPrepare(ctx context.Context, p Preparer, ref string, params PrepareParams, dryRun bool) error {
	script, err := p.Script(params)
	if err != nil {
		return err
	}
	u := b.f.UI()
	// --explain is the dry run, since the script is what prepare would run.
	dryRun = dryRun || b.f.G.Explain
	// The dry run needs no instance and no cloud call: it only prints the script.
	if dryRun {
		if u.Color && !u.JSON {
			if err := u.Section(u.Out, "Script"); err != nil {
				return err
			}
			return u.Block(u.Out, script)
		}
		_, err := fmt.Fprint(u.Out, script)
		return err
	}
	if err := Need(NewPrompter(b.f, u), b.instanceLookup(u, map[string]Instance{}), ref); err != nil {
		return err
	}
	b.begin(u, "prepare", ref)
	inst, err := b.pick(ctx, u, ref, StateRunning)
	if err != nil {
		return err
	}
	if inst.State != StateRunning {
		return ui.Hint(fmt.Errorf("%s is %s: start it first", inst.ID, inst.State), b.info.Path+" start "+inst.ID)
	}
	var setup Setup
	if err := b.call(ctx, u, "Checking "+inst.ID, func(ctx context.Context, pr *ui.Progress) error {
		var err error
		setup, err = p.Prepare(ctx, inst, params)
		pr.Result("Checked " + app.JoinDots(inst.ID, setup.Place))
		return err
	}); err != nil {
		return err
	}
	// Show the plan before the prompt, so the user knows what "yes" runs.
	if u.RailOpen() {
		if err := u.Section(u.Err, "Plan"); err != nil {
			return err
		}
		if err := u.List(u.Err, setup.Plan); err != nil {
			return err
		}
		_ = u.Gap()
		u.Info("Run with --dry-run to see the script.")
	} else {
		u.Info("Server setup for %s in %s:", inst.Label(), setup.Place)
		for _, line := range setup.Plan {
			u.Info("  - %s", line)
		}
		u.Info("Run with --dry-run to see the script.")
	}
	if err := u.Confirm(ctx, fmt.Sprintf("Run the setup script on %s?", inst.ID), b.f.G.Yes); err != nil {
		return err
	}
	var stdout, stderr string
	runErr := u.Wait(ctx, "Running the setup script on "+inst.ID, func(ctx context.Context, pr *ui.Progress) error {
		var err error
		stdout, stderr, err = setup.Run(ctx)
		pr.Result("Ran the setup script on " + app.FirstOf(inst.Name, inst.ID))
		return err
	})
	// Print the script output even when it failed: it holds the cause.
	hang := u.Hang(u.Err)
	_, _ = fmt.Fprint(hang, stdout+stderr)
	_ = hang.Close()
	if !u.RailOpen() {
		// Without a rail, a table of steps replaces the lines of the rail.
		steps := []ui.Row{
			{Result: ui.ResultOK, Name: "check", Detail: fmt.Sprintf("%s is running in %s", inst.ID, setup.Place)},
			{Result: ui.ResultOK, Name: "confirm", Detail: map[bool]string{true: "--yes", false: "you answered yes"}[b.f.G.Yes]},
		}
		if runErr != nil {
			steps = append(steps, ui.Row{Result: ui.ResultFail, Name: "script", Detail: "failed on " + inst.ID})
			_ = u.Rows(u.Err, steps)
			return runErr
		}
		steps = append(steps,
			ui.Row{Result: ui.ResultOK, Name: "script", Detail: "ran on " + inst.ID},
			ui.Row{Result: ui.ResultOK, Name: "policy", Detail: "printed on stdout"},
		)
		if err := u.Rows(u.Err, steps); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(u.Err, "Next: give developers the IAM policy below."); err != nil {
			return err
		}
		_, err = fmt.Fprintln(u.Out, setup.Policy)
		return err
	}
	if runErr != nil {
		return runErr
	}
	_ = u.End(ui.MarkDone, "server ready · give developers the IAM policy below", "")
	if u.Color {
		if err := u.Section(u.Out, "IAM policy"); err != nil {
			return err
		}
		return u.Block(u.Out, setup.Policy)
	}
	_, err = fmt.Fprintln(u.Out, setup.Policy)
	return err
}
