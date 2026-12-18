# 0003: A cloud-first command tree

## Status

accepted

## Decision

The command tree names the cloud first, then the service: `cloudkit aws ec2`, `cloudkit aws ecs`, `cloudkit gcp gce`, and `cloudkit gcp mig`. The session commands sit under their cloud: `cloudkit aws session` and `cloudkit gcp session`.

## Why

- It matches the native CLIs, `aws ec2` and `gcloud compute`, so a user knows where to look.
- A new service, such as `aws rds`, has one clear place.
- It drops names that mix levels, such as `aws_session`, `gcloud_session`, and `gce-ig`.
- `mig` is the name that GCP users use for a managed instance group.

We weighed a flat tree, `cloudkit ec2` and `cloudkit gce`. It is shorter, but it mixes services of two clouds at one level, and it gets harder to read with each new service.

## Cost

- Commands are longer. `cloudkit shell-init` prints optional short aliases, such as `ec2` for `cloudkit aws ec2`.
- Every command of the Bash version changes its name. The README maps each one.

## Where

- [`../spec/commands.md`](../spec/commands.md)
- `internal/cli/`, `internal/shellinit/`
