# Pipeline

GitHub Actions runs every check through `make`, so a developer and CI run the same commands.

## Make targets

| Target | What it runs |
|---|---|
| `make lint` | `golangci-lint`, and Shellcheck while the Bash version exists |
| `make test` | `go test -race -cover ./...`, and the Bash tests while the Bash version exists |
| `make build` | A static build of `cloudkit` |
| `make ci` | `lint`, `test`, `build`, and a check that `go mod tidy` leaves no diff |

## Workflows

| Workflow | Trigger | Jobs |
|---|---|---|
| `ci.yml` | Pull request, push to `main` | `make ci`, and a build matrix for Linux and macOS on amd64 and arm64. A check that the pull request title follows Conventional Commits. |
| `security.yml` | Pull request, and once a week | `gitleaks`, `govulncheck`, CodeQL for Go, and dependency review |
| `release.yml` | Push to `main` | `release-please`, then `goreleaser` in a second job when a release is made |

`dependabot.yml` updates `github-actions` and `gomod` once a week.

### Rules for every workflow

- `permissions` gives each job the least it needs. The default is `contents: read`.
- Each action is pinned by commit SHA. Dependabot updates the pins.
- `concurrency` cancels an older run of the same pull request.
- Each job has `timeout-minutes`.
- Checkout uses `persist-credentials: false` when the job does not push.
- No workflow uses `pull_request_target`.

## Lint

`.golangci.yml` turns on `errcheck`, `govet`, `staticcheck`, `revive`, `gosec`, and `nolintlint`. `nolintlint` has `require-explanation`, so each `//nolint` carries its reason on the same line.

## Release flow

1. A pull request merges into `main` with squash merge. Its title becomes the commit subject.
2. `release-please` reads the commit subjects. It keeps a release pull request open, with the next version and the `CHANGELOG.md` entries.
3. A merge of the release pull request makes the tag and the GitHub release.
4. In the same workflow, a second job runs `goreleaser` when `release-please` reports a new release. A release made with the default `GITHUB_TOKEN` does not start other workflows, so `goreleaser` must run in this one.
5. `goreleaser` builds the archives, the checksums, and the SBOM, adds the attestations, and updates the Homebrew formula.

`release-please` uses `release-type: simple` while the repo holds only the Bash version. Step 11 changes it to `go` in the same config file.

### Homebrew

The formula `cloudkit` lives in `mohamed-rekiba/homebrew-tap`. `goreleaser` writes to it with a fine-grained token that can write to that one repo, stored as a repo secret. The formula publish stays off until step 24.

### Verify a release file

A user checks a file with `gh attestation verify <file> --repo mohamed-rekiba/cloudkit-cli`, and its checksum with the checksums file of the release.

## Repo files

| File | What it holds |
|---|---|
| `LICENSE` | MIT |
| `CODEOWNERS` | The owners of the repo |
| `SECURITY.md` | How to report a security problem |
| `CONTRIBUTING.md` | The project rules for contributors: the standards and the writing rules. A contributor does not have the owner's `~/.claude` files, so this file holds the rules in full. |
| `.github/PULL_REQUEST_TEMPLATE.md`, `.github/ISSUE_TEMPLATE/` | The templates |
| `.pre-commit-config.yaml` | Shellcheck, `gofmt`, `golangci-lint`, `gitleaks`, and the commit subject check |
| `docs/repo-settings.md` | The settings the owner applies by hand: branch protection on `main`, the required checks, squash merge only, linear history, no force push, and code owner review |
| `.editorconfig` | The editor settings. It exists today. |
