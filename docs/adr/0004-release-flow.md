# 0004: One release flow with release-please and goreleaser

## Status

accepted

## Decision

One workflow makes each release. `release-please` sets the version and writes the changelog from the commit subjects. A second job in the same workflow runs `goreleaser`, which builds the archives, the checksums, and the SBOM, adds GitHub artifact attestations, and updates the Homebrew formula in `mohamed-rekiba/homebrew-tap`.

## Why

- The repo uses Conventional Commits, which `release-please` reads.
- `goreleaser` builds Go binaries for many platforms and writes the Homebrew formula.
- A release made with the default `GITHUB_TOKEN` does not start other workflows. A second job in the same workflow avoids a personal token or a GitHub App.
- GitHub artifact attestations need no key, are free for a public repo, and a user checks them with `gh attestation verify`.

We weighed `goreleaser` alone with tags made by hand, which loses the version from the commits, and `cosign` signatures, which add a tool for the same need.

## Cost

- The tap needs a fine-grained token that can write to it. That token is the one release secret.
- Squash merge is required, because the title of each pull request becomes the commit subject that `release-please` reads.
- The release config changes once, from `release-type: simple` to `go`, at step 11.

## Where

- [`../spec/pipeline.md`](../spec/pipeline.md)
- `.github/workflows/release.yml`, `release-please-config.json`, `.release-please-manifest.json`, `.goreleaser.yaml`
