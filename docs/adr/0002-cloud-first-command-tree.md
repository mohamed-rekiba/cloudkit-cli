# 0002: A cloud-first command tree

## Status

accepted

## Decision

The command tree names the cloud first, then the service, then the job: `ck aws ec2 ls`, `ck aws ecs`, `ck gcp gce ssh`, and `ck gcp mig restart`. The session commands sit under their cloud: `ck aws session` and `ck gcp session`.

A command that `ck` does not have, such as `ck aws s3 ls`, runs the tool of that cloud with the arguments and the session of the terminal. This is the pass-through.

`ck sync` and `ck doctor` sit at the root, because they work across clouds.

## Why

- The tree matches the native tools, `aws ec2` and `gcloud compute`, so a user knows where to look.
- A service that `ck` adds, such as `aws rds`, has one clear place.
- Each name sits at one level. No name mixes levels, such as `aws_session` or `gce-ig`.
- `mig` is the name that GCP users use for a managed instance group.
- The pass-through needs the cloud as the first word, so `ck aws <anything>` has a clear meaning.

We weighed a flat tree, `ck ec2` and `ck gce`. It is shorter, but it mixes the services of two clouds at one level, and it gets harder to read with each service.

## Cost

- Commands are longer. `ck shell install --aliases` adds the short names `ec2`, `ecs`, `gce`, and `mig`.
- A cloud is a top-level command, so a plugin cloud takes a name that no command of `ck` uses. [0011](0011-a-registry-of-clouds-and-cloud-plugins.md) lists the reserved names.

## Where

- [../commands.md](../commands.md)
- `internal/cli/`, `internal/cli/awscmd/`, `internal/cli/gcpcmd/`, `internal/app/passthrough.go`
