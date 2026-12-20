# Command reference

Every command of `ck gcp`, with its flags. Run `ck help gcp` or add `-h` to a command for the help text on your machine.

## Flags on every command

| Flag | What it does |
|---|---|
| `--project` | The project. Default: the project of the active gcloud configuration. |
| `--zone` | The zone. Default: found from the name. |
| `--explain` | Show what the command would do, and change nothing. |
| `-o`, `--output` | Output format: `table` or `json`. Default: `table`. |
| `--timeout` | Time limit for each short call. Default: 30s. |
| `--verbose` | Log each call of a system tool to stderr. |
| `--yes` | Answer yes to every question. |

`ck gcp mig` adds `--region`. Each section below lists the flags of that command only.

## Sessions

### session

Pick a gcloud configuration, activate it, log in when the token fails, and show the account and the project. See [Login and sessions](login.md).

```sh
ck gcp session
ck gcp session my-config
```

No flags. Takes `[configuration]`.

### switch

Pick a configuration, activate it, and show the account and the project. It never logs in.

```sh
ck gcp switch my-config
```

No flags. Takes `[configuration]`.

### logout

Clear the gcloud variables of this terminal.

```sh
ck gcp logout
```

No flags.

### exec

Run a program with the variables of the session. The exit code is the one of the program.

```sh
ck gcp exec -- terraform plan
```

No flags. Takes `<program>`.

### Any other words

`ck gcp <words>` runs `gcloud <words>` with the session of the terminal.

```sh
ck gcp compute instances list
```

## GCE

### gce ls

List instances.

| Flag | What it does |
|---|---|
| `--name` | Only instances whose name matches this regular expression. |
| `--label` | Only instances with this label, as `k=v`. Repeat for more. |
| `--state` | Only instances in this state, such as `running` or `stopped`. |

```sh
ck gcp gce ls --zone us-central1-a --state running
```

### gce start

Start an instance. It asks nothing. See [GCE](gce.md#instances).

| Flag | What it does |
|---|---|
| `--wait` | Wait until the instance runs. |

```sh
ck gcp gce start my-instance --zone us-central1-a --wait
```

### gce stop

Stop an instance. It asks first.

| Flag | What it does |
|---|---|
| `--wait` | Wait until the instance stops. |

```sh
ck gcp gce stop my-instance --zone us-central1-a
```

### gce restart

Reset an instance hard, like a power cut. It asks first. It always waits.

| Flag | What it does |
|---|---|
| `--wait` | Accepted for the same form as the others. A restart always waits. |

```sh
ck gcp gce restart my-instance --zone us-central1-a --yes
```

### gce ssh

Open SSH with `gcloud compute ssh`, or run one command after `--`.

| Flag | What it does |
|---|---|
| `--iap` | Go through IAP. |

```sh
ck gcp gce ssh my-instance
ck gcp gce ssh my-instance --iap --zone us-central1-a -- df -h
```

### gce port-forward

Forward a local port to a port on the instance, over IAP. See [Port forward](port-forward.md).

| Flag | What it does |
|---|---|
| `--remote` | The port on the instance. Required. |
| `--local` | The port on your machine. Default: `--remote`. |

```sh
ck gcp gce port-forward my-instance --remote 5432 --local 15432 --zone us-central1-a
```

### gce tunnel

Open the reverse forward of a host entry, over IAP. The default entry is `gce-tunnel`. See [Tunnel](tunnel.md).

No flags. Takes `[ssh-host]`.

```sh
ck gcp gce tunnel
ck gcp gce tunnel my-host
```

### gce sync

Copy files with `rsync` between your machine and an instance, over IAP. See [Sync](sync.md).

| Flag | What it does |
|---|---|
| `--delete` | Delete files in the destination that the source does not have. |
| `--dry-run` | Show what would change, and change nothing. |
| `--exclude` | Skip files that match the pattern. Repeat for more. |
| `--watch` | Run again every 5 seconds until Ctrl+C. Not for two instances. |
| `--direct` | Between two instances: run `rsync` on the first. Use it only when you trust that instance. |
| `--via` | The address of the second instance for `--direct`: `private` or `public`. Default: `private`. |

```sh
ck gcp gce sync ./site/ my-host:/var/www/site
ck gcp gce sync --watch --exclude node_modules ./app/ my-host:app
```

### gce host add

Write a host entry for sync, or for a tunnel with `--tunnel`.

| Flag | What it does |
|---|---|
| `--tunnel` | Make an entry for a tunnel, with a `RemoteForward`. |
| `--host` | The `Host` name of the entry. Default: `gce-sync`, or `gce-tunnel` with `--tunnel`. |
| `--user` | The OS user on the instance. Default: your local user name. |
| `--port` | With `--tunnel`, the port to forward from the instance to the same port on your machine. Default: 8080. |
| `--dry-run` | Show each change, and change nothing. |

```sh
ck gcp gce host add my-instance --project my-project --zone us-central1-a
ck gcp gce host add --tunnel my-instance --port 8080
```

### gce host ls

List the host entries of this cloud, with the host, the instance, the user, and the kind (`sync` or `tunnel`).

No flags.

```sh
ck gcp gce host ls
```

### gce host rm

Delete a host entry. It asks first. It keeps the key of `gcloud`.

No flags. Takes `[host]`.

```sh
ck gcp gce host rm gce-tunnel
```

## MIG

All `mig` commands take `--region`: the region of the group. Default: found from the name. It excludes `--zone`. See [MIG](mig.md).

### mig ls

List managed instance groups.

```sh
ck gcp mig ls --region us-central1
```

### mig describe

Show a group. With `-o json`, the output is the whole `gcloud` description.

```sh
ck gcp mig describe my-mig -o json
```

### mig instances

List the instances of a group.

```sh
ck gcp mig instances my-mig
```

### mig resize

Change the target size of a group. It asks first. Takes `[group] <size>`.

| Flag | What it does |
|---|---|
| `--wait` | Wait until the group is stable. |

```sh
ck gcp mig resize my-mig 5 --region us-central1 --wait
```

### mig restart

Restart the instances of a group, one batch at a time. It asks first.

| Flag | What it does |
|---|---|
| `--wait` | Wait until the group is stable. |

```sh
ck gcp mig restart my-mig --wait
```

### mig recreate

Replace the instances of a group, one batch at a time. It asks first.

| Flag | What it does |
|---|---|
| `--wait` | Wait until the group is stable. |

```sh
ck gcp mig recreate my-mig --zone us-central1-a --wait
```
