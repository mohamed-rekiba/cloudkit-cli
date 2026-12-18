# Decisions

Each row is settled. A row marked with a decision record is costly to undo: change it only with a new record in `docs/adr/`.

## Product

| Topic | Decision | Record |
|---|---|---|
| Language | Go, one static binary named `cloudkit` | [0001](../adr/0001-go-binary-with-shell-functions.md) |
| Repo | `github.com/mohamed-rekiba/cloudkit-cli`, public. The Go code and the Bash version share it until step 24. | |
| Go module | `github.com/mohamed-rekiba/cloudkit-cli` | |
| Command tree | Cloud first: `cloudkit aws ...` and `cloudkit gcp ...` | [0003](../adr/0003-cloud-first-command-tree.md) |
| Sessions | The shell functions from `cloudkit shell-init` set variables and the prompt | [0001](../adr/0001-go-binary-with-shell-functions.md) |
| System tools | `aws`, `gcloud`, `ssh`, `rsync`, and `session-manager-plugin` stay. cloudkit runs them through the runner. | [0002](../adr/0002-keep-system-tools.md) |
| Tools that go | `jq`, `expect`, and `nc` (open question in [README.md](README.md)) | |
| AWS calls | The Go AWS SDK for read calls. The `aws` CLI for `sso login`, `ssm start-session`, `logs tail`, and the `ProxyCommand`. | [0002](../adr/0002-keep-system-tools.md) |
| GCP calls | The `gcloud` CLI | [0002](../adr/0002-keep-system-tools.md) |
| AWS profiles | A reader of our own for `~/.aws/config`: SSO, `[sso-session]`, access keys, `credential_process`, and `source_profile` chains. The SDK has no public function that lists profiles. | |
| File moves on EC2 | `ec2 sync` only. There is no `ec2 upload`. | [0005](../adr/0005-sync-replaces-upload.md) |
| File moves on GCE | `gce scp` stays (open question in [README.md](README.md)), and `gce sync` is added | |
| OS user for SSM | No `--user` flag. SSM Run As is set on the AWS side, with a Session Manager preference or the `SSMSessionRunAs` IAM tag. | |
| Config files | `$XDG_CONFIG_HOME/cloudkit`, else `~/.config/cloudkit` | |
| Platforms | Linux and macOS, on amd64 and arm64. No Windows. | |

## Release

| Topic | Decision | Record |
|---|---|---|
| Release flow | One workflow. `release-please` sets the version and writes the changelog. `goreleaser` builds and publishes the files. | [0004](../adr/0004-release-flow.md) |
| Signing | GitHub artifact attestations, plus checksums and an SBOM | [0004](../adr/0004-release-flow.md) |
| Homebrew | Tap repo `mohamed-rekiba/homebrew-tap`, formula `cloudkit`. Fall back to `cloudkit-cli` when the name is taken. | [0004](../adr/0004-release-flow.md) |
| License | MIT | |
| Repo settings | The user applies branch protection and the other settings from `docs/repo-settings.md`. No step changes them. | |
| Last Bash release | `release-please` tags it right before step 24 removes the Bash version. The README links to it. | |

## Dependencies

The user approved this list. Any other dependency needs a new yes.

| Dependency | Kind | Why |
|---|---|---|
| `spf13/cobra` | Go module | Commands, help, and shell completion |
| `aws/aws-sdk-go-v2` (`config`, `sts`, `ec2`, `ecs`, `rds`) | Go module | Typed AWS read calls, with the same config and SSO cache as the CLI |
| `charmbracelet/huh` | Go module | Lists and confirm prompts |
| `golangci-lint` | Tool | Lint |
| `goreleaser` | Tool | Build, archives, Homebrew formula |
| `googleapis/release-please-action` | GitHub Action | Version and changelog |
| `gitleaks`, CodeQL, `govulncheck`, dependency review | Tools | Security checks |

The standard library covers the rest: `testing` for tests and fakes, `text/tabwriter` for tables, `log/slog` for `--verbose`, and our own reader for `~/.aws/config`. There is no mock library, no table library, no INI library, and no config library.
