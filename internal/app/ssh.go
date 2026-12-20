package app

import (
	"context"
	"errors"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshrun"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshsetup"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// SSH groups what a tunnel, a sync, and a port forward share: the client, the
// SSH file editor, and the reconnect loop.
type SSH struct{ f *Factory }

// Client builds the SSH client for a cloud. Its messages go to u, so they stay
// on the rail of the command.
func (s *SSH) Client(u *ui.UI, cloud sshrun.Reacher, tools []run.Tool) *sshrun.Client {
	f := s.f
	home, _ := f.HomeDir() // no error check: only a direct sync needs the home, and it reports the gap
	c := &sshrun.Client{
		Home:        home,
		AgentSocket: f.Getenv("SSH_AUTH_SOCK"),
		Runner:      f.Runner(),
		Cloud:       cloud,
		Tools:       tools,
		UI:          u,
		Loop:        s.LoopOn(u),
		Verbose:     f.G.Verbose,
		Clock:       f.Clock(),
		LockDir:     f.LockDir(),
		CacheDir:    f.CacheDir(),
		Timeout:     f.Timeout(),
		CloudOf:     f.CloudOf,
	}
	if f.G.Explain {
		c.Explain = func(cmds ...run.Cmd) error {
			steps := make([]Step, len(cmds))
			for i, cmd := range cmds {
				steps[i] = CmdStep(cmd)
			}
			return Explain(u, steps...)
		}
	}
	return c
}

// LoopOn builds the reconnect loop. Its messages go to u.
func (s *SSH) LoopOn(u *ui.UI) *sshrun.Loop {
	return &sshrun.Loop{UI: u, Sleep: s.f.Deps.Sleep}
}

// Setup returns the SSH file editor for this run. Its lines go to stderr, so
// stdout stays free for data. dryRun makes it change nothing.
func (s *SSH) Setup(dryRun bool) (*sshsetup.Setup, error) {
	f := s.f
	dirs, err := sshsetup.NewDirs(f.GOOS(), f.Getenv)
	if err != nil {
		return nil, err
	}
	return &sshsetup.Setup{Dirs: dirs, Runner: f.Runner(), DryRun: dryRun, Out: func(_, text string) { f.UI().Info("%s", text) }}, nil
}

// AddSyncFlags adds the flags that every sync command takes, so each cloud
// has the same flags.
func AddSyncFlags(cmd *cobra.Command, o *sshrun.SyncOptions) {
	cmd.Flags().BoolVar(&o.Watch, "watch", false, "run again every 5 seconds until Ctrl+C (not for two instances)")
	cmd.Flags().BoolVar(&o.Delete, "delete", false, "delete files in the destination that the source does not have")
	cmd.Flags().BoolVar(&o.DryRun, "dry-run", false, "show what would change, and change nothing")
	cmd.Flags().BoolVar(&o.Direct, "direct", false, "between two instances: run rsync on the first, with the second as its destination. Root on the first instance can use the forwarded ssh-agent while the sync runs, so use --direct only when you trust it")
	cmd.Flags().StringVar(&o.Via, "via", "", "the address of the second instance for --direct: private or public (default private)")
	_ = cmd.RegisterFlagCompletionFunc("via", cobra.FixedCompletions([]string{sshrun.ViaPrivate, sshrun.ViaPublic}, cobra.ShellCompDirectiveNoFileComp))
	cmd.Flags().StringArrayVar(&o.Excludes, "exclude", nil, "skip files that match the pattern (repeat for more)")
}

// ForwardLoop runs a port forward in the reconnect loop. Each end of the
// forward counts as a drop, because the forward ends on its own: an SSM
// session ends when it is idle, and an IAP tunnel ends with its connection.
// So the loop always tries again, until Ctrl+C.
//
// cloud is the key of the cloud, such as "aws", for the badge of the status
// line. name and ports label the line, such as "web-1" and
// ":8080 → localhost:8080". The tool writes to the status writer, so its
// output does not break the live line.
func (s *SSH) ForwardLoop(ctx context.Context, cloud, tool, name, ports string, args []string) error {
	return s.ForwardLoopOn(ctx, s.f.UI(), cloud, tool, name, ports, args)
}

// ForwardLoopOn does the work of ForwardLoop and writes to u. A command that
// opened a rail passes its own u, so the live line stays on that rail.
func (s *SSH) ForwardLoopOn(ctx context.Context, u *ui.UI, cloud, tool, name, ports string, args []string) error {
	f := s.f
	st := u.NewStatus(f.Clock())
	st.Begin(cloud, "port-forward", name, "localhost"+ports)
	stop := st.Start(ctx)
	defer stop()
	err := s.LoopOn(u).Run(ctx, sshrun.Job{
		Name: "Port forward", Tool: tool, Status: st,
		Classify: func(int) sshrun.Outcome { return sshrun.Retry },
		Try: func(ctx context.Context) error {
			st.Connecting(name, ports, "")
			return f.Runner().Run(ctx, run.Cmd{Name: tool, Args: args, Stdout: st.Writer(), Stderr: st.Writer()})
		},
	})
	st.Finish(err != nil && !errors.Is(err, context.Canceled))
	stop() // stop the live line first, or it would overwrite the closing message
	if err == nil || errors.Is(err, context.Canceled) {
		if u.RailOpen() {
			_ = u.End(ui.MarkStop, "closed", "")
		} else if !st.Live() {
			u.Info("\nPort forward closed.")
		}
		return nil
	}
	return err
}
