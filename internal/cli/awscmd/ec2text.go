package awscmd

import "github.com/mohamed-rekiba/cloudkit-cli/internal/job"

// ec2Text is the help of the commands of ck aws ec2 that differs from the
// default of the builder.
var ec2Text = map[string]job.Text{
	"start": {Short: "Start an instance", Long: "Start an instance.", Wait: "wait until the instance runs"},
	"stop":  {Short: "Stop an instance", Long: "Stop an instance.", Wait: "wait until the instance stops"},
	"restart": {
		Short: "Restart an instance: reboot the OS",
		Long:  "Reboot the OS of an instance. The host and the IP addresses stay.",
		Wait:  "wait until the status checks pass",
	},
	"ssh": {
		Short: "Open an SSM shell, or run one command",
		Long: `Open an SSM shell on an instance. Words after -- are one command, which
runs on the instance through the SSM document AWS-StartInteractiveCommand. The
OS user comes from the Run As setting of Session Manager, not from Cloud Kit.`,
		Example: `  # Open a shell
  ck aws ec2 ssh i-0123456789abcdef0 --profile my-profile --region us-east-1
  # Run one command
  ck aws ec2 ssh i-0123456789abcdef0 -- df -h`,
	},
	"port-forward": {
		Short: "Forward a local port over SSM",
		Long: `Forward a local port over SSM to a port on the instance, or with --host to
a host that the instance can reach, such as a database. --local defaults to
--remote.

With --rds, Cloud Kit looks up the DB instance with that identifier, else the
DB cluster, and forwards to its endpoint and port through the instance.
--local defaults to the port of the database. --rds excludes --remote and
--host. A bare --rds shows a list of the databases. Put the instance before
it, or the instance becomes the name of the database.

With --cache, Cloud Kit looks up the ElastiCache cache with that name: a
serverless cache, then a replication group, then a cache cluster. --local
defaults to the port of the cache. A bare --cache shows a list. --cache
excludes --rds, --remote, and --host.

The forward starts again when the session ends. Press Ctrl+C to close it.`,
		Example: `  # Forward port 8080 of the instance
  ck aws ec2 port-forward i-0123456789abcdef0 --remote 8080
  # Reach a database behind the instance
  ck aws ec2 port-forward i-0123456789abcdef0 --remote 5432 --host my-db.internal
  # Reach an RDS database
  ck aws ec2 port-forward i-0123456789abcdef0 --rds my-db --local 15432
  # Pick the instance and the database from lists
  ck aws ec2 port-forward --rds --local 15432
  # Reach an ElastiCache cache
  ck aws ec2 port-forward i-0123456789abcdef0 --cache my-cache --local 16379`,
	},
	"tunnel": {
		Short: "Open a reverse SSH tunnel over SSM",
		Long: `Open the RemoteForward of an SSH host entry over SSM, and reconnect when
the link drops. The default SSH host entry is ec2-tunnel. One tunnel runs for
each entry. Press Ctrl+C to close it.`,
		Example: `  # Open the tunnel of the default host entry
  ck aws ec2 tunnel
  # Open the tunnel of the host entry my-host
  ck aws ec2 tunnel my-host --profile my-profile --region us-east-1`,
	},
	"sync": {
		Short: "Copy files with rsync over SSM",
		Long: `Copy files with rsync between a local path and an instance. One path is
remote: <ssh-host>:<path>, where <ssh-host> is an entry in ~/.ssh/config. A
local path with a colon needs a ./ prefix.

The sync tries again when the link drops. With --watch, it runs again every 5
seconds until Ctrl+C. One sync runs for each remote path.

With two remote paths, both EC2 host entries, ck copies the contents of the
first folder into the second through a cache folder on this machine. See:
ck sync --help. --watch is an error. --direct runs rsync on the first
instance instead: see ck sync --help.`,
		Example: `  # Send a folder to the instance
  ck aws ec2 sync ./site/ my-host:/var/www/site
  # Fetch a folder from the instance
  ck aws ec2 sync my-host:/var/log/app ./logs
  # Sync again on each change
  ck aws ec2 sync --watch --exclude node_modules ./app/ my-host:app`,
	},
	"host": {
		Short: "Host entries of SSH, for sync and tunnel",
		Long: `Make and remove the SSH host entries that sync and tunnel use, so no manual
SSH work is needed.

host add makes a key pair in ~/.ssh/cloudkit/<host>, writes a host entry to the
cloudkit SSH file, adds one Include line at the top of ~/.ssh/config
after it asks, and runs doctor on the entry. host rm undoes it. host ls lists
the entries.

The instance owner prepares the instance once with ck aws ec2 prepare.`,
	},
	"host add": {
		Short: "Add an SSH host entry for sync or a tunnel",
		Long: `Make the key pair and the host entry for ec2 sync. The entry logs in as
ec2-user and has no RemoteForward, because rsync must run on the instance.

With --tunnel, the entry is for ec2 tunnel. It logs in as the user tunnel and
forwards --port from the instance to the same port on this machine. The
instance owner prepares the instance once with ck aws ec2 prepare.

The key pair is an ed25519 key with no passphrase, in ~/.ssh/cloudkit/<host>
and <host>.pub, with mode 600. host add never overwrites a key. The entry goes
to ~/.config/cloudkit/ssh_config (%APPDATA%\cloudkit\ssh_config on Windows).
host add asks before it adds the Include line at the top of ~/.ssh/config.
With --yes it adds the line. It adds the line once.

At the end, host add runs doctor --host on the entry. --dry-run shows each
change and changes nothing.`,
		Example: `  ck aws ec2 host add i-0123456789abcdef0 --profile my-profile --region us-east-1
  ck aws ec2 host add --tunnel web-1 --port 8080
  ck aws ec2 host add web-1 --host my-box --dry-run`,
	},
	"host rm": {
		Short: "Delete a host entry and its key",
		Long: `Delete the key pair in ~/.ssh/cloudkit and the host entry in the cloudkit SSH file. When no entry is left, it also deletes the Include line from
~/.ssh/config. It asks first. --yes skips the question.

With no host, Cloud Kit shows a pick list of the entries that host ls shows, in
a terminal. Without a terminal, or with -o json, it fails and names
ck aws ec2 host ls.`,
		Example: `  ck aws ec2 host rm ec2-tunnel`,
	},
	"prepare": {
		Short: "Prepare the instance for a tunnel",
		Long: `Prepare the instance for a tunnel: the Instance Connect agent, the tunnel
user, and the sshd rule. It runs once for each instance, over SSM. The owner
of the instance runs this command, not a developer. It needs the right to run
SSM commands on the instance.

The script installs the EC2 Instance Connect agent when it is missing, makes
the tunnel user with no password, writes /etc/ssh/sshd_config.d/60-cloudkit-tunnel.conf,
checks it with sshd -t and sshd -T, and reloads sshd. When a check fails, it
puts the old file back and reloads nothing. A second run changes nothing.

It supports Amazon Linux 2023. Amazon Linux 2 has OpenSSH 7.4, so the script
stops before the tunnel user there: use "ck aws ec2 host add" instead.

The command shows what will change and asks first. --dry-run prints the
script and changes nothing. At the end it prints the IAM policy for the
developers of the instance.`,
		Example: `  ck aws ec2 prepare web --dry-run
  ck aws ec2 prepare web --tunnel-user tunnel --port 8080 --yes`,
	},
	"proxy": {
		Short: "The ProxyCommand of an SSH host entry",
		Long: `The ProxyCommand of an SSH host entry. ssh runs it. A person does not.

The command pushes the public key to the instance with EC2 Instance Connect,
which accepts it for 60 seconds. Then it opens an SSM session to the port with
the document AWS-StartSSHSession. The stdin and stdout of the command carry the
SSH connection, so nothing else writes to stdout.

<instance> is an instance ID. On a throttle, the command stops and shows the
message of AWS. It does not try again.`,
		Example: `  ProxyCommand ck aws ec2 proxy %h %p --user %r --key ~/.ssh/cloudkit/ec2-tunnel.pub --profile my-profile --region us-east-1`,
	},
}
