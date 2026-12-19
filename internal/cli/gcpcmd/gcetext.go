package gcpcmd

import "github.com/mohamed-rekiba/cloudkit-cli/internal/job"

// gceText holds the help that differs from the default text of the builder.
// Commands that are not here keep the default.
var gceText = map[string]job.Text{
	"start": {Short: "Start an instance", Long: "Start an instance. With --wait, the command waits until the operation is done.", Wait: "wait until the instance runs"},
	"stop":  {Short: "Stop an instance", Long: "Stop an instance. With --wait, the command waits until the operation is done.", Wait: "wait until the instance stops"},
	"restart": {
		Short: "Restart an instance: a hard reset",
		Long: `Reset an instance hard, like a power cut. The guest OS gets no clean
shutdown, so it can lose data that it has not written to disk. gcloud waits
until the instance is back, with or without --wait.`,
		Wait: "accepted for the same form as the others; a restart always waits",
	},
	"ssh": {
		Short: "Open SSH, or run one command",
		Long: `Open SSH on an instance with gcloud compute ssh. With --iap, the link goes
through Identity-Aware Proxy, so the instance needs no public IP. Words after
-- are one command, which runs on the instance.`,
		Example: `  # Open a shell
  ck gcp gce ssh my-instance
  # Go through IAP, and run one command
  ck gcp gce ssh my-instance --iap --zone us-central1-a -- df -h`,
	},
	"port-forward": {
		Short: "Forward a local port through IAP",
		Long: `Forward a local port to a port on the instance through Identity-Aware
Proxy, so the instance needs no public IP. --local defaults to --remote. The
forward starts again when it ends. Press Ctrl+C to close it.`,
		Example: `  # Forward port 8080 of the instance
  ck gcp gce port-forward my-instance --remote 8080
  # Use another local port
  ck gcp gce port-forward my-instance --remote 5432 --local 15432 --zone us-central1-a`,
	},
	"tunnel": {
		Short: "Open a reverse SSH tunnel through IAP",
		Long: `Open the RemoteForward of an SSH host entry through IAP, and reconnect when
the link drops. The default SSH host entry is gce-tunnel. One tunnel runs for
each entry. Press Ctrl+C to close it.`,
		Example: `  # Open the tunnel of the default host entry
  ck gcp gce tunnel
  # Open the tunnel of the host entry my-host
  ck gcp gce tunnel my-host`,
	},
	"sync": {
		Short: "Copy files with rsync through IAP",
		Long: `Copy files with rsync between a local path and an instance. One path is
remote: <ssh-host>:<path>, where <ssh-host> is an entry in ~/.ssh/config
that runs gcloud compute start-iap-tunnel. A local path with a colon needs
a ./ prefix.

The sync tries again when the link drops. With --watch, it runs again every 5
seconds until Ctrl+C. One sync runs for each remote path.

With two remote paths, both GCE host entries, ck copies the contents of the
first folder into the second through a cache folder on this machine. See:
ck sync --help. --watch is an error. --direct runs rsync on the first
instance instead: see ck sync --help.`,
		Example: `  # Send a folder to the instance
  ck gcp gce sync ./site/ my-host:/var/www/site
  # Fetch a folder from the instance
  ck gcp gce sync my-host:/var/log/app ./logs
  # Sync again on each change
  ck gcp gce sync --watch --exclude node_modules ./app/ my-host:app`,
	},
	"host": {
		Short: "Host entries of SSH, for sync and tunnel",
		Long: `Make and remove the SSH host entries that sync and tunnel use, so no manual
SSH work is needed.

host add writes a host entry with the IAP ProxyCommand to the cloudkit SSH file, adds one Include line at the top of ~/.ssh/config after it asks,
and runs doctor on the entry. host rm undoes it. host ls lists the entries.

host add makes no key. The entry uses the key of gcloud, ~/.ssh/google_compute_engine,
which gcloud compute ssh makes. gcloud puts the public key on the instance,
through OS Login or the instance metadata, so GCP needs no instance setup.`,
	},
	"host add": {
		Short: "Add an SSH host entry for sync or a tunnel",
		Long: `Write the host entry for gce sync. The entry has no RemoteForward, because
rsync must run on the instance.

With --tunnel, the entry is for gce tunnel. It forwards --port from the
instance to the same port on this machine.

The entry goes to ~/.config/cloudkit/ssh_config (%APPDATA%\cloudkit\ssh_config
on Windows). Its ProxyCommand runs gcloud compute start-iap-tunnel, with the
zone and the project. The zone is --zone, else found from the name of the
instance. The project is --project, else the project of the active gcloud
configuration.

The key is ~/.ssh/google_compute_engine. host add never makes it. When it is
missing, host add says so and names the gcloud compute ssh command that makes
it.

--user is the OS user on the instance. The default is your local user name,
which fits a key in the instance metadata. With OS Login, gcloud logs in as a
name made from your account, so pass that name with --user.

host add asks before it adds the Include line at the top of ~/.ssh/config. With
--yes it adds the line. It adds the line once. At the end, host add runs doctor
--host on the entry. --dry-run shows each change and changes nothing.`,
		Example: `  ck gcp gce host add my-instance --project my-project --zone us-central1-a
  ck gcp gce host add --tunnel my-instance --port 8080
  ck gcp gce host add my-instance --host my-box --dry-run`,
	},
	"host rm": {
		Short: "Delete a host entry",
		Long: `Delete the host entry in the cloudkit SSH file. When no entry is left,
it also deletes the Include line from ~/.ssh/config. It keeps the gcloud key,
~/.ssh/google_compute_engine, because gcloud owns it. It asks first. --yes
skips the question.

With no host, Cloud Kit shows a pick list of the entries that host ls shows, in
a terminal. Without a terminal, or with -o json, it fails and names
ck gcp gce host ls.`,
		Example: `  ck gcp gce host rm gce-tunnel`,
	},
}
