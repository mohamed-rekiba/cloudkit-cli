# 0011: Clouds come from one registry, and a plugin can add a cloud

## Status

accepted

## Decision

`Clouds()` in `internal/cli/clouds.go` is the one list of clouds. It holds the clouds that `ck` builds in, and one plugin cloud for each entry of `plugins.json`. The root, `ck doctor`, and `ck sync` loop over that list and never name a cloud.

A built-in cloud is two packages, `internal/cloud/<name>` for the calls and `internal/cli/<name>cmd` for the commands and the cloud part, plus one line in `Clouds()`. It must pass `jobtest.RunCloud`.

A plugin is a separate program that adds a cloud over gRPC, with `hashicorp/go-plugin`. The plugin serves only the cloud part. `ck` keeps the pick lists, the progress, the JSON, and the help, so a plugin cloud follows the same command rules as a built-in one. `ck` runs the program only while its SHA-256 matches the sum that `ck plugin add` saved, and the calls use mutual TLS.

`ck` keeps no session for a plugin cloud. The session file of a terminal has no entry for it, and no command of a plugin cloud stops with "No session". `Cloud.PassThrough` returns only the name of the cloud and the hint `ck doctor`, and `ck <name> <command>` runs only the commands that the builder makes.

## Why

- More clouds are likely. With one list and one contract test, a cloud gets every shared job with no change in the shared packages.
- Terraform, Vault, Packer, and Nomad load their plugins with `hashicorp/go-plugin`, and it works on Windows. `ck` copies that model and does not build its own.
- We weighed Go's `plugin` package, and separate programs on `PATH` like gh extensions. Go's `plugin` package does not work on Windows, and it needs the same Go version and modules as `ck`. A program on `PATH` must build its own sessions, pick lists, and progress, which breaks the one set of command rules.
- No plugin needs a session yet: the fake cloud in the tests reads its target from its own environment. A session needs a place for each field of a cloud (the profile, the region, the account) and a way to load it into the shell, and the protocol has none of that. A guess at the shape would put a field in the protocol that a real plugin may not use. A session can come later as a compatible change: in proto3, a new optional field or a new call does not break an older plugin.
- A plugin runs with the rights of the user, so the SHA-256 check makes the user trust one file on purpose, and shows a change of that file.

## Cost

- The interfaces of a cloud part use plain data only, so that gRPC can carry them. A cloud part returns a list of flag descriptions, and does not take a cobra flag set.
- The plugin adds `hashicorp/go-plugin`, gRPC, and protobuf, a versioned protocol file, a plugins folder, and a trust check before `ck` runs a program.
- A plugin program is built from packages under `internal/`, so it is built in this module or a fork of it.
- A change that an older plugin cannot read raises the protocol version, and the older plugin does not load.
- The names of the commands of `ck` are reserved, so a plugin cannot take them.
- A plugin cloud cannot use the session commands of `ck`. A plugin that needs a target reads it from its own environment or its own files, or takes a flag, and returns its own error when the target is missing. When a plugin needs a session, we must add the field or the call, and change the doctor and the shell file to read it.

## Where

- [../architecture.md](../architecture.md), "The registry of clouds"
- [../plugins.md](../plugins.md)
- `internal/cli/clouds.go`, `internal/job/`, `internal/job/jobtest/`, `internal/plugin/`, `internal/plugin/cloud.go` (`PassThrough`)
