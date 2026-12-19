# Sync files

`ck sync` copies files with `rsync`. It is the only way `ck` moves files. It works between your machine and an instance, and between two instances of any cloud.

A remote path is `<host>:<path>`. The `<host>` is a [host entry](tunnels.md#host-entries). A local path that has a colon needs a `./` prefix.

## Copy to and from an instance

```sh
ck aws ec2 host add my-instance --host my-host
ck sync ./site/ my-host:/var/www/site
ck sync my-host:/var/log/app ./logs
```

`ck` finds the cloud of the entry, AWS or Google Cloud, and checks the credentials of that cloud. When the link drops, the sync tries again.

```text
╭  AWS  sync  ./site/ → my-host:/var/www/site
│
│ ✔ Checked the credentials  my-profile · us-east-1 0.84s
│ ✔ Synced ./site/ → my-host:/var/www/site 2.10s
│   12 files, 3.4 MB
╰
```

## Flags

| Flag | What it does |
|---|---|
| `--dry-run` | Show what would change, and change nothing. Run this first. |
| `--delete` | Delete files in the destination that the source does not have. |
| `--exclude` | Skip files that match the pattern. Repeat for more. |
| `--watch` | Run again every 5 seconds until Ctrl+C. |

```sh
ck sync --watch --exclude node_modules ./app/ my-host:app
```

## Copy between two instances

```sh
ck sync my-host:/srv/app my-other-host:/srv/app
```

The two entries can be on different clouds: EC2 to GCE works. `ck` copies in two passes through a cache folder on your machine. It copies the first instance to the folder, then the folder to the second instance. The folder is `~/.cache/cloudkit/relay/<host>-<checksum>`. It stays, so the next run sends only the changes. It holds a copy of your data, so delete it when you no longer need it. `--watch` does not work between two instances.

### Skip your machine with --direct

```sh
ck sync --direct --via private my-host:/srv/app my-other-host:/srv/app
```

With `--direct`, `ck` runs `rsync` on the first instance, with the second as the destination. The data does not pass through your machine. The first instance needs a network path to the second, and your `ssh-agent` must hold the key of the second.

Use `--direct` only when you trust the first instance. Root on that instance can use your forwarded agent while the sync runs. `--via` picks the address of the second instance: `private` (the default) or `public`.

## Needs

The instance needs `rsync`. `ck doctor --host my-host --remote` checks it.
