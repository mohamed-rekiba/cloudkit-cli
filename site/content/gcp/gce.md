# GCE

`ck gcp gce` starts, stops, and reaches Compute Engine instances. It reaches an instance over IAP, so the instance needs no public IP.

An `<instance>` is a name or an ID. Without `--zone`, `ck` finds the zone from the name. When two zones hold an instance of that name, `ck` shows a pick list. With no instance, a terminal shows a pick list of the instances that fit the command. Without a terminal, or with `-o json`, the command fails and names `ck gcp gce ls`.

`--zone` and `--project` are on every `ck gcp` command. A name with `--zone` makes a full command: `ck` makes no lookup for it. The project is `--project`, else the project of the configuration of the session.

## Instances

| Command | What it does |
|---|---|
| `ls` | List instances. |
| `start [instance]` | Start an instance. |
| `stop [instance]` | Stop an instance. It asks first. |
| `restart [instance]` | Reset an instance hard, like a power cut. It asks first. |

```sh
ck gcp gce ls
ck gcp gce ls --zone us-central1-a --state running --name '^web'
ck gcp gce ls --label env=dev -o json
ck gcp gce start my-instance --zone us-central1-a --wait
ck gcp gce stop --wait
ck gcp gce restart my-instance --zone us-central1-a
```

- `ls` takes `--name` (a regular expression that matches any part of the name), `--state`, and `--label k=v` (repeat for more). `--zone` limits the list to one zone. A stopped instance shows as `stopped`.
- `--wait` makes `start` wait until the instance runs, and `stop` wait until it stops. A `restart` always waits, with or without `--wait`.
- `stop` and `restart` ask first. The default answer is no. `--yes` answers yes. `start` asks nothing.
- A restart gives the guest OS no clean shutdown, so it can lose data that it has not written to disk.
- `start` offers the stopped instances. `stop` and `restart` offer the running ones.

## Connect

| Command | What it does | Page |
|---|---|---|
| `ssh [instance]` | Open SSH with `gcloud compute ssh`, or run one command. | below |
| `port-forward [instance]` | Forward a local port to a port on the instance, over IAP. | [Port forward](port-forward.md) |
| `tunnel [ssh-host]` | Open the reverse forward of a host entry, over IAP. | [Tunnel](tunnel.md) |

### ssh

```sh
ck gcp gce ssh my-instance
ck gcp gce ssh my-instance --iap --zone us-central1-a -- df -h
```

`ck` runs `gcloud compute ssh`. With `--iap`, it adds `--tunnel-through-iap`. Without `--iap`, `ck` adds no IAP flag, and `gcloud` picks the route. Words after `--` are one command, which runs on the instance. `gcloud` puts your key on the instance, through OS Login or the metadata of the instance.

## Files

| Command | What it does | Page |
|---|---|---|
| `sync <src> <dst>` | Copy files with `rsync` over IAP. | [Sync](sync.md) |

```sh
ck gcp gce sync ./site/ my-host:/var/www/site
```

`my-host` is a host entry, not an instance. Make it in the next section.

## Setup

| Command | What it does |
|---|---|
| `host add [instance]` | Write a host entry for sync, or for a tunnel with `--tunnel`. |
| `host ls` | List the host entries of this cloud. |
| `host rm [host]` | Delete a host entry. It asks first. |

```sh
ck gcp gce host add my-instance --zone us-central1-a --project my-project
ck gcp gce host add --tunnel my-instance --port 8080 --zone us-central1-a
ck gcp gce host ls
ck gcp gce host rm gce-tunnel
```

- The default host names are `gce-sync` and `gce-tunnel`. `--host` picks another name.
- `--user` is the OS user on the instance. The default is your local user name. With OS Login, `gcloud` logs in as a name made from your account: pass that name with `--user`.
- The entry uses the key of `gcloud`, `~/.ssh/google_compute_engine`. `host add` never makes it. When it is missing, `host add` warns and names the `gcloud compute ssh` command that makes it. `host rm` keeps the key.
- `host add` asks before it adds one `Include` line to `~/.ssh/config`. The default answer is yes. At the end it runs `ck doctor --host` on the entry.
- `--dry-run` shows each change and changes nothing.

See [Host entries](../concepts/host-entries.md) for the files.

## Rights and needs

- `gcloud` on your machine, and a session. See [Login and sessions](login.md).
- For a shell with `--iap`, a port forward, a tunnel, or a sync: the role IAP-secured Tunnel User (`roles/iap.tunnelResourceAccessor`), and a firewall rule for ingress from `35.235.240.0/20` to the port. `ck` does not check them.
- For `ssh` and for a host entry: a way for your key to reach the instance. `gcloud` uses OS Login or the metadata of the instance. OS Login needs the role `roles/compute.osLogin`, or `roles/compute.osAdminLogin` for admin rights. A user from another organization also needs `roles/compute.osLoginExternalUser`.
- For a tunnel or a sync: `ssh` and `rsync` on your machine, and `rsync` on the instance.

## Explain it

`--explain` shows the `gcloud` command and runs nothing.

```sh
ck gcp gce stop my-instance --zone us-central1-a --explain
```

```text
gcloud compute instances stop my-instance --zone us-central1-a --async
```

`restart` shows `gcloud compute instances reset`. `ls` shows `gcloud compute instances list`. A command with a name and `--zone` makes no call. A name with no `--zone` makes one read call to find the zone. See [Explain a command](../concepts/explain.md).

## Fixes

| You see | Fix |
|---|---|
| `No session in this terminal.` | Run `ck gcp session`. |
| `no instance named ...` | Run `ck gcp gce ls`. Check the project and the zone. |
| `name the instance. There is no pick list without a terminal` | Name the instance, or run the command in a terminal. |
| `... is not an instance state` | Use one of `provisioning`, `staging`, `running`, `stopping`, `stopped`, `suspending`, `suspended`, `repairing`. |
| `... is not a regular expression` | Fix the pattern of `--name`. |
