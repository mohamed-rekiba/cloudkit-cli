# SSH, tunnels, and port forwards

Three tools reach an instance without a public IP and without an open port 22. On AWS they use SSM. On Google Cloud they use IAP (Identity-Aware Proxy).

| You want | Use |
|---|---|
| A shell | `ck aws ec2 ssh` or `ck gcp gce ssh` |
| To open a port of the instance on your machine | `port-forward` |
| To send traffic from the instance to your machine | `tunnel` |

## Port forward

A port forward opens a local port that leads to a port on the instance. It needs no host entry.

```sh
ck aws ec2 port-forward my-instance --remote 8080 --local 8080
ck gcp gce port-forward my-instance --remote 5432 --local 15432 --zone us-central1-a
```

`--remote` is the port on the instance. `--local` is the port on your machine. It defaults to the remote port. The forward starts again when the session ends. Press Ctrl+C to close it.

### Reach a database

On AWS, `--rds` forwards to an RDS database through the instance:

```sh
ck aws ec2 port-forward my-instance --rds my-db --local 15432
```

`ck` looks for a DB instance with that name, then a DB cluster. A cluster gives its writer endpoint. `--local` defaults to the port of the database. Then connect to `localhost:15432`.

The instance must reach the database: the security group of the database must accept the instance. Your role needs `rds:DescribeDBInstances` and `rds:DescribeDBClusters` to find the database, and `ssm:StartSession` for the document `AWS-StartPortForwardingSessionToRemoteHost`.

You can also pass a host that the instance can reach: `--host db.internal --remote 5432`.

## Host entries

A tunnel and a sync use a host entry: a `Host` block that tells `ssh` how to reach one instance. `ck` writes the entries in its own file, `~/.config/cloudkit/ssh_config` (on Windows, `%APPDATA%\cloudkit\ssh_config`). It adds one `Include` line at the top of your `~/.ssh/config`, after it asks. It changes no other line.

```sh
ck aws ec2 host add my-instance
ck aws ec2 host add --tunnel my-instance --port 8080
ck gcp gce host add my-instance --zone us-central1-a
ck aws ec2 host ls
ck aws ec2 host rm ec2-tunnel
```

| Cloud | Kind | Default host name | Default user |
|---|---|---|---|
| AWS | sync | `ec2-sync` | `ec2-user` |
| AWS | tunnel (`--tunnel`) | `ec2-tunnel` | `tunnel` |
| Google Cloud | sync | `gce-sync` | your local user name |
| Google Cloud | tunnel (`--tunnel`) | `gce-tunnel` | your local user name |

Use `--host` to pick another name, and `--dry-run` to see each change and change nothing. After it writes the entry, `host add` runs `ck doctor --host` on it.

On AWS, `host add` makes a key pair in `~/.ssh/cloudkit/`. The key never lives on the instance. On each connection, `ck` pushes the public key with EC2 Instance Connect, and the instance accepts it for 60 seconds. On Google Cloud, the entry uses the key of `gcloud`, `~/.ssh/google_compute_engine`. Run `gcloud compute ssh` once if it does not exist.

## Tunnel

A tunnel sends traffic from a port on the instance to a port on your machine. Use it to debug an app on your laptop while real requests reach it.

```sh
ck aws ec2 tunnel
ck aws ec2 tunnel my-host
ck gcp gce tunnel my-host
```

With no name, `ck` opens the entry `ec2-tunnel` (or `gce-tunnel`). One tunnel runs for each entry. Press Ctrl+C to close it. A closed tunnel is a normal end, and the exit code is 0.

While it runs, `ck` keeps one line up to date:

```text
╭  AWS  ec2 tunnel  my-host
│
│ ✔ Checked the credentials  my-profile · us-east-1 0.71s
│
│ ● my-host  connected  :8080 → localhost:8080  up 12m
```

When the link drops, `ck` connects again. After the fifth failed try in a row, it stops. When `ssh` says `remote port forwarding failed`, another session holds the port, and the tunnel stops at once.

### Set up a tunnel on AWS

1. The instance owner runs `ck aws ec2 prepare my-instance` once for each instance. It supports Amazon Linux 2023. It shows what it will change, and asks first. At the end it prints the IAM policy for the developers.
2. Each developer runs `ck aws ec2 host add --tunnel my-instance` once.
3. Each day, the developer runs `ck aws ec2 tunnel`.

`prepare` makes the OS user `tunnel`. That user can open one remote forward on one port, and nothing else: no shell, no command, and no other forward. `--tunnel-user` and `--port` change the user and the port. `--dry-run` prints the script and changes nothing.

A developer needs these rights:

- `ec2-instance-connect:SendSSHPublicKey` for the OS user of the entry.
- `ssm:StartSession` on the instance and on the document `AWS-StartSSHSession`.
- `ssmmessages:OpenDataChannel`.

The instance must also show as a managed node in Systems Manager.

## Check a host entry

```sh
ck doctor --host my-host
ck doctor --host my-host --remote
```

`ck doctor --host` shows one row for each check: the entry, the `ProxyCommand`, the host name, the user, the key, the forward, and your credentials. With `--remote`, it also checks that `rsync` is on the instance. Each failed row names the fix.
