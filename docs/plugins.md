# Plugins

A plugin is a separate program that adds a cloud to `ck`. The program serves the cloud parts over gRPC. `ck` builds the same commands for it as for AWS and GCP: `ck <name> <group> ls`, `start`, `stop`, `ssh`, `tunnel`, `sync`, and the rest. `ck` keeps the pick lists, the progress, the JSON, and the help, so a plugin cloud follows the command rules with no extra work. `ck` keeps no session for a plugin cloud: [adr/0011](adr/0011-a-registry-of-clouds-and-cloud-plugins.md) gives the reason.

A plugin runs with your rights. `ck` runs it only while its program has the SHA-256 that you trusted.

[adr/0011](adr/0011-a-registry-of-clouds-and-cloud-plugins.md) gives the reason for the design. [architecture.md](architecture.md) shows where the plugin cloud sits.

- [The commands](#the-commands)
- [The store](#the-store)
- [The protocol](#the-protocol)
- [The life of the process](#the-life-of-the-process)
- [How a failure shows](#how-a-failure-shows)
- [Write a plugin](#write-a-plugin)

## The commands

| Command | What it does |
|---|---|
| `ck plugin add <file>` | Copy the program into the plugins folder, save its SHA-256, and start it once to check it. |
| `ck plugin ls` | List the plugins, and check each program against its SHA-256. It starts no plugin. |
| `ck plugin rm [name]` | Delete the program and its entry. With no name, a pick list shows the plugins. |

`ck plugin add` takes these steps:

1. It reads the file name. The program must be named `ck-cloud-<name>`, with `.exe` on Windows. The name uses lower case letters, digits, and hyphens, and starts with a letter. It cannot be a command of `ck` (`doctor`, `sync`, `shell`, `update`, `version`, `plugin`, `help`, or `completion`), or the key of a built-in cloud (`aws` or `gcp`).
2. It reads the SHA-256 of the file, warns that a plugin runs with your rights, and asks. The answer defaults to no. `--yes` answers yes.
3. It copies the program to the plugins folder, and checks that the copy has the same SHA-256.
4. It saves the entry in `plugins.json`.
5. It starts the program once and calls `Describe`. This checks the handshake and the protocol version, and it makes the manifest. `ck` saves the version, the protocol, and the manifest.

When a step after the copy fails, `ck plugin add` deletes the program and the entry again. A name that is already added fails, and the hint is `ck plugin rm <name>`.

`ck plugin ls` shows `NAME`, `VERSION`, `PROTOCOL`, `SHA-256`, and `STATE`. With `-o json` it prints a list of objects with the keys `name`, `version`, `protocol`, `sha256`, `file`, and `state`. The state is one of:

| State | Meaning |
|---|---|
| `ok` | The program has its SHA-256. |
| `the file is missing` | The program is not in the plugins folder. |
| `the file changed` | The program has another SHA-256. |

`ck plugin rm` asks first, and `--yes` answers yes.

`ck doctor` starts each plugin, and shows one row for it: its version and protocol, or the error. It also asks the plugin to check its credentials.

## The store

The plugins folder is `$XDG_DATA_HOME/cloudkit/plugins`, else `~/.local/share/cloudkit/plugins`, or `%LOCALAPPDATA%\cloudkit\plugins` on Windows. It has mode 0700, and holds the programs and one index file, `plugins.json`.

`plugins.json` is `{"plugins": [...]}`, with one entry for each plugin, in the order of their names. `ck` writes it to a temp file and renames it, with mode 0600. An entry has these fields:

| Field | Meaning |
|---|---|
| `name` | The name of the cloud. The program is `ck-cloud-<name>`. |
| `file` | The file name of the program in the plugins folder. |
| `sha256` | The SHA-256 of the program, in hex. |
| `version` | The version that the program reported. |
| `protocol` | The protocol version that the program answered with. |
| `manifest` | What `Describe` returned, as protojson. |

The manifest is the reason `ck` starts no program to build a command. The root reads `plugins.json`, builds `ck <name>` and its help from the manifest, and starts the program at the first call. The SHA-256 ties the manifest to the program: a program with another sum does not run.

The manifest must pass these checks, because `ck` builds the commands, the hints, and the host entries from it:

- `Info` has a key, a badge, and a group.
- The key is not the key of a built-in cloud.
- The path is `ck <name> <group>`.

A manifest that fails makes `ck <name>` print the error, with the hint `ck plugin rm <name>`.

## The protocol

The protocol is the file `internal/plugin/proto/ck/cloud/v1/cloud.proto`: one gRPC service, `Cloud`, with one call for each method of a cloud part. The messages hold plain data only. `make proto` makes the Go code in `internal/plugin/cloudv1` with `buf`, and `make proto-check` fails when that code is out of date or the file does not lint.

| Group | Calls |
|---|---|
| Describe | `Describe`: the key, the badge, the group, the help texts, the tools, the flags, and which optional parts the plugin has. |
| Finder | `List`, `Find`, `Place` |
| Power | `Power`, `Waits` |
| Shell | `Shell` |
| Forwarder | `Destination`, `ForwardCommand`, `Login` |
| SSH | `CheckHost`, `CheckCredentials`, `LookupIP`, `Addresses`, `PushKey`, `KeyFile` |
| Hoster | `DefaultHost`, `DefaultUser`, `HostPlan` |
| Explainer | `ExplainPower`, `ExplainList`, `ExplainFind` |
| Preparer (optional) | `Script`, `Prepare`, `RunSetup` |
| Proxier (optional) | `Proxy`, `CheckProxy` |
| Checks of `ck doctor` | `HostNameProblem` |

The Explainer calls tell `--explain` what a job would do, and make no cloud call. A plugin built before them answers `Unimplemented`. Then `ck` refuses to explain a power change or `ls` and says to update the plugin, and it looks the instance up in place of `ExplainFind`.

A plugin reads its own environment, which it inherits from `ck`. No method gets `getenv` as an argument.

### The version

`plugin.ProtocolVersion` is the protocol version, and it is `1`. It is the `ProtocolVersion` of the go-plugin handshake. A change that an older plugin cannot read raises it, and adds a new package version in the proto file, such as `ck.cloud.v2`. A plugin that speaks another version does not load. The error says to build the plugin against this version of `ck`, or to install the version of `ck` that matches it.

### The handshake and the trust check

`plugin.Launch` uses `hashicorp/go-plugin` with these settings:

- `SecureConfig` holds the SHA-256 from `plugins.json`. go-plugin hashes the program before it starts it, and does not start it when the sum differs.
- `AllowedProtocols` lists gRPC only.
- `AutoMTLS` is on. `ck` and the plugin each make a certificate, and the calls use mutual TLS.
- The magic cookie is the variable `CK_CLOUD_PLUGIN`. It tells a person who runs the program by hand that it is a plugin. It is not a security measure.
- `StartTimeout` is 10 seconds. A call of a cloud part that has no context of its own has a limit of 30 seconds.
- The stderr of the plugin is dropped, because a line that is not a log line would break the rail of `ck`.

go-plugin checks the SHA-256 and starts the program in two steps. A person who can write to the plugins folder could swap the program between them. That person can already run programs with your rights, so the check guards against a changed file, not against a local attacker.

The diagram shows one call:

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="diagrams/plugin-start-dark.svg">
  <img alt="Sequence diagram: ck reads the entry in plugins.json, builds the commands from the manifest, checks the SHA-256, starts the program, reads the handshake, calls the cloud over gRPC, and stops the program." src="diagrams/plugin-start.svg">
</picture>

## The life of the process

A plugin cloud starts no program until a command calls the cloud. Then:

- One process serves all the calls of one command. When the command ends, `ck` stops the process. A completion call does the same.
- `ck sync`, `ck doctor`, and the checks of a host entry start the plugin for one call, and stop it at once.
- A plugin cloud has no pass-through and no session, and no command stops with "No session". `ck <name> <command>` runs only the commands that the builder makes. A plugin that needs a target reads it from its own environment, or takes a flag.

## How a failure shows

A plugin that does not load gives an error that names the fix. Each one is a `plugin.LoadError`.

| Failure | The error says | Hint |
|---|---|---|
| The program has another SHA-256 | The program changed after you added it. Remove it, and add the program again only if you trust it. | `ck plugin rm <name>` |
| `plugins.json` holds a bad SHA-256 | `plugins.json holds a bad SHA-256 for the plugin`. | `ck plugin rm <name>` |
| The program is not in the plugins folder | Remove the plugin, and add the program again. | `ck plugin rm <name>` |
| The plugin speaks another protocol | Build the plugin against this version of `ck`, or install the matching `ck`. | `ck doctor` |
| The program does not start in time, or does not serve the cloud service | `plugin <name> did not start`, with the cause. | `ck doctor` |

The error shows in the command that you ran, and as a row of `ck doctor`. `ck plugin ls` shows a changed or a missing program in its `STATE` column. A failed plugin affects only its own commands: `ck aws` and `ck gcp` still run.

## Write a plugin

A plugin is a Go program with a `main` that calls `plugin.Serve`. The cloud that it passes is a `job.Parts`: the required parts `Info`, `Finder`, `Power`, `Shell`, `Forwarder`, `SSH`, `Hoster`, and `Explainer`, and the optional parts `Preparer`, `Proxier`, and `Flagger`. `Serve` finds the optional parts with a type assertion, and `Describe` tells `ck` which ones the plugin has.

```go
package main

import (
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/plugin"
)

func main() {
	var c job.Parts = newMyCloud() // your type, with the cloud parts
	plugin.Serve(c, "0.1.0")
}
```

The `Info` of the cloud sets what `ck` shows:

- `Key` names the cloud in host entries. It cannot be `aws` or `gcp`.
- `Badge` is the label in the badge of the rail.
- `Group` is the command of the group. `Path` is `ck <name> <group>`.
- `Tools` lists the system tools that the cloud needs, each with an install hint.
- `Text` holds the help of the commands that differ by cloud.

The packages are under `internal/`, so Go lets only code in this module import them. Build a plugin as a program in a fork of this repository. The test plugin, `internal/plugin/testdata/ck-cloud-fake`, is the model. The proto file is the contract, so a program that speaks the go-plugin handshake and serves the `Cloud` service could be written in another language. Only Go plugins are tested.

Rules for a cloud part, from [architecture.md](architecture.md#design-rules):

- Return plain data. Map the types of your SDK to the types of `internal/job`.
- Use the five state words of `job.State`: `pending`, `running`, `stopping`, `stopped`, and `terminated`. [adr/0012](adr/0012-one-json-shape-for-instances.md) says why.
- For a system tool, return a `job.Command` (the tool and its arguments). `ck` runs it through the runner. The stderr of the plugin is dropped, so a plugin cannot print to the rail.

### Build and add

```sh
go build -o ck-cloud-<name> ./path/to/<name>
ck plugin add ./ck-cloud-<name>
ck <name> --help
```

A new build of the program has a new SHA-256. Run `ck plugin rm <name>`, then `ck plugin add` again.

### Test a plugin

The package `internal/plugin/plugintest` holds what the tests need. See [testing.md](testing.md) for the other kinds of test.

- `jobtest.RunCloud(t, c)` checks the contract of any cloud part: the names in `Info`, the help text, the flags, and the answers that need no call. Every cloud passes it, and so must yours.
- `plugintest.New()` is the fake cloud. It has every part, with the data of five instances. Copy its shape for your own fake.
- `plugintest.Plain(c)` hides the optional parts of a cloud, to test a plugin that has only the required ones.
- `plugintest.Build(dir, name, vars...)` builds the test program `ck-cloud-fake` into `dir`. Call it once in `TestMain`, because a build takes a few seconds. Each `vars` entry sets a variable of the program with `-ldflags -X`, such as `main.parts=plain`, or `main.protocol=2` for a program with another protocol.
- `plugintest.RunCloud(t, c)` runs `jobtest.RunCloud`, then checks `c` against the data of the fake cloud. It fits the fake cloud only. The fake passes it in the process, and the client of the plugin passes it through gRPC, which proves that the protocol carries every part. `plugintest.RunPlainCloud` does the same for a cloud with the required parts only.

To test through gRPC, install the built program in a temp plugins folder, as `ck plugin add` does:

```go
store := plugin.Store{Dir: t.TempDir()}
sum, _ := plugin.FileSum(ctx, path)
file, _ := store.Install(ctx, path, "<name>", sum)
e, _ := plugin.Verify(ctx, store.Dir, plugin.Entry{Name: "<name>", File: file, SHA256: sum})
_ = store.Save(ctx, e)
c, closer, _ := plugin.Connect(store, e)
defer closer()
jobtest.RunCloud(t, c)
```

`plugin.Connect` returns a `job.Parts` that sends each call to the program. The tests of `internal/plugin` use this form, with the error checks that the sample leaves out. They also cover the trust check (a changed program, a missing one, a bad sum, another protocol) and the reserved names.
