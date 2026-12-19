# 0003: `sync` is the only way to move files

## Status

accepted

## Decision

`ck` has no `upload` command and no `download` command. `ck sync` moves files in both directions with `rsync`, through a host entry of SSH. It also copies between two instances, even on two clouds. `ck aws ec2 sync` and `ck gcp gce sync` are the same job, fixed to one cloud.

## Why

- `sync` does both directions, with `--watch`, `--delete`, `--dry-run`, and `--exclude`, and it resumes large files.
- A copy over SSM or IAP alone has no resume, no progress, and no check of the result.
- One way to move files is one set of code and one set of tests.
- `sync` runs in the reconnect loop with a lock, so a dropped link recovers, and one sync runs for each remote path.

## Cost

- A sync needs a host entry, a key that the instance accepts, and `rsync` on the instance. A user with no SSH key cannot move files with `ck`.
- `ck doctor --host <ssh-host> --remote` checks what a sync needs.
- Windows has no `rsync`: see [0007](0007-windows-support.md).

## Where

- [../commands.md](../commands.md), [../ssh.md](../ssh.md), [../behaviour.md](../behaviour.md)
- `internal/sshrun/`, `internal/cli/sync.go`, `internal/job/`
