# 0004: One release flow with release-please and goreleaser

## Status

accepted

## Decision

One workflow makes each release. `release-please` sets the version and writes the changelog from the commit subjects. A second job in the same workflow runs `goreleaser`, which builds the archives, the checksums, and the SBOM, and updates the Homebrew cask in `mohamed-rekiba/homebrew-tap`. The workflow adds GitHub artifact attestations for the archives and the checksums.

The `goreleaser` job gets its token for the tap from Octo STS, so the repo stores no release secret.

## Why

- The repo uses Conventional Commits, which `release-please` reads.
- `goreleaser` builds Go binaries for many platforms and writes the Homebrew cask.
- A release made with the default `GITHUB_TOKEN` starts no other workflow. A second job in the same workflow avoids a personal token or a GitHub App of our own.
- Octo STS trades the OIDC token of the job for a GitHub token that ends within an hour. A trust policy in the tap names the one workflow that may get it. A personal token lasts for months, and a leak gives write access to the tap until someone revokes it.
- GitHub artifact attestations need no key, and a user checks them with `gh attestation verify`.

We weighed `goreleaser` alone with tags made by hand, which loses the version from the commits, and `cosign` signatures, which add a tool for the same need. For the tap token we weighed a fine-grained personal token, which is a secret to store and to rotate, and a GitHub App of our own, which is a private key to store.

## Cost

- A release depends on the hosted Octo STS service. When it is down, the release job fails, and a rerun of the job publishes the files.
- The Octo STS GitHub App must be installed on the tap repo, and the tap holds the trust policy. A change to the name of the repo, the workflow, or the branch needs a change to the policy.
- The owner merges with a squash merge, because the title of a pull request becomes the commit subject that `release-please` reads.

## Where

- [../release.md](../release.md), [../repo-settings.md](../repo-settings.md)
- `.github/workflows/release.yml`, `.github/release-please-config.json`, `.github/release-please-manifest.json`, `.goreleaser.yaml`
