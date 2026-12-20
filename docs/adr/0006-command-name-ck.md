# 0006: The command is `ck`

## Status

accepted

## Decision

The binary and the command that a user types are `ck`, for example `ck aws ec2 tunnel`. The product, the repo, the Go module, the Homebrew cask, the archives, and the config folder `~/.config/cloudkit` use the name `cloudkit`. The product name in prose is Cloud Kit.

## Why

A user types the command many times a day, so a short name saves time.

A name of two letters is too short to be safe as the name of a package or a folder, so the cask, the archives, and the folders use the long name. A release file then says what it holds.

We weighed `cloudkit` everywhere, which is long to type, and `ck` everywhere, which can clash with other software in a cask or a folder.

## Cost

- Two names for one product. The README says that the cask `cloudkit` installs the command `ck`.
- A change of the command name breaks the scripts and the startup files that name it.

## Where

- [../commands.md](../commands.md)
- `cmd/ck/`, `internal/cli/root.go`, `.goreleaser.yaml`, `Makefile`
