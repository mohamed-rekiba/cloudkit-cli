# SSH host entries

A host entry tells `ssh` how to reach one instance. `ck` writes the entries. `ck sync` and the tunnel commands read them. An entry opens the connection over SSM on AWS, or over IAP on Google Cloud. The instance needs no public IP and no open port 22.

## Where the files are

| File | What it holds |
|---|---|
| `~/.config/cloudkit/ssh_config` | The cloudkit SSH file. `ck` owns it, and it holds the host entries. `XDG_CONFIG_HOME` moves it on Linux and macOS. On Windows it is `%APPDATA%\cloudkit\ssh_config`. |
| `~/.ssh/config` | Your own SSH file. `ck` adds one `Include` line at the top, and changes nothing else. |
| `~/.ssh/cloudkit/<host>` and `<host>.pub` | The key pair of one AWS host entry. |
| `~/.ssh/google_compute_engine` | The key of `gcloud`. Google Cloud entries use it. `ck` never makes, changes, or deletes it. |

The `Include` line is `Include ~/.config/cloudkit/ssh_config`. It sits above every `Host` line, so `ssh` reads the entries first. On Windows the line holds the full path with forward slashes, which `ssh` reads on every system.

To read an entry, `ck` runs `ssh -G <host>`, which prints what `ssh` would use. So an entry that you wrote by hand works for `ck sync` and the tunnel commands too.

`ck` finds the cloud of an entry from its `ProxyCommand`:

| The `ProxyCommand` has | Cloud |
|---|---|
| `ck aws ec2 proxy`, or `ssm start-session` | AWS |
| `start-iap-tunnel` | Google Cloud |

A plugin cloud owns no entry.

## The commands

Each cloud has the same `host` group. Run it as `ck aws ec2 host` or `ck gcp gce host`. [commands.md](commands.md) lists every flag.

| Command | What it does |
|---|---|
| `host add [instance]` | Makes the key pair (AWS), writes the host entry, adds the `Include` line, and runs `ck doctor --host` on the entry. |
| `host rm [host]` | Deletes the host entry, and on AWS its key pair. |
| `host ls` | Lists the host entries of the cloud. The columns are `HOST`, `INSTANCE`, `USER`, and `KIND`. `-o json` gives the keys `host`, `instance`, `user`, and `kind`. |
| `ck aws ec2 prepare [instance]` | Sets up the instance for a tunnel, over SSM. The instance owner runs it once. See [ec2-tunnel.md](ec2-tunnel.md). |
| `ck aws ec2 proxy <instance> <port>` | The `ProxyCommand` of an AWS entry. `ssh` runs it. A person does not. |

`KIND` is `tunnel` for an entry with a `RemoteForward`, and `sync` for the rest. An entry with a list or a pattern in its `Host` line is not one that `ck` made, so `host ls` leaves it out.

### Add an entry

```sh
ck aws ec2 host add my-instance --profile my-profile --region us-east-1
ck aws ec2 host add --tunnel my-instance --port 8080
ck gcp gce host add my-instance --zone us-central1-a --project my-project
```

`host add` takes these steps, in this order:

1. It asks before it adds the `Include` line. `--yes` answers yes. With no, it still writes the entry, and then warns that `ssh` does not read the entry until the line is at the top of `~/.ssh/config`.
2. On AWS, it makes the key pair. On Google Cloud, it checks that the key of `gcloud` exists.
3. It writes the entry to the cloudkit SSH file. An entry with the same host name is replaced. Every other line of the file stays.
4. It adds the `Include` line, when you said yes and the line is not there.
5. It runs `ck doctor --host <host>` on the new entry, and shows each check.

`--dry-run` shows each change and changes nothing, and `doctor` does not run. Each file change goes through a temp file in the same folder, so a failed write never leaves half a file.

Without `--host`, the entry gets a default name. On AWS the name is also the name of the key pair.

| Cloud | Kind | Host | User |
|---|---|---|---|
| AWS | sync | `ec2-sync` | `ec2-user` |
| AWS | tunnel (`--tunnel`) | `ec2-tunnel` | `tunnel` |
| Google Cloud | sync | `gce-sync` | your local user name |
| Google Cloud | tunnel (`--tunnel`) | `gce-tunnel` | your local user name |

A host name uses letters, digits, dots, dashes, and underscores, and starts with a letter or a digit. A user, a profile, a region, a project, and a zone use letters, digits, and `. _ @ : + = , / -`. A space or a quote would change the meaning of a line of the file, so `host add` refuses it.

`--port` is for `--tunnel` only. Without `--tunnel`, `host add` stops with an error, because a sync entry has no `RemoteForward`.

### Remove an entry

```sh
ck aws ec2 host rm ec2-tunnel
```

`host rm` asks first, and names what goes. It deletes the entry, then the key pair on AWS, then the `Include` line when no entry is left. On Google Cloud it keeps the key of `gcloud`. With no host, a terminal shows a pick list of the entries that `host ls` shows.

## The entry of an instance

An AWS entry for a sync:

```sshconfig
Host ec2-sync
    HostName i-0123456789abcdef0
    User ec2-user
    IdentityFile ~/.ssh/cloudkit/ec2-sync
    ServerAliveInterval 30
    ExitOnForwardFailure yes
    ProxyCommand ck aws ec2 proxy %h %p --user %r --key ~/.ssh/cloudkit/ec2-sync.pub --profile my-profile --region us-east-1
```

With `--tunnel`, the user is `tunnel`, and the entry has one more line, before `ServerAliveInterval`:

```sshconfig
    RemoteForward 0.0.0.0:8080 localhost:8080
```

A Google Cloud entry:

```sshconfig
Host gce-sync
    HostName my-instance
    User my-user
    IdentityFile ~/.ssh/google_compute_engine
    ServerAliveInterval 30
    ExitOnForwardFailure yes
    ProxyCommand gcloud compute start-iap-tunnel %h 22 --listen-on-stdin --zone us-central1-a --project my-project
```

- `HostName` is the instance ID on AWS, and the instance name on Google Cloud.
- `ProxyCommand` carries the profile and the region (AWS), or the project and the zone (Google Cloud). `ck` takes the target of the entry from there, so a command for the entry needs no `--profile` or `--zone`.
- `ExitOnForwardFailure yes` makes `ssh` exit when the instance refuses the forward, so a tunnel never runs without its forward.
- The Google Cloud entry has no `sh -c`, so it is the same on Windows.

## AWS: keys, EC2 Instance Connect, and SSM

AWS gives the instance two checks. SSM checks your AWS login: your IAM role decides who may open a session. `sshd` checks your SSH key, and `sshd` knows nothing about IAM. `ck` joins the two so that no key lives on the instance.

On each connection, `ssh` runs `ck aws ec2 proxy`. The command takes these steps:

1. It reads the public key from the `--key` file.
2. It pushes the key to the instance with EC2 Instance Connect, for the OS user of the entry. The instance accepts the key for 60 seconds, which is enough to log in.
3. It opens an SSM session to the port with the document `AWS-StartSSHSession`. The standard input and output of the command carry the SSH connection.

Nothing else may write to standard output, so `proxy` draws no rail, no spinner, and no color. On a throttle from EC2 Instance Connect, `proxy` stops and shows the message of AWS. It does not try again. Wait a moment, then connect again.

SSM port forwarding alone cannot replace `sshd`. It carries traffic from your machine to the instance. A tunnel needs the other direction, and only `sshd` opens a remote forward. [adr/0010](adr/0010-ec2-instance-connect-for-ssh.md) gives the reasons.

The key pair is an ed25519 key with no passphrase, made by `ssh-keygen`, with mode 600. `host add` never overwrites a key. A private key with no public key gets its public key back from `ssh-keygen -y`. A public key with no private key is an error: move or delete the public key, then run the command again.

A developer needs these rights, on the instance and for the OS users of the entries:

- `ec2-instance-connect:SendSSHPublicKey`, with the condition `ec2:osuser` set to the user of the entry.
- `ssm:StartSession` on the instance and on the document `AWS-StartSSHSession`.
- `ssmmessages:OpenDataChannel`, for the session of the developer.

`ck aws ec2 prepare` prints a policy with these rights for the OS users `tunnel` and `ec2-user`. The instance owner gives it to each developer.

For a sync entry, the instance needs `rsync` and the agent of EC2 Instance Connect. `ck aws ec2 prepare` installs the agent. The instance must also be a managed node in Systems Manager.

`ck aws ec2 ssh` is a different path. It opens an SSM shell with no SSH, so it needs no host entry and no key.

On AWS, `host add` takes the profile from `--profile`, else from `AWS_PROFILE`. It takes the region from `--region`, else from the region that `ck` finds for the profile. A value that it cannot find stays out of the `ProxyCommand`, and `aws` uses its own default.

## Google Cloud: IAP

A Google Cloud entry runs `gcloud compute start-iap-tunnel` as its `ProxyCommand`. IAP (Identity-Aware Proxy) carries the connection to port 22 of the instance, with no public IP.

The key is `~/.ssh/google_compute_engine`, the key that `gcloud compute ssh` makes. When the key is missing, `host add` says so and names the `gcloud compute ssh` command that makes it.

The default user is your local user name, which fits a key in the metadata of the instance. With OS Login, `gcloud` logs in as a name made from your account. Pass that name with `--user`.

The zone is `--zone`, else found from the name of the instance. The project is `--project`, else the project of the active `gcloud` configuration.

## What `ck doctor --host` checks

```sh
ck doctor --host my-host
ck doctor --host my-host --remote
```

`ck doctor --host` reads the entry with `ssh -G`, and shows one row for each check. It reads the entry from the SSH files of the user, so it also checks an entry that you wrote by hand. It exits 1 when a check fails.

| Check | A pass means | Otherwise |
|---|---|---|
| `entry` | `ssh -G` finds an entry for the name. | Fail. |
| `ProxyCommand` | The command reaches a cloud of `ck`: AWS SSM, or Google Cloud IAP. | Fail. |
| `HostName` | It is set. On AWS it is an instance ID. | Fail. |
| `User` | The entry sets a user. | Fail. |
| `IdentityFile` | The entry sets a key. | Fail. |
| `RemoteForward` | The entry forwards a port. | Warning: a tunnel needs one, a sync does not. |
| Credentials | The credentials of the target of the entry work. | Fail. A bad credential is only a warning in a `ck doctor` run with no host. |
| `rsync on the instance` | With `--remote`: `rsync` is on the instance. | Fail. The check runs `ssh` with `BatchMode`, so it asks nothing. |

Each failed row names the fix. After `host add` makes a sync entry, the `RemoteForward` warning does not show, because a sync entry has none on purpose. `-o json` keeps every check.

## The sshd file of `prepare`

`ck aws ec2 prepare` writes `/etc/ssh/sshd_config.d/60-cloudkit-tunnel.conf`. The file has one `Match User` block for the tunnel user:

| Line | What it does |
|---|---|
| `AllowTcpForwarding remote` | The user may open a remote forward, and no local forward. |
| `PermitListen <port>` | The remote forward may listen on the tunnel port only. |
| `GatewayPorts clientspecified` | The client chooses the address that `sshd` listens on. |
| `ForceCommand /bin/false`, `PermitTTY no` | The user cannot run a command or get a shell. |
| `X11Forwarding no`, `AllowAgentForwarding no`, `AllowStreamLocalForwarding no` | The user cannot use these other forwards. |

A tunnel needs `GatewayPorts clientspecified`. By default `sshd` listens for a remote forward on the loopback of the instance only, and ignores the address in the `RemoteForward` line. The load balancer is another host, so it could not reach the port. The `RemoteForward` of a tunnel entry names `0.0.0.0`, and `clientspecified` lets `sshd` listen there. The security group of the instance then decides which hosts reach the port. The tunnel commands warn when a forward binds to the loopback only. See [ec2-tunnel.md](ec2-tunnel.md).

## Reach a database or a cache with `port-forward`

`ck aws ec2 port-forward` needs no host entry and no key. It opens an SSM session on the instance, and `ssh` plays no part. With `--rds <name>`, `ck` looks up the RDS DB instance with that identifier, else the DB cluster, and forwards a local port to its endpoint through the instance. A cluster gives its writer endpoint. `--local` defaults to the port of the database.

With `--cache <name>`, `ck` looks up an ElastiCache serverless cache with that name, then a replication group, then a cache cluster:

| Kind | Endpoint |
|---|---|
| Serverless cache | Its endpoint. |
| Replication group | The primary endpoint, or the configuration endpoint in cluster mode. |
| Cache cluster | The configuration endpoint of Memcached, or the endpoint of the one Redis node. |

A cache with encryption in transit needs TLS from the client, and its certificate names the endpoint, not `localhost`. Tell the client the name to check, or turn off the name check for this local forward. A replication group in cluster mode sends the client to the address of a node, which the forward does not reach: use a client that stays on the one endpoint, or forward to one node with `--host` and `--remote`.

The instance must reach the database: the security group of the database must accept the instance. Your role needs `ssm:StartSession` for the document `AWS-StartPortForwardingSessionToRemoteHost` (with `--host` or `--rds`), or `AWS-StartPortForwardingSession` (without them). For `--rds` it also needs `rds:DescribeDBInstances` and `rds:DescribeDBClusters`. For `--cache` it needs `elasticache:DescribeServerlessCaches`, `elasticache:DescribeReplicationGroups`, and `elasticache:DescribeCacheClusters`. `--rds` and `--cache` exclude `--remote`, `--host`, and each other. [commands.md](commands.md) lists the flags.
