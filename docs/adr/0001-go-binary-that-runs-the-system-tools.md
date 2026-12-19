# 0001: A Go binary that runs the system tools

## Status

accepted

## Decision

Cloud Kit is one Go binary, `ck`. It runs `aws`, `gcloud`, `ssh`, `rsync`, and `session-manager-plugin` as system tools, and does not build them again in Go.

The binary calls the AWS SDK for the calls that return data or change an instance: `ec2`, `ecs`, `rds`, `ssm`, `sts`, and EC2 Instance Connect. It calls no SDK for Google Cloud: every call goes through `gcloud`. Every connection goes through `ssh`, every file move through `rsync`, and every SSM or IAP session through the tool of the cloud.

## Why

- Users of SSM and IAP have these tools already, with their configuration and their login.
- `ssh` reads `~/.ssh/config` in full: `ProxyCommand`, keys, the agent, and `known_hosts`. A Go SSH client must copy all of it, and small differences break real setups.
- OpenSSH owns the key handling, and AWS owns the SSM protocol in the plugin. When AWS changes the protocol, `ck` changes nothing.
- `rsync` is proven, and `sync --delete` deletes files. A Go rsync library would be less proven.
- `gcloud` holds the configurations, the login, IAP, and the OS Login key. `ck` reads the JSON that it prints.
- The AWS SDK reads the same `~/.aws/config` and SSO cache as the AWS CLI, and gives typed results in place of `--query` strings and text parsing.
- A Go binary gives unit tests, one file to install, safe locks, and the same behavior in bash and zsh. It needs no `jq` or `expect`.

We weighed Go libraries for each tool: `x/crypto/ssh` for `ssh`, a Go client of the SSM stream, and a Go `rsync` or SFTP for `rsync`. Each one works in part, and each one moves the upkeep of a protocol into this repo.

A Go binary is a child process, so it cannot set the variables or the prompt of the shell that started it. [0008](0008-a-prompt-hook-and-a-session-for-each-terminal.md) covers that.

## Cost

- A user installs the system tools. `ck doctor` checks them, and the Homebrew cask names what it can.
- Versions of `ssh` and `rsync` differ across machines.
- Tests prove the logic of `ck` with a fake runner, not the behavior of the system tools. A change that depends on a tool also needs one run on a real instance.
- Windows has no `rsync`: see [0007](0007-windows-support.md).

## Where

- [../architecture.md](../architecture.md), "The runner"
- `internal/run/`, `internal/cloud/aws/`, `internal/cloud/gcp/`
