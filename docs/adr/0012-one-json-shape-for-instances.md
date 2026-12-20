# 0012: Every cloud prints instances in one JSON shape

## Status

accepted

## Decision

`ls -o json` of every cloud prints the same keys for an instance:

```json
[{"cloud":"aws","name":"my-instance","id":"i-0123456789abcdef0","state":"running",
  "type":"t3.micro","private_ip":"10.0.1.5","public_ip":"203.0.113.7",
  "zone":"us-east-1a","created":"2026-01-05T10:00:00Z","labels":{"env":"dev"}}]
```

- `state` uses the same five words on every cloud: `pending`, `running`, `stopping`, `stopped`, and `terminated`. Each cloud part maps its own words to them. On GCE, `TERMINATED` is a stopped instance, so it maps to `stopped`. `terminated` means a deleted instance on every cloud.
- `created` is the launch time on EC2 and the creation time on GCE.
- `labels` holds the tags on EC2 and the labels on GCE. An instance with none prints `{}`.
- `cloud` names the cloud, so a list from more than one cloud stays clear.

`job.Instance` is the one Go type for it. It holds plain data, so a plugin sends it over gRPC.

## Why

- One script can read the instances of every cloud, and `ck sync` and other commands that cross clouds can use one type.
- A cloud gets the shape from the builder, with no JSON code of its own.
- A pick list and the checks of the state read one set of words.

## Cost

- The state words of a cloud do not show in the JSON. A user who needs them runs the tool of the cloud.
- A key that only one cloud has needs a decision before it goes into the shape.

## Where

- [../commands.md](../commands.md), [../behaviour.md](../behaviour.md)
- `internal/job/instance.go`, `internal/cli/awscmd/ec2cloud.go`, `internal/cli/gcpcmd/gcepart.go`
