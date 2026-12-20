# Sync

`ck gcp gce sync` copies files with `rsync` between your machine and a GCE instance, over IAP. `ck sync` does the same for a host entry of any cloud.

## What it does

It runs `rsync` with `ssh` as the remote shell. The host entry sends the SSH link through `gcloud compute start-iap-tunnel`. A remote path is `<host-entry>:<path>`. When the link drops, the sync tries again. With `--watch`, it runs again every 5 seconds until Ctrl+C.

## Why use it

- The instance needs no public IP.
- `rsync` sends only the changes.
- `--exclude`, `--delete`, `--dry-run`, and `--watch` work as you expect.

## When to use something else

- For one file, `gcloud compute scp` can be enough.
- To send a port, use the [port forward](port-forward.md) or the [tunnel](tunnel.md).
- To copy between EC2 and GCE, use `ck sync`. See [Sync between clouds](../sync-between-clouds.md).

## How it works

![rsync on your machine reads the host entry. gcloud sends the SSH link through IAP to port 22 of the GCE instance, and the files go to a folder on the instance.](../diagrams/gcp-sync.svg#only-light)
![rsync on your machine reads the host entry. gcloud sends the SSH link through IAP to port 22 of the GCE instance, and the files go to a folder on the instance.](../diagrams/gcp-sync-dark.svg#only-dark)

## Set up

1. Sign in: `ck gcp session`. See [Login and sessions](login.md).
2. Run `gcloud compute ssh my-instance --zone us-central1-a` once, so the key `~/.ssh/google_compute_engine` exists.
3. Make a host entry:

```sh
ck gcp gce host add my-instance --zone us-central1-a --project my-project
```

The default host name is `gce-sync`. Use `--host` for another name. With OS Login, pass the OS Login name with `--user`. See [GCE](gce.md#setup).

Your machine needs `ssh` and `rsync`. The instance needs `rsync`. Check both: `ck doctor --host gce-sync --remote`.

## Use it

```sh
ck gcp gce sync ./site/ my-host:/var/www/site
ck gcp gce sync my-host:/var/log/app ./logs
ck gcp gce sync --watch --exclude node_modules ./app/ my-host:app
ck sync --delete ./site/ my-host:/var/www/site
```

| Flag | What it does |
|---|---|
| `--delete` | Delete files in the destination that the source does not have. |
| `--dry-run` | Show what would change, and change nothing. |
| `--exclude` | Skip files that match the pattern. Repeat for more. |
| `--watch` | Run again every 5 seconds until Ctrl+C. |
| `--direct`, `--via` | Between two instances only. See below. |

A local path with a colon needs a `./` prefix, such as `./a:b`. A push needs the local path to exist. `--watch` and `--dry-run` do not work together.

### Between two instances

With two remote paths, `ck` copies the contents of the first folder into the second, in two passes through the relay folder on your machine. The folder is `~/.cache/cloudkit/relay/` (or under `XDG_CACHE_HOME`). It stays, so the next run sends only the changes. It holds a copy of the data: remove it when you no longer need it. `--watch` is an error here, and the two paths need two different host entries.

```sh
ck sync my-host:/srv/app my-other-host:/srv/app
```

`--direct` runs `rsync` on the first instance with the second as its destination, so the data skips your machine. It uses your ssh-agent, and root on the first instance can use the agent while the sync runs. Use it only when you trust that instance. A GCE destination must already accept your `gcloud` key. See `ck sync --help` and [Sync between clouds](../sync-between-clouds.md).

## Rights and needs

- `gcloud`, `ssh`, `rsync`, and a session.
- The role IAP-secured Tunnel User (`roles/iap.tunnelResourceAccessor`) on the instance or the project. It holds the permission `iap.tunnelInstances.accessViaIAP`.
- A firewall rule that lets IAP reach the port: ingress from `35.235.240.0/20` to the port, such as `22` for SSH. `ck` does not check it.
- Your key on the instance, through OS Login or the metadata.

## Limits and safety

- One sync runs for each remote path. A second start fails at once with the process ID of the first. The lock is `cloudkit-sync-<host>-<checksum>.lock` in the temp folder. `/data` and `/data/` share a lock.
- `--delete` removes files in the destination. Run `--dry-run` first.
- After 5 failed tries in a row, `ck` stops. Some `rsync` errors stop it at once, because another try cannot fix them. See [Reconnects](../concepts/reconnects.md).
- The check of the token runs after the lock. A dead token in a terminal starts `gcloud auth login`.

## Explain it

```sh
ck gcp gce sync ./site/ my-host:/var/www/site --explain
```

It shows the `rsync` command, with `-az --partial` and the `ssh` options. It takes no lock and checks no token. With `--watch`, it shows one pass. Between two instances, it shows both passes, or the `ssh` command of `--direct`. See [Explain a command](../concepts/explain.md).

## Fixes

| You see | Fix |
|---|---|
| `source and destination are both local` | Make one path `<host-entry>:<path>`. |
| `the local path ... does not exist` | Check the path of the source. |
| `the SSH host entry ...` fails | Run `ck doctor --host my-host --remote`. |
| `a sync for ... is already running (pid ...)` | Close the first, or run the `kill` command in the message. |
| `Permission denied (publickey)` | Run `gcloud compute ssh` once. With OS Login, set `--user` in `host add`. |
| `rsync: command not found` on the instance | Install `rsync` on the instance. |
