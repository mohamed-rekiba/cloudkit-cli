package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshrun"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// resolveCloud picks the cloud part of a host entry. The ProxyCommand is the
// only record of which cloud wrote the entry, so each cloud is asked if it
// owns it.
func (a *env) resolveCloud(h sshrun.Host) (sshrun.Reacher, []run.Tool, error) {
	for _, c := range a.clouds {
		if c.OwnsProxy(h.ProxyCommand) {
			cloud, tools := c.SSH()
			return cloud, tools, nil
		}
	}
	return nil, nil, ui.Hint(fmt.Errorf("no known cloud: the ProxyCommand of %q reaches none of the clouds of ck", h.Alias), "ck doctor --host "+h.Alias)
}

func newSyncCmd(a *env) *cobra.Command {
	var o sshrun.SyncOptions
	cmd := &cobra.Command{
		Use:   "sync <src> <dst>",
		Short: "Copy files between hosts, even across clouds",
		Long: `Copy files with rsync between this machine and an instance, or between two
instances of any cloud: EC2 to GCE works. A remote path is <ssh-host>:<path>, where <ssh-host>
is an entry in ~/.ssh/config. ck finds the cloud of each entry
from its ProxyCommand, and checks the credentials of that cloud. A local path
with a colon needs a ./ prefix.

With one remote path, the sync tries again when the link drops. With --watch,
it runs again every 5 seconds until Ctrl+C. One sync runs for each remote path.

With two remote paths, ck copies the contents of the first folder into the
second, in two passes through a cache folder on this machine: the first
instance to the folder, then the folder to the second instance. The folder is
$XDG_CACHE_HOME/cloudkit/relay/<host-a>-<checksum> (else ~/.cache/cloudkit/...)
and stays, so the next run sends only the changes. It holds a copy of the
data: remove it when you no longer need it. --delete and --exclude apply to
both passes. With --dry-run, the second pass compares with the folder as it
is, not with what the first pass would have copied. --watch is an error.

With --direct, ck runs rsync on the first instance, with the second as its
destination, so the data does not pass through this machine. ck finds the
address of the second instance from the cloud API: private by default, or
public with --via public. Before the copy, ck checks from the first instance
that port 22 of the second answers, and that your ssh-agent holds the key for
the second instance (run: ssh-add <key>). For an EC2 instance, ck pushes the
public key with EC2 Instance Connect. The first instance needs a network path
to the second. The private key stays on this machine: the first instance uses
it through the forwarded agent, and root on the first instance can use that
agent while the sync runs. Use --direct only when you trust that instance.
The first run adds the host key of the second instance to the known_hosts of
the first (StrictHostKeyChecking=accept-new). With --direct, a GCE second
instance must already accept your gcloud key: run gcloud compute ssh once.`,
		Example: `  # Send a folder to an instance of either cloud
  ck sync ./site/ my-host:/var/www/site
  # Fetch a folder
  ck sync my-host:/var/log/app ./logs
  # Copy between two instances, through this machine
  ck sync --delete my-host:/srv/app my-other-host:/srv/app
  # Copy between two instances, with no stop at this machine
  ck sync --direct --via private my-host:/srv/app my-other-host:/srv/app`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			o.Source, o.Dest = args[0], args[1]
			client := a.SSH.Client(a.UI(), nil, nil)
			client.Resolve = a.resolveCloud
			return client.Sync(cmd.Context(), o)
		},
	}
	app.AddSyncFlags(cmd, &o)
	return cmd
}
