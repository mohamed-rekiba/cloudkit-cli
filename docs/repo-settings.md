# Repo settings

The owner of `mohamed-rekiba/cloudkit-cli` sets these GitHub settings by hand, or with the `gh` commands at the end. No workflow changes them.

The workflows depend on the settings. Squash merge makes the title of each pull request one commit subject, which `release-please` reads. The required checks keep a red change out of `main`. [release.md](release.md) describes the workflows.

## General

Squash merge is the only merge method. The commit title is the title of the pull request, and the commit message is its body.

| Setting | Value |
|---|---|
| Allow squash merging | On. Title: the pull request title. Message: the pull request body. |
| Allow merge commits | Off |
| Allow rebase merging | Off |
| Automatically delete head branches | On |
| Always suggest updating pull request branches | On |

## The rule for `main`

A ruleset on the default branch sends every change through a pull request with green checks. The pull request needs 0 approvals, because the owner cannot approve a pull request of their own.

| Rule | Value |
|---|---|
| Require a pull request before merging | On, with 0 approvals |
| Allowed merge methods | Squash only |
| Dismiss stale approvals when new commits are pushed | On |
| Review threads must be resolved before merging | On |
| Require code owner review | Off. `.github/CODEOWNERS` names the owner, who cannot approve their own pull request. |
| Require status checks to pass | On, with "Require branches to be up to date" |
| Require linear history | On |
| Block force pushes | On |
| Restrict deletions | On |
| Bypass list | Empty |

The required status checks. Each name is the `name:` of a job, as GitHub shows it:

| Check | Workflow | Runs on |
|---|---|---|
| `make ci` | `ci.yml` | Every pull request |
| `Pull request title` | `ci.yml` | A pull request only |
| `go test (windows)` | `ci.yml` | Every pull request |
| `build (linux, amd64)` | `ci.yml` | Every pull request |
| `build (linux, arm64)` | `ci.yml` | Every pull request |
| `build (darwin, amd64)` | `ci.yml` | Every pull request |
| `build (darwin, arm64)` | `ci.yml` | Every pull request |
| `build (windows, amd64)` | `ci.yml` | Every pull request |
| `build (windows, arm64)` | `ci.yml` | Every pull request |
| `gitleaks` | `security.yml` | Every pull request |
| `govulncheck` | `security.yml` | Every pull request |
| `CodeQL` | `security.yml` | Every pull request |
| `dependency review` | `security.yml` | A pull request only |

A wrong name blocks every merge, because GitHub waits for a check that never runs. When a job gets a new `name:`, change the ruleset in the same pull request. `gh pr checks <number>` shows the names of the checks that ran on a pull request.

## Actions

The token of a workflow can only read by default. Each job asks for the write permissions that it needs.

| Setting | Value |
|---|---|
| Workflow permissions | Read repository contents and packages permissions |
| Allow GitHub Actions to create and approve pull requests | On. `release-please` opens the release pull request. |
| Require actions to be pinned to a full-length commit SHA | On. Every workflow pins its actions this way. |

## Pages

GitHub Pages serves the Cloud Kit site and the install scripts. `pages.yml` builds the site in `site/` with Zensical, puts `scripts/install.sh` and `scripts/install.ps1` at the root of the site, and deploys it on each push to `main` that changes them. [release.md](release.md) describes the build.

| Setting | Value |
|---|---|
| Source | GitHub Actions |
| Environment `github-pages` | Deploys only from `main` |

## Security

| Setting | Value |
|---|---|
| Private vulnerability reporting | On. [SECURITY.md](../SECURITY.md) points to it. |
| Dependabot alerts | On |
| Dependabot security updates | On |
| Secret scanning | On |
| Push protection | On |
| Code scanning | The CodeQL job in `security.yml`. The default setup is off, because two CodeQL setups conflict. |

## Secrets

The repo stores no secret for the release. These names appear in the workflows, and none of them is a secret that the owner sets:

| Name | Where it comes from |
|---|---|
| `GITHUB_TOKEN` | GitHub makes it for each run. The `release-please` job, the `goreleaser` job, and `gitleaks` use it. |
| `HOMEBREW_TAP_TOKEN` | The `goreleaser` job gets it from Octo STS in the same run, and it lasts at most one hour. |

## The Homebrew tap

The tap `mohamed-rekiba/homebrew-tap` is public. The [Octo STS GitHub App](https://github.com/apps/octo-sts) is installed on it, and on no other repo. The tap holds the trust policy `.github/chainguard/cloudkit-release.sts.yaml`. The policy gives write access to the tap only to `release.yml`, on `main` of this repo:

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/octo-sts/app/refs/heads/main/pkg/octosts/octosts.TrustPolicy.json
issuer: https://token.actions.githubusercontent.com
subject: repo:mohamed-rekiba/cloudkit-cli:ref:refs/heads/main
claim_pattern:
  job_workflow_ref: mohamed-rekiba/cloudkit-cli/\.github/workflows/release\.yml@refs/heads/main
permissions:
  contents: write
```

These facts must stay true, or the release job gets no token:

- The repo is named `mohamed-rekiba/cloudkit-cli`, the release workflow is `.github/workflows/release.yml`, and it runs on `main`. A new name for any of them needs the same change in the policy.
- The `subject` uses the name-only form, because this repo does not use immutable subject claims. To turn them on, open `https://github.com/mohamed-rekiba/cloudkit-cli/settings/actions/oidc-configuration`, select **Use immutable subject claim**, and change `subject` to the **Default subject claim prefix** on that page, followed by `:ref:refs/heads/main`.

## Apply the settings with gh

Each command sets one section. Run them as the owner. The endpoints are from the [GitHub REST API](https://docs.github.com/rest).

```sh
R=mohamed-rekiba/cloudkit-cli
```

General:

```sh
gh api -X PATCH "repos/$R" \
  -F allow_squash_merge=true -F allow_merge_commit=false -F allow_rebase_merge=false \
  -f squash_merge_commit_title=PR_TITLE -f squash_merge_commit_message=PR_BODY \
  -F delete_branch_on_merge=true -F allow_update_branch=true
```

The rule for `main`. This creates the ruleset. When one exists, find its ID with `gh api "repos/$R/rulesets"`, and send the same JSON with `gh api -X PUT "repos/$R/rulesets/<id>" --input -`:

```sh
gh api -X POST "repos/$R/rulesets" --input - <<'EOF'
{
  "name": "main",
  "target": "branch",
  "enforcement": "active",
  "bypass_actors": [],
  "conditions": { "ref_name": { "include": ["~DEFAULT_BRANCH"], "exclude": [] } },
  "rules": [
    { "type": "deletion" },
    { "type": "non_fast_forward" },
    { "type": "required_linear_history" },
    {
      "type": "pull_request",
      "parameters": {
        "required_approving_review_count": 0,
        "dismiss_stale_reviews_on_push": true,
        "require_code_owner_review": false,
        "require_last_push_approval": false,
        "required_review_thread_resolution": true,
        "allowed_merge_methods": ["squash"]
      }
    },
    {
      "type": "required_status_checks",
      "parameters": {
        "strict_required_status_checks_policy": true,
        "required_status_checks": [
          { "context": "make ci" },
          { "context": "Pull request title" },
          { "context": "go test (windows)" },
          { "context": "build (linux, amd64)" },
          { "context": "build (linux, arm64)" },
          { "context": "build (darwin, amd64)" },
          { "context": "build (darwin, arm64)" },
          { "context": "build (windows, amd64)" },
          { "context": "build (windows, arm64)" },
          { "context": "gitleaks" },
          { "context": "govulncheck" },
          { "context": "CodeQL" },
          { "context": "dependency review" }
        ]
      }
    }
  ]
}
EOF
```

Actions:

```sh
gh api -X PUT "repos/$R/actions/permissions/workflow" \
  -f default_workflow_permissions=read -F can_approve_pull_request_reviews=true
gh api -X PUT "repos/$R/actions/permissions" \
  -F enabled=true -f allowed_actions=all -F sha_pinning_required=true
```

Pages. The deploy of `pages.yml` makes the `github-pages` environment, so run these after the first deploy:

```sh
gh api -X PUT "repos/$R/pages" -f build_type=workflow
gh api -X PUT "repos/$R/environments/github-pages" --input - <<'EOF'
{ "deployment_branch_policy": { "protected_branches": false, "custom_branch_policies": true } }
EOF
gh api -X POST "repos/$R/environments/github-pages/deployment-branch-policies" \
  -f name=main -f type=branch
```

Security:

```sh
gh api -X PUT "repos/$R/private-vulnerability-reporting"
gh api -X PUT "repos/$R/vulnerability-alerts"
gh api -X PUT "repos/$R/automated-security-fixes"
gh api -X PATCH "repos/$R" --input - <<'EOF'
{ "security_and_analysis": {
    "secret_scanning": { "status": "enabled" },
    "secret_scanning_push_protection": { "status": "enabled" } } }
EOF
gh api -X PATCH "repos/$R/code-scanning/default-setup" -f state=not-configured
```

Check the result. These commands only read:

```sh
gh api "repos/$R" --jq '{allow_squash_merge, allow_merge_commit, allow_rebase_merge,
  squash_merge_commit_title, squash_merge_commit_message, delete_branch_on_merge,
  allow_update_branch, security_and_analysis}'
gh api "repos/$R/rulesets" --jq '.[] | {id, name, enforcement}'
gh api "repos/$R/rules/branches/main" --jq '.[].type'
gh api "repos/$R/actions/permissions/workflow"
gh api "repos/$R/actions/permissions"
gh api "repos/$R/pages" --jq '{build_type, html_url}'
gh api "repos/$R/environments/github-pages/deployment-branch-policies" --jq '.branch_policies[].name'
gh api "repos/$R/private-vulnerability-reporting"
gh api -i "repos/$R/vulnerability-alerts" | head -1    # 204 means on
gh api "repos/$R/automated-security-fixes"
gh api "repos/$R/code-scanning/default-setup" --jq .state
```
