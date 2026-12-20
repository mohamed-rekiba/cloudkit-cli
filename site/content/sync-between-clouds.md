# Sync between clouds

`ck sync` copies files with `rsync`. With two remote paths, it copies from one instance to another. The two instances can be on different clouds, for example EC2 to GCE.

```sh
ck sync --delete my-host:/srv/app my-other-host:/srv/app
```

A remote path is `<ssh-host>:<path>`. The `<ssh-host>` is a [host entry](concepts/host-entries.md). `ck` finds the cloud of each entry and checks the credentials of that cloud. A local path with a colon needs a `./` prefix.

`ck sync` copies the contents of the first folder into the second.

## Two ways to copy

![By default, the files go from the first instance to the relay folder on your machine, then to the second instance. With --direct, the first instance sends them to the second one.](diagrams/sync-between-clouds.svg#only-light)
![By default, the files go from the first instance to the relay folder on your machine, then to the second instance. With --direct, the first instance sends them to the second one.](diagrams/sync-between-clouds-dark.svg#only-dark)

### Through your machine

This is the default. `ck` runs two passes:

1. The first instance to the relay folder on your machine.
2. The relay folder to the second instance.

The relay folder is `~/.cache/cloudkit/relay/<host-a>-<checksum>`. With `XDG_CACHE_HOME` set, it is under that folder. The folder stays, so the next run sends only the changes. It holds a copy of the data: remove it when you no longer need it.

`--delete` and `--exclude` apply to both passes. With `--dry-run`, the second pass compares with the relay folder as it is, not with what the first pass would have copied.

### Direct

```sh
ck sync --direct --via private my-host:/srv/app my-other-host:/srv/app
```

With `--direct`, `ck` runs `rsync` on the first instance, with the second instance as its destination. The data does not pass through your machine.

- `ck` finds the address of the second instance from the cloud API. `--via private` is the default. `--via public` uses the public address.
- Before the copy, `ck` checks from the first instance that port 22 of the second answers, and that your `ssh-agent` holds the key for the second instance. If the agent has no key, run `ssh-add <key>`.
- For an EC2 destination, `ck` pushes the public key with EC2 Instance Connect.
- For a GCE destination, run `gcloud compute ssh` once, so the instance accepts your `gcloud` key.
- The first instance needs a network path to the second.
- The first run adds the host key of the second instance to the `known_hosts` file of the first (`StrictHostKeyChecking=accept-new`).

The private key stays on your machine. The first instance uses it through the forwarded agent. Root on the first instance can use that agent while the sync runs. Use `--direct` only when you trust that instance.

## Flags

| Flag | What it does |
|---|---|
| `--delete` | Delete files in the destination that the source does not have. |
| `--exclude <pattern>` | Skip files that match the pattern. Repeat it for more. |
| `--dry-run` | Show what would change, and change nothing. |
| `--direct` | Run `rsync` on the first instance, with the second as its destination. |
| `--via private\|public` | With `--direct`, the address of the second instance. The default is `private`. |

`--watch` is an error between two instances. It works with one remote path only.

## Locks

A sync between two instances takes a [lock](concepts/reconnects.md#locks) on both remote paths. A second run on the same path fails at once and names the process that holds the lock.

## See the command first

```sh
ck sync --direct my-host:/srv/app my-other-host:/srv/app --explain
```

`--explain` shows both passes, or with `--direct` the `ssh` command that runs `rsync` on the first instance. See [Explain a command](concepts/explain.md).

## Other ways to sync

To send files to one instance or fetch them, see the sync page of each cloud: [AWS](aws/sync.md) and [Google Cloud](gcp/sync.md).
