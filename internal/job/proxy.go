package job

import (
	"context"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/text"
)

func (b *builder) proxyCmd(p Proxier) *cobra.Command {
	var user, key string
	t := b.text("proxy", Text{Short: "The ProxyCommand of an SSH host entry"})
	cmd := &cobra.Command{
		Use:     "proxy <instance> <port>",
		Short:   t.Short,
		Long:    t.Long,
		Example: t.Example,
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			instance, port := args[0], args[1]
			if err := p.CheckProxy(instance, port); err != nil {
				return err
			}
			if err := b.needTools(true); err != nil {
				return err
			}
			if b.f.G.Explain {
				// The key push is a write, and the command comes back from it, so
				// a note says both.
				return app.Explain(b.f.UI(), app.NoteStep("would push the public key %s to %s for %s, then carry the ssh traffic to port %s", key, instance, user, port))
			}
			// ExpandHome needs the home folder only for a path that starts
			// with ~/. For any other path the error does not matter.
			home, _ := b.f.HomeDir()
			keyPath, err := text.ExpandHome(home, key)
			if err != nil {
				return err
			}
			pub, err := os.ReadFile(keyPath) //nolint:gosec // G304: the path is the --key flag, which the entry sets
			if err != nil {
				return fmt.Errorf("read the public key: %w", err)
			}
			ctx := cmd.Context()
			c, err := app.Call(ctx, b.f, func(ctx context.Context) (Command, error) {
				return p.Proxy(ctx, instance, port, user, string(pub))
			})
			if err != nil {
				return err
			}
			// ssh speaks its protocol over the stdin and stdout of this
			// process. Any rail, spinner, or color code on stdout would break it.
			u := b.f.UI()
			return b.f.Runner().Run(ctx, run.Cmd{
				Name: c.Tool, Args: c.Args,
				Stdin: u.In, Stdout: b.f.Deps.Stdout, Stderr: u.Err, Foreground: true,
			})
		},
	}
	cmd.Flags().StringVar(&user, "user", "", "the OS user on the instance that the key is for (ssh fills it with %r)")
	cmd.Flags().StringVar(&key, "key", "", "the public key file to push (ssh_config paths may start with ~/)")
	_ = cmd.MarkFlagRequired("user") // cannot fail: the flags are defined above
	_ = cmd.MarkFlagRequired("key")
	MarkCloudOnly(cmd, "only EC2 needs it: gcloud and IAP are the ProxyCommand of a GCE host entry")
	return cmd
}
