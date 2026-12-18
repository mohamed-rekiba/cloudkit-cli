# 0005: `ec2 sync` is the only way to move files on EC2

## Status

accepted

## Decision

cloudkit has no `ec2 upload` and no `ec2 download`. `cloudkit aws ec2 sync` moves files in both directions with `rsync`, through an SSH host entry.

## Why

- `ec2 sync` already does both directions, with `--watch`, `--delete`, `--dry-run`, and `--exclude`, and resumes large files with `--partial`.
- The Bash `ec2 upload` needs `expect` and `nc`, sends one file, and has no progress or check of the result.
- One way to move files is one set of code and tests.

## Cost

- `ec2 upload` needs only SSM. A sync needs an SSH host entry, a key that the instance accepts and that can run commands, and `rsync` on the instance. A user of SSM with no SSH key cannot move files with cloudkit.
- `cloudkit doctor --host <ssh-host> --remote` checks what a sync needs, and the README warns about the change.

## Where

- [`../spec/commands.md`](../spec/commands.md)
- [`../spec/decisions.md`](../spec/decisions.md)
- `internal/sshrun/`, `internal/aws/`
