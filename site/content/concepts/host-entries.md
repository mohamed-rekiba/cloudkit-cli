# Host entries and SSH keys

A host entry is a `Host` block of an SSH config file. It tells `ssh` how to reach one instance. `ck` writes the entries. `ck sync` and the tunnel commands read them.

An entry opens the connection over SSM on AWS, or over IAP on Google Cloud. The instance needs no public IP and no open port 22.

## Where the files are

| File | What it holds |
|---|---|
| `~/.config/cloudkit/ssh_config` | The SSH file of Cloud Kit. `ck` owns it, and it holds the host entries. On Windows: `%APPDATA%\cloudkit\ssh_config`. |
| `~/.ssh/config` | Your own SSH file. `ck` adds one `Include` line at the top, and changes nothing else. |
| `~/.ssh/cloudkit/<host>` and `<host>.pub` | The key pair of one AWS host entry. |
| `~/.ssh/google_compute_engine` | The key of `gcloud`. Google Cloud entries use it. `ck` never makes, changes, or deletes it. |

The `Include` line is `Include ~/.config/cloudkit/ssh_config`. It sits above every `Host` line, so `ssh` reads the entries first.

`ck` reads an entry with `ssh -G <host>`. So an entry that you wrote by hand works for `ck sync` and the tunnel commands too. `ck` finds the cloud of an entry from its `ProxyCommand`.

## Add an entry

```sh
ck aws ec2 host add my-instance --profile my-profile --region us-east-1
ck aws ec2 host add --tunnel my-instance --port 8080
ck gcp gce host add my-instance --zone us-central1-a --project my-project
```

`host add` takes these steps, in this order:

1. It asks before it adds the `Include` line. `--yes` answers yes. On a no, it still writes the entry, then warns that `ssh` does not read the entry until the line is at the top of `~/.ssh/config`.
2. On AWS, it makes the key pair. On Google Cloud, it checks that the key of `gcloud` exists.
3. It writes the entry to the SSH file of Cloud Kit. An entry with the same host name is replaced. Every other line stays.
4. It adds the `Include` line, when you said yes and the line is not there.
5. It runs `ck doctor --host <host>` on the new entry, and shows each check.

`--dry-run` shows each change and changes nothing. A failed write never leaves half a file.

With no `--host`, the entry gets a default name. On AWS the name is also the name of the key pair.

| Cloud | Kind | Host | User |
|---|---|---|---|
| AWS | sync | `ec2-sync` | `ec2-user` |
| AWS | tunnel (`--tunnel`) | `ec2-tunnel` | `tunnel` |
| Google Cloud | sync | `gce-sync` | your local user name |
| Google Cloud | tunnel (`--tunnel`) | `gce-tunnel` | your local user name |

A host name uses letters, digits, dots, dashes, and underscores, and starts with a letter or a digit. `--port` works with `--tunnel` only.

## The SSH keys

On AWS, `host add` makes an ed25519 key pair with no passphrase, with `ssh-keygen`, in `~/.ssh/cloudkit/<host>` and `<host>.pub`. The mode is 600. It never overwrites a key. A private key with no public key gets its public key back from `ssh-keygen -y`. A public key with no private key is an error: move or delete the public key, then run the command again.

The instance holds no key of yours. On each connection, `ck` pushes the public key to the instance with EC2 Instance Connect. The instance accepts it for 60 seconds, which is enough to log in.

On Google Cloud, the key is `~/.ssh/google_compute_engine`. When it is missing, `host add` says so and names the `gcloud compute ssh` command that makes it. With OS Login, `gcloud` logs in as a name made from your account: pass it with `--user`.

The private key stays on your machine.

## What an entry looks like

An AWS entry for a sync:

```text
Host ec2-sync
    HostName i-0123456789abcdef0
    User ec2-user
    IdentityFile ~/.ssh/cloudkit/ec2-sync
    ServerAliveInterval 30
    ExitOnForwardFailure yes
    ProxyCommand ck aws ec2 proxy %h %p --user %r --key ~/.ssh/cloudkit/ec2-sync.pub --profile my-profile --region us-east-1
```

With `--tunnel`, the user is `tunnel`, and the entry has one more line before `ServerAliveInterval`:

```text
    RemoteForward 0.0.0.0:8080 localhost:8080
```

A Google Cloud entry:

```text
Host gce-sync
    HostName my-instance
    User my-user
    IdentityFile ~/.ssh/google_compute_engine
    ServerAliveInterval 30
    ExitOnForwardFailure yes
    ProxyCommand gcloud compute start-iap-tunnel %h 22 --listen-on-stdin --zone us-central1-a --project my-project
```

- `HostName` is the instance ID on AWS, and the instance name on Google Cloud.
- `ProxyCommand` carries the profile and the region (AWS), or the project and the zone (Google Cloud). A command for the entry needs no `--profile` or `--zone`.
- `ExitOnForwardFailure yes` makes `ssh` exit when the instance refuses the forward, so a tunnel never runs without its forward.

## List entries

```sh
ck aws ec2 host ls
```

The columns are `HOST`, `INSTANCE`, `USER`, and `KIND`. `KIND` is `tunnel` for an entry with a `RemoteForward`, and `sync` for the rest. `-o json` gives the keys `host`, `instance`, `user`, and `kind`. An entry with a list or a pattern in its `Host` line is not one that `ck` made, so `host ls` leaves it out.

## Remove an entry

```sh
ck aws ec2 host rm ec2-tunnel
```

`host rm` asks first, and names what goes. It deletes the entry, then the key pair on AWS, then the `Include` line when no entry is left. On Google Cloud it keeps the key of `gcloud`. With no host, a terminal shows a [pick list](pick-lists.md) of the entries.

## Check an entry

```sh
ck doctor --host my-host
ck doctor --host my-host --remote
```

`ck doctor --host` shows one row for each check: the entry, the `ProxyCommand`, `HostName`, `User`, `IdentityFile`, `RemoteForward`, and the credentials. `--remote` also checks that `rsync` is on the instance. Each failed row names the fix. The command exits with 1 when a check fails.

A sync entry has no `RemoteForward` on purpose, so that check does not warn after `host add` makes one.

## Where to go next

See [AWS EC2](../aws/ec2.md) and [Google Cloud GCE](../gcp/gce.md) for the commands of each cloud. See [Reconnects and locks](reconnects.md) for what a tunnel does when the link drops.
