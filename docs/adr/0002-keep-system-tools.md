# 0002: Keep the system tools

## Status

accepted

## Decision

cloudkit runs `aws`, `gcloud`, `ssh`, `rsync`, and `session-manager-plugin` as system tools, and does not replace them with Go code. It uses the Go AWS SDK only for read calls, such as `sts` and `ec2 describe-instances`.

## Why

- Users of SSM and IAP have these tools already.
- `ssh` reads `~/.ssh/config` in full: `ProxyCommand`, keys, the agent, and `known_hosts`. A Go SSH client must copy all of it, and small differences break real setups.
- OpenSSH owns the key handling, and AWS owns the SSM protocol in the plugin. When AWS changes the protocol, cloudkit changes nothing.
- `rsync` is proven. The Go rsync, `gokrazy/rsync`, says that it is less tested than the original, and `sync --delete` deletes files.
- The SDK reads the same `~/.aws/config` and SSO cache as the CLI, and gives typed results in place of `--query` strings and text parsing.

We weighed Go libraries for each tool: `x/crypto/ssh` for `ssh`, Gimlet or ecstoolkit for the SSM stream, and `gokrazy/rsync` or SFTP for `rsync`. Each one works in part, and each one moves protocol upkeep into this repo.

## Cost

- A user installs five system tools. `cloudkit doctor` checks them, and the Homebrew formula names what it can.
- Versions of `ssh` and `rsync` differ across machines.
- Tests prove the logic of cloudkit with a fake runner, not the behaviour of the system tools.
- There is no Windows build.

## Where

- [`../spec/decisions.md`](../spec/decisions.md)
- [`../spec/architecture.md`](../spec/architecture.md)
- `internal/run/`, `internal/aws/`, `internal/gcp/`
