# 0007: Windows is a supported platform

## Status

accepted

## Decision

`ck` builds and runs on Windows on amd64 and arm64, next to Linux and macOS. `install.ps1` installs it, and `ck shell install powershell` loads the prompt hook in PowerShell. Windows has its own build and its own zip archive. The Homebrew cask names the archives of Linux and macOS only.

## Why

Users on Windows work on the same AWS and GCP accounts, and WSL is not always allowed or set up. Most of `ck` is plain Go and calls of tools, so the Windows build costs a few parts that differ by platform.

We weighed Linux and macOS only, with WSL for Windows. It needs no extra code, but a user without WSL cannot use `ck`.

## Cost

- Five parts differ by platform, with build tags: the file locks (`LockFileEx` on Windows, `flock` elsewhere), the stop of a child process (no `SIGTERM` on Windows, so a kill), the check that a process runs, the swap of the running binary in `ck update`, and the shell code of the shell file.
- `ck aws ec2 sync` and `ck gcp gce sync` need `rsync`, which Windows does not have. They fail with a message that names WSL or an `rsync` port for Windows, and `ck doctor` reports it.
- CI runs the Go tests on a Windows runner, and tests `install.ps1` in PowerShell 7 and in Windows PowerShell 5.1.

## Where

- [../release.md](../release.md), [../testing.md](../testing.md)
- `internal/sshrun/lock_*.go`, `internal/run/stop_*.go`, `internal/session/alive_*.go`, `internal/selfupdate/swap_*.go`, `internal/shellinit/powershell.go`, `scripts/install.ps1`, `.goreleaser.yaml`
