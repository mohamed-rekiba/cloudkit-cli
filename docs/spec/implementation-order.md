# Implementation order

The steps run in this order. Each step is one commit, ends with `make ci` green, and ends with a check-in with the user.

## How to continue

1. Find the first step with the status `todo`.
2. Read the docs in its "Read" column, and the open questions in [README.md](README.md).
3. Do the step. Ask the user before a dependency that [decisions.md](decisions.md) does not list.
4. When the user accepts the step, set its status to `done`, in the same commit as the step.

Status values: `todo`, `doing`, `done`.

## Stage 1: Repo checks for the Bash version

| # | Status | Step | Read | Done when |
|---|---|---|---|---|
| 1 | todo | Change `ci.yml` to call `make ci`, with least permissions, SHA pins, concurrency, and timeouts | [pipeline.md](pipeline.md) | CI is green, with the same checks as before |
| 2 | todo | Add `dependabot.yml` for `github-actions` | [pipeline.md](pipeline.md) | Dependabot opens its first pull requests |
| 3 | todo | Add the pull request title check | [pipeline.md](pipeline.md) | A bad title fails the check |
| 4 | todo | Add `security.yml` with `gitleaks` | [pipeline.md](pipeline.md) | The scan passes |
| 5 | todo | Add `release.yml` with `release-please` at `release-type: simple` | [pipeline.md](pipeline.md) | The first release pull request opens |
| 6 | todo | Add `LICENSE`, `CODEOWNERS`, `SECURITY.md`, the templates, and `.pre-commit-config.yaml` | [pipeline.md](pipeline.md) | The hooks pass |
| 7 | todo | Add `CONTRIBUTING.md` | [pipeline.md](pipeline.md) | The user accepts the text |
| 8 | todo | Add `docs/repo-settings.md` | [pipeline.md](pipeline.md) | The user has the list |

## Stage 2: Go base

| # | Status | Step | Read | Done when |
|---|---|---|---|---|
| 9 | todo | Add `go.mod`, `cmd/cloudkit/main.go` with the signal context and the one `os.Exit`, `newRootCmd(deps)`, `cloudkit version`, the make targets, and `.golangci.yml` | [architecture.md](architecture.md), [pipeline.md](pipeline.md) | `make ci` runs Shellcheck, the Bash tests, the Go lint, and the Go tests |
| 10 | todo | Add the Go jobs to CI: the `go mod tidy` check, the build matrix, `govulncheck`, CodeQL, dependency review, and Dependabot for `gomod` | [pipeline.md](pipeline.md) | All jobs pass |
| 11 | todo | Add `.goreleaser.yaml`, the attestations, the tap repo and its token, and set `release-please` to `go`. The formula publish stays off. | [pipeline.md](pipeline.md), [ADR 0004](../adr/0004-release-flow.md) | A release pull request builds signed files |
| 12 | todo | Build `run` (the runner, its fake, the tool checks, the clean stop on Ctrl+C) and `ui` (tables, `-o json`, prompts) | [architecture.md](architecture.md), [behaviour.md](behaviour.md) | Their tests pass, with the cases for no terminal and for JSON on stdout only |
| 13 | todo | Build `cloudkit doctor` on the tool checks | [commands.md](commands.md) | The `doctor` failure tests pass |

## Stage 3: AWS

| # | Status | Step | Read | Done when |
|---|---|---|---|---|
| 14 | todo | Build `sshrun`: read `ssh -G`, the reconnect loop, the cloud part, and the locks | [behaviour.md](behaviour.md), [architecture.md](architecture.md) | The failure tests for the reconnect loop, the locks, and cancellation pass |
| 15 | todo | Build `aws ec2 tunnel` and `aws ec2 sync` | [commands.md](commands.md), `test/test_ec2.sh` | They pass the 113 Bash cases and the new failure tests |
| 16 | todo | Build `aws ec2 ls`, `start`, `stop`, `restart`, `session`, and `port-forward` | [commands.md](commands.md) | They keep the Bash behaviour, and the lookup by name works |
| 17 | todo | Build the profiles reader, `shell-init`, and `aws session`, `switch`, `logout`, and `login` | [commands.md](commands.md), `session.sh` | Every profile type, the `source_profile` chains, the account table, the prompt, and the expiry warning work as in `session.sh` |
| 18 | todo | Build `aws ecs`: `use`, `exec`, `tasks`, `task`, `logs`, `stop`, `clusters`, `services`, and `describe` | [commands.md](commands.md) | The ECS Exec failure tests pass, and `logs` shows logs |

## Stage 4: GCP

| # | Status | Step | Read | Done when |
|---|---|---|---|---|
| 19 | todo | Build `gcp gce` `ls`, `ssh`, and `scp`, and `gcp mig` `list`, `describe`, `recreate`, and `restart`, for regional and zonal groups | [commands.md](commands.md) | They keep the Bash behaviour, find the zone, and `--wait` works |
| 20 | todo | Add `gcp session`, `switch`, and `logout` to `shell-init` | [commands.md](commands.md), `session.sh` | They work as in `session.sh`, with no `jq` |
| 21 | todo | Build `gcp gce port-forward`, `tunnel`, and `sync` through IAP | [commands.md](commands.md) | They work against a real instance |

## Stage 5: Switch to cloudkit

| # | Status | Step | Read | Done when |
|---|---|---|---|---|
| 22 | todo | Build `cloudkit completion` with live values | [commands.md](commands.md) | Tab completes instances, clusters, and services |
| 23 | todo | Write the README: install, the map from the Bash version, the breaking changes, and the guides for the SSH host entry on AWS and GCP | [commands.md](commands.md) | The README describes only what exists |
| 24 | todo | Tag the last Bash release, remove the Bash version and its tests, and turn on the formula publish | [decisions.md](decisions.md) | `brew install mohamed-rekiba/tap/cloudkit` works, and `make ci` runs only Go |

## Stage 6: New commands

| # | Status | Step | Read | Done when |
|---|---|---|---|---|
| 25 | todo | Build `aws whoami` and `aws region` | [commands.md](commands.md) | Their tests pass |
| 26 | todo | Build `ec2 port-forward --rds` | [commands.md](commands.md) | Its tests pass |
| 27 | todo | Build `ecs port-forward` | [commands.md](commands.md) | It works against a real task |
| 28 | todo | Build `gce start`, `stop`, and `restart` | [commands.md](commands.md) | Their tests pass |
| 29 | todo | Build `mig instances` and `mig resize` | [commands.md](commands.md) | Their tests pass |

## Facts to check in a step

Check each one in the docs of the system tool or the library before you write the code.

| Fact | Step |
|---|---|
| `exec.Cmd` has `Cancel` and `WaitDelay` in the Go version in `go.mod` | 12 |
| `huh` writes its prompts to stderr, or lets cloudkit choose the stream | 12 |
| The names and versions of the attestation actions | 11 |
| The formula name `cloudkit` is free | 11 |
| `goreleaser` can name the `session-manager-plugin` cask as a dependency | 11 |
| The expiry thresholds in `_warn_if_expiring_soon` in `session.sh` | 17 |
| The flags of `aws logs tail`, and the log stream name of the `awslogs` driver | 18 |
| `execute-command` accepts a `sh -c` command for the `bash` to `sh` fallback | 18 |
| The flags of `gcloud compute start-iap-tunnel`, the IAP firewall rule, and the IAP role | 21 |
| A reverse forward works through IAP | 21 |
| The SSM target format for a task container | 27 |
