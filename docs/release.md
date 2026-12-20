# Checks and releases

GitHub Actions runs every check through `make`, so a developer and CI run the same commands. A merge into `main` can start a release. This page describes both. [adr/0004](adr/0004-release-flow.md) gives the reasons for the release flow.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="diagrams/release-flow-dark.svg">
  <img alt="A pull request merges into main. release-please keeps a release pull request open. The owner merges it, and a tag and a GitHub release appear. goreleaser builds and uploads the files and updates the Homebrew cask, and the workflow attests the files. Users install with Homebrew, an install script, or ck update." src="diagrams/release-flow.svg">
</picture>

- [The make targets](#the-make-targets)
- [The workflows](#the-workflows)
- [The security checks](#the-security-checks)
- [A release](#a-release)
- [The install scripts](#the-install-scripts)
- [Update ck](#update-ck)

## The make targets

| Target | What it runs |
|---|---|
| `make lint` | `golangci-lint run ./...`, and `shellcheck -x` on the install script, the commit subject check, and the shell tests |
| `make test` | `go test -race -cover ./...`, the shell tests in `test/`, and `test/test_install.ps1` when `pwsh` is installed |
| `make build` | A static build of `ck` in `bin/ck`, with the version, the commit, and the date set in the binary |
| `make tidy-check` | `go mod tidy`, then a failure if `go.mod` or `go.sum` changed |
| `make proto-check` | `buf lint` and `buf generate` of the plugin protocol, then a failure if `internal/plugin/cloudv1` changed |
| `make ci` | All of the above |
| `make docs` | Builds the site of Cloud Kit into `site/_site`. It needs `uv`. `make docs-serve` previews it at `http://localhost:8000/cloudkit-cli/`. |

The tests need no cloud credentials and no network. `make proto` writes the generated Go code of the plugin protocol. `buf` runs through `go run` at a fixed version, so a machine needs no global install of it.

## The workflows

| Workflow | Starts on | Jobs |
|---|---|---|
| `ci.yml` | A pull request to `main`, a push to `main` | `make lint`, `make test`, and `make build tidy-check proto-check` in parallel, and `make ci`, which passes when the three pass; a check of the pull request title; the Go tests and `test/test_install.ps1` on Windows; a build for each of Linux, macOS, and Windows on amd64 and arm64 |
| `security.yml` | A pull request to `main`, a push to `main`, each Monday at 04:17 UTC, a run by hand | `gitleaks`, `govulncheck`, CodeQL for Go, and a dependency review of a pull request |
| `release.yml` | A push to `main` | `release-please`, then `goreleaser` when a release was made |
| `pages.yml` | A push to `main` that changes `scripts/install.sh`, `scripts/install.ps1`, `site/`, or the workflow itself, and a run by hand | The deploy of the Cloud Kit site (built with Zensical from `site/`) and the install scripts to GitHub Pages |

Notes on the jobs:

- Each Go job calls `.github/actions/setup-go`. It installs the Go of `go.mod`, and restores one cache of the modules and the build for each kind of job: `lint`, `test`, `checks`, `test-windows`, each build target, `govulncheck`, and `codeql`. The key holds the Go version, the hash of `go.sum`, and the hash of the Go files, the protocol files, and the `Makefile`. A change of code saves a new cache, and the next run starts from the newest one. A pull request reads the caches of `main`. GitHub keeps 10 GB of caches for each repository, and removes the oldest first.
- The `goreleaser` job uses no cache, so a cache that an older run wrote cannot reach a published binary.
- `make ci` is the required check, so the three jobs can change and the branch rules stay the same.
- The Windows job runs `go test ./...` with no race detector, which needs cgo. It runs `test/test_install.ps1` in PowerShell 7 and in Windows PowerShell 5.1, because users have both. The shell tests need `sh`, so they stay on the Linux job.
- The title check runs `scripts/check-commit-subject.sh` on the title of the pull request, and runs again when the title changes. The title is the commit subject, and `release-please` reads it.
- The build matrix cross-builds all six targets on Linux, because `CGO_ENABLED=0`.
- `.pre-commit-config.yaml` runs `shellcheck`, `gofmt`, `golangci-lint`, `gitleaks`, and the commit subject check on your machine before a commit.
- Dependabot opens one pull request each week for the pinned actions, one for the Go modules, and one for the packages of the site.

Rules that every workflow follows:

- `permissions` gives each job the least it needs. The default is `contents: read`.
- Each action is pinned to a full commit SHA, with the version in a comment. Dependabot updates the pins.
- `concurrency` stops an older run of the same pull request. The release and Pages workflows never cancel a run half way.
- Each job has `timeout-minutes`.
- Checkout uses `persist-credentials: false` in a job that does not push.
- No workflow uses `pull_request_target`.
- A pull request title goes through an environment variable, never into the text of a script.

## The security checks

| Check | What it finds |
|---|---|
| `gitleaks` | A secret in the full git history |
| `govulncheck` | A known vulnerability that the Go code calls, in the code or in a module |
| CodeQL | A bug of a kind that CodeQL knows, in the Go code. The results go to code scanning. |
| Dependency review | A new or changed dependency in a pull request that has a known problem of moderate severity or worse |

The lint also runs `gosec`. [CONTRIBUTING.md](../CONTRIBUTING.md) lists the lint rules. [SECURITY.md](../SECURITY.md) says how to report a problem.

## A release

A release takes these steps:

1. A pull request merges into `main` with a squash merge. Its title becomes the commit subject.
2. `release-please` reads the commit subjects since the last release. It keeps one release pull request open, with the next version and the new entries of `CHANGELOG.md`.
3. The owner merges the release pull request. The merge makes the tag and the GitHub release.
4. In the same workflow, a second job runs `goreleaser` when `release-please` reports a new release. A release made with the default `GITHUB_TOKEN` starts no other workflow, so `goreleaser` runs in this one.
5. `goreleaser` builds the files, uploads them, and updates the Homebrew cask.
6. The workflow attests each archive and the checksums file.

### release-please

`.github/release-please-config.json` sets `release-type` to `go`, the package name to `cloudkit`, and tags with no component name, such as `v1.2.0`. While the major version is 0, a breaking change raises the minor version (`bump-minor-pre-major`). `.github/release-please-manifest.json` holds the last released version. `release-please` changes it in the release pull request.

The commit type sets the bump: `feat` raises the minor version, `fix` raises the patch version, and a `!` after the area marks a breaking change. [CONTRIBUTING.md](../CONTRIBUTING.md) has the format of a subject.

### goreleaser

`.goreleaser.yaml` makes these files:

- A `tar.gz` archive for Linux and macOS, on amd64 and arm64: `cloudkit_<version>_<os>_<arch>.tar.gz`. It holds `ck`, `LICENSE`, and `README.md`.
- A `zip` archive for Windows on amd64 and arm64, with `ck.exe`. Windows has its own build and archive, so the Homebrew cask can name the archives of Linux and macOS only.
- `checksums.txt`, with the SHA-256 of each archive.
- An SBOM (a list of the parts that went into the build) for each archive, written by `syft`.

The binary is the same for each target: static, built with `-trimpath`, and with the version, the commit, and the date in `ldflags`. The file time is the time of the commit, so a rebuild gives the same file.

`release-please` writes the release notes, so `goreleaser` keeps the existing release (`mode: keep-existing`) and writes no changelog.

### Attestations

The workflow signs a GitHub artifact attestation for each archive and for `checksums.txt`. An attestation proves that the workflow built the file from this repo. It needs no key of ours. To check a file:

```sh
gh attestation verify <file> --repo mohamed-rekiba/cloudkit-cli
```

Then compare the checksum of the file with `checksums.txt` of the release.

### The Homebrew cask

A cask is a Homebrew recipe for a program that is already built. `goreleaser` writes the cask `cloudkit` and pushes it to `mohamed-rekiba/homebrew-tap`. The cask names the archives of Linux and macOS only. It does these things:

- It depends on the cask `session-manager-plugin`.
- On macOS, it removes the quarantine mark from `ck`, because Apple has not signed the binary. It does this before any other step, because the next step runs `ck`.
- It installs the completion of `ck` for bash, zsh, and fish, from `ck completion`.
- It tells the user to run `ck shell install`, because a cask cannot edit a startup file.

Install it with:

```sh
brew install --cask mohamed-rekiba/tap/cloudkit
```

### The token for the tap

The release job needs the right to write to the tap. The repo stores no secret for it. The job asks Octo STS for a token:

1. The job proves who it is with its OIDC token. That is why it has `id-token: write`.
2. Octo STS checks the token against the trust policy that the tap holds, `.github/chainguard/cloudkit-release.sts.yaml`. The policy names this repo, the `main` branch, and `release.yml`.
3. Octo STS returns a GitHub token for the tap. It lasts at most one hour.
4. `goreleaser` gets the token as `HOMEBREW_TAP_TOKEN`.

When the Octo STS service is down, the release job fails. Run the job again after the service is back. [repo-settings.md](repo-settings.md#the-homebrew-tap) has the policy and the steps to set it up.

## The install scripts

GitHub Pages serves two scripts, and they always install the latest release. A release needs no new deploy. `pages.yml` builds the site in `site/` with Zensical, adds the two scripts at the root of the output, and publishes both.

```sh
curl -fsSL https://mohamed-rekiba.github.io/cloudkit-cli/install.sh | sh
```

```powershell
irm https://mohamed-rekiba.github.io/cloudkit-cli/install.ps1 | iex
```

Both scripts take these steps:

1. They find the latest release from the redirect of `releases/latest`. This needs no GitHub API call and no token. `CK_VERSION` picks another release.
2. They fetch the archive for the system and the CPU, and `checksums.txt`.
3. They check the archive against the checksums file. On a mismatch they install nothing.
4. They put `ck` in place in one step, so a running `ck` is never half written.
5. They offer to run `ck shell install --yes`, and say to run `ck doctor`.

| | `scripts/install.sh` | `scripts/install.ps1` |
|---|---|---|
| System | Linux and macOS, in `sh` | Windows, in Windows PowerShell 5.1 and PowerShell 7 |
| Folder | `~/.local/bin` | `%LOCALAPPDATA%\Programs\cloudkit\bin` |
| Settings | `CK_VERSION`, `CK_INSTALL_DIR`, `CK_NO_MODIFY_RC` | `CK_VERSION`, `CK_INSTALL_DIR`, `CK_NO_MODIFY_PATH`, `CK_NO_MODIFY_RC` |
| Path | It says what to add to `PATH`. | It adds the folder to the `PATH` of the user, never of the machine. |
| Running `ck` | It moves the new file over the old one. | It renames a running `ck.exe` to `ck.exe.old`. |

`install.sh` asks "Load ck in your shell? [Y/n]" at the end. It reads the answer from `/dev/tty`, so the question works with `curl | sh`. With no terminal, it prints the command to run. `--no-modify-rc` (for example `sh -s -- --no-modify-rc`) or `CK_NO_MODIFY_RC=1` skips the question. The PowerShell script never calls `exit` when a person pipes it to `iex`, because that would close the shell of the person.

`test/test_install.sh` and `test/test_install.ps1` run the scripts against fake releases, with no network. `CK_BASE_URL`, `CK_TTY`, `CK_OS`, and `CK_ARCH` exist for these tests.

## Update ck

```sh
ck update
ck update --check
ck update --version 1.2.3
```

`ck update` does the work of the install script from inside `ck`, with the same release logic: the redirect of `releases/latest`, the archive for the system, and the check against `checksums.txt`. It writes the new binary to a temp file in the folder of the running binary, then renames it over the old one. A failed update leaves the old binary. `--check` says only whether a newer release exists. `--version` installs one release, which can be an older one.

When Homebrew installed `ck`, the command prints `brew upgrade --cask cloudkit` and changes nothing.

When the shell file is installed, `ck update` runs the new binary to write the shell file again. A failure of that step is a warning, because the update itself worked.

On Windows, a running file cannot be deleted, and an older `ck` can still run from the `ck.exe.old` of an earlier update, for example a tunnel. The update first removes each earlier `ck.exe.old` and `ck.exe.old.<number>` file that it can. It renames one that stays to `ck.exe.old.<unix nanoseconds>`, so the name `ck.exe.old` is free. The next update removes the files that no longer run.

`ck` also prints a one-line notice when a newer release exists: see [behaviour.md](behaviour.md#the-update-notice).

## What a release needs

The repo settings in [repo-settings.md](repo-settings.md): squash merge, the rule for `main`, the permissions of Actions, Pages, and the tap with its trust policy. Without the trust policy, the `goreleaser` job gets no token, and the cask does not update.
