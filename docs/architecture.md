# Architecture

Cloud Kit is one Go binary, `ck`, in a few packages. The packages form layers, and an import goes one way. Lint checks the main rules, so a wrong import fails `make ci`.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="diagrams/architecture-dark.svg">
  <img alt="Component diagram for ck: the command packages build the commands with the builder, call the cloud through the cloud calls, and mount each plugin cloud. The runner is the only part that starts a program." src="diagrams/architecture.svg">
</picture>

The decision records in [adr/](adr/0001-go-binary-that-runs-the-system-tools.md) give the reason for each large choice.

- [Packages](#packages)
- [Layers](#layers)
- [The Factory](#the-factory)
- [The builder and the cloud parts](#the-builder-and-the-cloud-parts)
- [The registry of clouds](#the-registry-of-clouds)
- [The runner](#the-runner)
- [The session](#the-session)
- [The plugin cloud](#the-plugin-cloud)
- [How a command runs](#how-a-command-runs)
- [Design rules](#design-rules)
- [Build](#build)

## Packages

| Package | What it holds |
|---|---|
| `cmd/ck` | `main.go`. It makes the real parts, calls `cli.Execute`, and is the only caller of `os.Exit`. It also holds the signal list of each system. |
| `internal/cli` | The root command, `ck doctor`, `ck sync`, `ck shell`, `ck update`, `ck version`, `ck plugin`, the update notice, and `clouds.go` with `Clouds()`, the one list of clouds. |
| `internal/cli/awscmd` | `ck aws`: the sessions, `ec2`, `ecs`, and the AWS cloud part. |
| `internal/cli/gcpcmd` | `ck gcp`: the sessions, `gce`, `mig`, and the GCP cloud part. |
| `internal/job` | The builder of the instance commands (with `host add`, `host rm`, and `host ls`), the cloud part interfaces, the lookups and pick lists, and the tags of a command. |
| `internal/job/jobtest` | The tree rules, the parity check of two clouds, `RunCloud`, and the hint check. |
| `internal/app` | The Factory and its parts (sessions, pass-through, SSH, completion), the rail helpers, and the paths. |
| `internal/app/apptest` | Runs one command tree with fakes. |
| `internal/doctor` | The checks of `ck doctor`, and their screens. |
| `internal/cloud/aws` | The AWS SDK calls, the profile reader, and the logic of EC2, ECS, RDS, SSM, and the session. |
| `internal/cloud/aws/awstest` | Fakes of the AWS SDK clients. |
| `internal/cloud/gcp` | The `gcloud` calls, and the logic of GCE, MIG, and the session. |
| `internal/cloud/gcp/gcptest` | Builds the JSON that `gcloud` prints. |
| `internal/run` | The runner and its fake, the tool checks, `run.Quote`, `run.WithTimeout`, and the exit code. |
| `internal/session` | The session of one terminal, and its pending file. |
| `internal/shellinit` | The shell file (prompt hook, short names, completion), and its install into the startup file. |
| `internal/sshrun` | Reads `ssh -G`, and runs `tunnel` and `sync` in the reconnect loop, with a lock. |
| `internal/sshsetup` | Writes the cloudkit SSH file, the `Include` line, and the key pair of a host entry. |
| `internal/selfupdate` | `ck update`: finds the latest release and swaps the running binary. |
| `internal/ui` | The rail, the parts that draw on it, tables, `-o json`, colors, and the printers of errors and hints. |
| `internal/text` | Small helpers for words and paths. It imports only the standard library. |
| `internal/cmdtag` | The one copy of the code that reads and writes the tags of a command. `internal/job` and `internal/app` wrap it in typed helpers. It imports only cobra. |
| `internal/plugin` | The plugin cloud: the gRPC server and client, the launch with its trust check, and the plugins folder. See [plugins.md](plugins.md). |
| `internal/plugin/proto` | `cloud.proto`, the protocol. `internal/plugin/cloudv1` holds the Go code that `buf` makes from it. |
| `internal/plugin/plugintest` | The fake cloud, the conformance test, and the build of the test plugin. |

`internal/cloud/` holds one folder for each cloud, and nothing else.

## Layers

A package imports only packages below it in this list. `go list -f '{{.Imports}}' ./internal/...` shows the same order.

```
cmd/ck
  internal/cli
    internal/cli/awscmd, internal/cli/gcpcmd, internal/plugin
  internal/job
  internal/doctor
  internal/app
  internal/session
  internal/shellinit
  internal/sshrun, internal/selfupdate
  internal/ui
  internal/sshsetup
  internal/run, internal/text, internal/cmdtag
```

`ui.Result` (`ok`, `warn`, `fail`) is the type of the outcome of one check or step. It lives in `internal/ui`, the lowest package that `doctor`, `shellinit`, and `job` all import.

`internal/cloud/aws` and `internal/cloud/gcp` sit beside `job`. They import only `run`, `sshrun`, `sshsetup`, and `ui`. A command package calls them, and they know nothing of cobra or of a command.

`depguard` in `.golangci.yml` keeps the rules below. It checks the bottom layers, `internal/cloud`, `internal/app`, `internal/doctor`, and the walls in the table. It does not check the whole order of the layers: `go list` shows the rest, and a reviewer checks it. A test file may import what it needs.

| Rule | What it keeps |
|---|---|
| `terminal-only-in-ui` | `charm.land/huh`, which reads from the terminal, stays in `internal/ui`. |
| `process-only-in-run` | `os/exec` stays in `internal/run`. Two files are the exception: `internal/plugin/launch.go`, because go-plugin takes an `*exec.Cmd`, and `internal/plugin/plugintest/build.go`, which runs `go build` for the test plugin. |
| `sdk-only-in-cloud` | The AWS SDK stays in `internal/cloud`. |
| `cloud-imports-no-command-package` | `internal/cloud` imports no `internal/cli` package. |
| `cloud-imports-no-upper-layer` | `internal/cloud` imports none of `internal/job`, `internal/app`, `internal/doctor`, `internal/session`, `internal/shellinit`, and `internal/plugin`. |
| `app-imports-no-doctor-or-job` | `internal/app` imports neither `internal/doctor` nor `internal/job`. |
| `doctor-imports-no-job` | `internal/doctor` imports no `internal/job` package. |
| `job-and-app-import-no-command-package` | `internal/job` and `internal/app` import no `internal/cli` package. |
| `bottom-layers-import-no-internal-package` | `internal/run`, `internal/text`, and `internal/cmdtag` import no other package of `internal`. |
| `ui-imports-only-text` | `internal/ui` imports only `internal/text` of this module. |
| `awscmd-does-not-import-gcpcmd`, `gcpcmd-does-not-import-awscmd` | A cloud command package never imports another one. |

`forbidigo` keeps `os.Exit` in `cmd/ck/main.go`. It also bans some calls of `internal/ui` (`Banner`, `Panel`, `Card`, `Footer`, `Steps`, `Screen`, `Spinner`, and others), so each screen uses the rail. See [screens.md](screens.md). The `dupl` linter fails a copy of a block of 75 tokens or more: see [Design rules](#design-rules).

## The Factory

`app.Factory` holds what every command of one run shares. Its fields are plain data:

- `Deps` holds the streams (`Stdout`, `Stderr`, `Stdin`), the runner, `Getenv`, `Now`, the terminal and color facts, and the hooks that tests set (`Sleep`, `Select`, `Answer`, `Alive`, `GOOS`).
- `G` holds the global flags: `--output`, `--yes`, `--verbose`, `--timeout`, and `--explain`. It also holds the hidden `--export-format`.
- `UI()` returns the one printer of the run, so the part that opens the rail is the part that closes it. `ScreenUI(export)` returns it for a session command: with `--export`, stdout holds only shell code, so every message goes to stderr.

`main.go` fills `Deps` with the real parts. A test fills it with fakes. `ck` uses no library for dependency injection: [adr/0005](adr/0005-wire-the-parts-by-hand.md) says why.

The `Factory` has the methods that every command needs: `Short(ctx)` for a call that `--timeout` limits, `TimedOut(err)` for the text of a timeout, `Runner()`, which logs each call with `--verbose`, and the paths (`HomeDir`, `CacheDir`, `LockDir`).

- A short call to a cloud uses `app.Call(ctx, f, fn)`, or `app.CallErr` when `fn` returns only an error. Each one runs `fn` with the context of `Short`, and puts the hint of `TimedOut` on a deadline error. On an error, `Call` returns the zero value.
- A call that shows a progress line uses `app.WaitCall(ctx, f, u, label, fn)`, or `app.WaitCallErr`. It runs the call of `Call` inside `u.Wait`, and gives `fn` the progress line to set its done text.
- A command that hands off to a tool starts it with `app.Act(ctx, f, u, cmd)`. With `--explain`, `Act` shows the command and starts nothing. A command that must stop before a loop, a lock, or a write calls `app.Explain(u, steps...)` itself. See [behaviour.md](behaviour.md#--explain).
- A call that keeps the short context over more than one step, or that has no deadline on purpose (`--wait`), uses `Short` and `TimedOut` itself. A result that is a row of `ck doctor` also uses them by hand: a timeout is the text of the row, not an error with a hint.

The `Factory` holds four parts, each for one job:

| Part | Job | Calls |
|---|---|---|
| `f.Sessions` | The session of the terminal and the shell code that changes the shell. | `Store()`, `Finish`, `FinishLogout`, `PrintExport`, `ShellHint` |
| `f.PassThrough` | The pass-through commands of the clouds. | `Add`, `HasSession`, `RequireSession` |
| `f.SSH` | The SSH client, the SSH file editor, and the reconnect loop. | `Client`, `Setup`, `ForwardLoop`, `LoopOn` |
| `f.Completion` | The completion function of an argument or a flag. | `Func` |

`New` makes the parts, so a test builds a `Factory` with `app.New`, not with a literal. `New` panics when `Deps.Runner` is nil: only `main.go` builds the real runner, and a test passes a `run.Fake`.

The rail helpers of `internal/app` are the one home for the end of a screen. `OpenRail`, `WithRail`, and `EndRail` open and close the rail. `Note`, `PlainOnly`, and `RailOnly` write a line for the rail or for the plain form. `EndResult` ends a command that did a job: a terminal sees the done line, and stdout gets the data only in a pipe. `EndList` ends a list command: the table always goes to stdout, and an empty list in a terminal shows only the line on the rail.

## The builder and the cloud parts

A cloud gives the builder small interfaces that hold plain data only: strings, numbers, and lists of them. A part maps the types of its SDK to the types of `internal/job`, and has no method that only passes a call on. `job.Parts` joins the required parts with `Info()`.

| Part | Job |
|---|---|
| `Finder` | List and find instances, and name the target (`Place`). |
| `Power` | Start, stop, and restart an instance. |
| `Shell` | The command that opens a shell on an instance. |
| `Forwarder` | The destination and the command of a port forward, and the login. |
| `SSH` | The `sshrun.Reacher` of a tunnel and a sync: check the host, check the credentials, look up the IP and the addresses, push a key. |
| `Hoster` | What `host add` decides for the cloud. |
| `Explainer` | What a job would do under `--explain`, with no cloud call: the steps of a power change and of `ls`, and whether a name alone fills in the command, such as a full instance ID. |
| `Preparer`, `Proxier`, `Flagger` | Optional. `Preparer` sets up an instance for a tunnel, `Proxier` is the `ProxyCommand` of a host entry, and `Flagger` adds flags to the commands. |

`job.Instances(f, cloud, owner)` builds the commands of one cloud: `ls`, `start`, `stop`, `restart`, `ssh`, `port-forward`, `tunnel`, `sync`, `host`, and, for a cloud with the optional parts, `prepare` and `proxy`. The builder finds each optional part with a type assertion. `internal/plugin/server.go` also asserts them, to tell `ck` which parts a plugin has and to serve them. See [plugins.md](plugins.md). No other package asserts an optional part. EC2 and GCE get the same commands, flags, and help from this one builder, and `jobtest.Parity` checks it.

`job.Lookup` finds what one kind of argument can name. It does the matching, the pick list, the completion, and the hint, so no command writes its own. The order of a lookup is in [behaviour.md](behaviour.md#lookups-and-pick-lists).

The SSH part differs by cloud in three methods:

| Method | AWS | GCP |
|---|---|---|
| Check the host | `HostName` is an instance ID, `i-...` or `mi-...` | `HostName` is an instance name |
| Check the credentials | SDK `sts`, and `aws sso login` when SSO expired | `gcloud auth print-access-token`, and `gcloud auth login` when needed |
| Look up the IP | SDK `ec2 describe-instances` | `gcloud compute instances describe` |

The `ProxyCommand` of a host entry names the target: `--profile` and `--region` for AWS, `--project` and `--zone` for GCP. See [ssh.md](ssh.md).

## The registry of clouds

`Clouds()` in `internal/cli/clouds.go` is the one place that names a built-in cloud. The root, `ck doctor`, `ck sync`, the SSH client, and the plugin loop over its result or take its keys, and never name a cloud. A cloud has these methods:

| Method | Use |
|---|---|
| `Command()` | The command of the cloud, such as `ck aws`. The root mounts it. |
| `SSH()` | The `sshrun.Reacher` and the tools that `ck sync` needs. |
| `PassThrough()` | What `ck aws <command>` needs: the tool, the variables of the session, and the completer. |
| `Key()`, `Label()` | The key of the cloud, such as `aws`, and the name of the way in for a host entry check. |
| `OwnsProxy()` | Whether the `ProxyCommand` of a host entry reaches this cloud. The Factory gives the rule to the SSH client as `CloudOf`, for the badge. `ck sync` and `ck doctor` use it to find the cloud of an entry. A plugin cloud owns no entry. |
| `HostNameProblem()` | What is wrong with the `HostName` of a host entry. |
| `Tools()`, `Credentials()` | The checks of `ck doctor` that belong to the cloud. |

A built-in cloud is two packages and one line in `Clouds()`: `internal/cloud/<name>` for the calls, and `internal/cli/<name>cmd` for the commands and the cloud part. It must pass `jobtest.RunCloud`. [CONTRIBUTING.md](../CONTRIBUTING.md) has the steps.

`Clouds()` then adds one plugin cloud for each entry of `plugins.json`. [adr/0011](adr/0011-a-registry-of-clouds-and-cloud-plugins.md) has the reason.

## The runner

`internal/run` is the one package that starts a system tool. A caller builds a `run.Cmd` (the name, the arguments, the environment, and the streams) and gives it to a `run.Runner`. The arguments go as a list, never through a shell.

- `run.Exec` is the real runner. On Unix it stops a tool with `SIGTERM`, then kills it after `StopDelay` (5 seconds). Windows has no `SIGTERM`, so it kills the tool at once. A `Foreground` tool, such as an SSM shell, owns the terminal: it gets `GraceDelay` (2 seconds) to leave by itself after Ctrl+C.
- `run.Fake` records each call, and its `Handle` function decides the result. Every test of a command uses it.
- `run.Logged` wraps a runner and prints each call to stderr. `Factory.Runner()` returns it with `--verbose`.
- `run.Need` checks that the tools are installed. The error names each missing tool with its install hint.
- `run.ExitCode` maps an error to the exit code: `0`, the code of an `ExitError`, `130` for Ctrl+C, and `1` otherwise.

`ck` runs the system tools and keeps them: [adr/0001](adr/0001-go-binary-that-runs-the-system-tools.md).

## The session

A command cannot change the variables of its parent shell. So `internal/session` keeps the session of one terminal in a file named by the process ID of the shell, and a session command also writes the shell code of the variables to a pending file. The prompt hook of the shell file loads that file before the next prompt. `internal/shellinit` writes the shell file and puts one marked line in the startup file. [sessions.md](sessions.md) describes the files, the hook, and `ck shell`. [adr/0008](adr/0008-a-prompt-hook-and-a-session-for-each-terminal.md) and [adr/0009](adr/0009-one-marked-line-in-the-startup-file.md) give the reasons.

## The plugin cloud

A plugin is a separate program that serves the cloud parts over gRPC. `plugin.Cloud` has the methods of `cli.Cloud`, so the root, `ck doctor`, and `ck sync` treat it like a built-in cloud. Its commands come from `job.Instances`, with a client of the plugin as the cloud. The program starts at the first call and stops when the command ends. [plugins.md](plugins.md) has the protocol, the trust check, and the way to write one.

## How a command runs

1. `main` fills `cli.Deps` with the real parts and calls `cli.Execute`.
2. `Execute` makes the `Factory` and the list of clouds, and builds the tree with `newRootCmd`.
3. `fang` runs the root command. It draws the help and the completion command.
4. A command reads its flags, runs its tool checks, and runs its lookups.
5. The command calls `internal/cloud/aws`, `internal/cloud/gcp`, or `sshrun`. They call the SDK or the runner.
6. The command prints through `ui`. Data goes to stdout. Progress, warnings, questions, and errors go to stderr.
7. `Execute` prints the update notice, then the error, with `ui.UsageHint` for a wrong command or flag. It returns the exit code of `run.ExitCode`, and `main` passes it to `os.Exit`.

### Help and errors

`charm.land/fang/v2` runs the root command, for the styled help. `Execute` sets these options:

- `fang.WithoutVersion()` leaves `--version` out. `ck version` is the one way to see the version.
- `fang.WithoutManpage()` skips the hidden `man` command.
- `fang.WithErrorHandler` gets a function that prints nothing, because `Execute` prints the error itself, with its own colors and exit codes.
- `fang.WithHelpSections` gives the help its groups. A cloud command shows the badge of its cloud.

Completion keeps `ck completion` and the hidden `__complete`. Each completion has a limit of 5 seconds, or `--timeout` when that is shorter.

## Design rules

Every change keeps these rules. A reviewer checks them, and lint checks the ones that it can.

- One home for a helper. Each behavior has one implementation. A helper that more than one command could use goes in its shared package: `internal/app` for the Factory and the paths, `internal/ui` for the screen, `internal/job` for the lookups and the pick lists, `internal/job/jobtest` for the contract tests. It never goes in a command file. The `dupl` linter fails a copy of a block.
- No process outside `internal/run`. A command that needs a tool builds a `run.Cmd`. The two files that the lint rule names are the only exceptions.
- Only `internal/ui` reads the terminal. A command asks through `ui`, so a test can set `Select` and `Answer`.
- Only `internal/cloud/aws` calls the AWS SDK. Each SDK client sits behind a small interface that lives in the package that calls it, and lists only the calls that package makes.
- Only `main.go` calls `os.Exit`. A command returns an error. `run.ExitCode` maps it.
- No global state. No package-level command variable, and no `init()` in hand-written code. `newRootCmd(deps)` builds the tree, `awscmd.New` and `gcpcmd.New` build a cloud, and a test builds its own tree with fakes.
- A cloud part holds plain data: strings, numbers, and lists of them, so that a plugin can serve it over gRPC. A cloud part returns flag descriptions, not a cobra flag set.
- The same job has the same command on each cloud. The builder makes it from the cloud parts. A command that only one cloud has is an optional part, and the parity test lists it with its reason.
- A tag says what a command is. `job.MarkArg`, `MarkWrites`, `MarkLists`, `MarkInteractive`, and `MarkCloudOnly` tag a command, and the tree rules read the tags. A rule never guesses from the name of a command.
- A hint names a command that exists. An error that has a next step carries a hint (`ui.Hint`), and `jobtest.HintNamesACommand` checks that a hint names a real command with real flags.
- Names are short and lower case. No stutter: `aws.Target`, not `target.AWSTarget`. No `util` or `common` package.

## Build

- `make build` writes a static binary to `bin/ck`: `CGO_ENABLED=0`, `-trimpath`.
- `-ldflags` set `main.version`, `main.commit`, and `main.date`. `ck version` prints them.
- `go.mod` names the Go version.
- `make proto` makes `internal/plugin/cloudv1` from `cloud.proto`. `make proto-check` fails when the generated code is out of date.

[testing.md](testing.md) has the tests and the `make` targets.
