# Architecture

cloudkit is one Go binary in eight packages. A package splits only when its code is too big to read in one place.

## Packages

```
cmd/cloudkit/main.go     makes the context and the root command, and is the only caller of os.Exit
internal/cli/            the cobra commands: parse the flags, call the packages below, print
internal/run/            the runner and its fake, and the tool checks
internal/ui/             tables, -o json, colours, the list and confirm prompts
internal/sshrun/         reads ssh -G, and runs tunnel and sync in the reconnect loop with a lock
internal/aws/            AWS SDK calls, the profiles reader, ec2, ecs, and session logic
internal/gcp/            gcloud calls, gce, mig, and session logic
internal/shellinit/      the shell functions, the prompt, and the aliases
```

`internal/aws` and `internal/gcp` hold one file for each service, for example `ec2.go`, `ecs.go`, and `profiles.go`.

## How a command runs

1. `main` makes the context and calls `newRootCmd(deps)`. `deps` holds the runner, stdout, stderr, stdin, and the clock.
2. A command in `cli` reads its flags, runs its tool checks, and builds the target.
3. The command calls `aws`, `gcp`, or `sshrun`, which call the SDK or the runner.
4. The command prints with `ui`.

## Interfaces

There are two shared interfaces:

| Interface | Package | Implementations |
|---|---|---|
| Runner | `run` | The real one over `os/exec`, and a fake for tests |
| Cloud part | `sshrun` | One in `aws`, one in `gcp` |

The cloud part has three methods: check the host, check the credentials, and look up the IP.

| Method | AWS | GCP |
|---|---|---|
| Check the host | `HostName` is an instance ID, `i-...` or `mi-...` | `HostName` is an instance name |
| Check the credentials | SDK `sts`, and `aws sso login` when SSO expired | `gcloud auth print-access-token`, and `gcloud auth login` when needed |
| Look up the IP | SDK `ec2 describe-instances` | `gcloud compute instances describe` |

The `ProxyCommand` gives the target: `--profile` and `--region` for AWS, and `--project` and `--zone` for GCP.

Each AWS SDK client is behind a small interface. The interface lives in `aws`, the package that calls it, and lists only the calls that package makes.

## Design rules

- **No global state.** No package-level command variables and no `init()`. `newRootCmd(deps)` builds the tree. A test builds its own tree with fakes.
- **Accept interfaces, return structs.** Interfaces are small, and live where they are used.
- **Plain struct fields carry the dependencies.** No framework for it.
- **Names are short and lower case.** No stutter: `aws.Target`, not `target.AWSTarget`. No `util` or `common` package.
- **One process starter.** Only `run` starts a process.
- **One prompt owner.** Only `ui` reads from the terminal.

cloudkit does not use factories, builders, functional options, plugins, an event bus, or generics where a plain type works.

## Build

- `CGO_ENABLED=0` and `-trimpath`, for static, reproducible binaries.
- `-ldflags` set the version, the commit, and the date. `cloudkit version` prints them.
- `go.mod` names the latest stable Go version at step 9.
