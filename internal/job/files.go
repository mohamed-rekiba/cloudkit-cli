package job

import (
	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshrun"
)

func (b *builder) tunnelCmd() *cobra.Command {
	t := b.text("tunnel", Text{Short: "Open a reverse SSH tunnel"})
	return &cobra.Command{
		Use:     "tunnel [ssh-host]",
		Short:   t.Short,
		Long:    t.Long,
		Example: t.Example,
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			host := app.FirstOf(app.FirstArg(args), b.c.DefaultHost(true))
			c := b.client()
			return c.Tunnel(cmd.Context(), host)
		},
	}
}

func (b *builder) syncCmd() *cobra.Command {
	var o sshrun.SyncOptions
	t := b.text("sync", Text{Short: "Copy files with rsync"})
	cmd := &cobra.Command{
		Use:     "sync <src> <dst>",
		Short:   t.Short,
		Long:    t.Long,
		Example: t.Example,
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			o.Source, o.Dest = args[0], args[1]
			return b.client().Sync(cmd.Context(), o)
		},
	}
	app.AddSyncFlags(cmd, &o)
	return cmd
}

// client returns the SSH client of the cloud. The cloud group titles its rail.
func (b *builder) client() *sshrun.Client {
	c := b.f.SSH.Client(b.f.UI(), b.c.SSH(), b.info.Tools)
	c.Name = b.info.Group
	return c
}
