# Plugins

A plugin adds a cloud to `ck`. It is a separate program named `ck-cloud-<name>`. You get a plugin from its author.

After you add a plugin, `ck <name> <group> ls` and the other instance commands work like they do for AWS and Google Cloud. `ck` keeps the pick lists, the rail, the JSON, and the help.

A plugin runs with your rights. Add only a plugin that you trust.

## Add a plugin

```sh
ck plugin add ./ck-cloud-my-cloud
```

`ck` takes these steps:

1. It reads the file name. The program must be named `ck-cloud-<name>`, with `.exe` on Windows. The name uses lower case letters, digits, and hyphens, and starts with a letter. It cannot be a command of `ck` (`doctor`, `sync`, `shell`, `update`, `version`, `plugin`, `help`, or `completion`), or the name of a built-in cloud (`aws` or `gcp`).
2. It shows the SHA-256 of the program, warns that a plugin runs with your rights, and asks. The default answer is no. `--yes` answers yes.
3. It copies the program to the plugins folder, and saves the sum in `plugins.json`.
4. It starts the program once to check the handshake.

When a step after the copy fails, `ck` deletes the program and its entry again. A name that you added already fails, and the hint is `ck plugin rm <name>`.

## List and remove

```sh
ck plugin ls
ck plugin rm my-cloud
```

`ls` shows `NAME`, `VERSION`, `PROTOCOL`, `SHA-256`, and `STATE`. It checks the SHA-256 of each program and starts no plugin. With `-o json` it prints a list with the keys `name`, `version`, `protocol`, `sha256`, `file`, and `state`.

| State | Meaning |
|---|---|
| `ok` | The program has its SHA-256. |
| `the file is missing` | The program is not in the plugins folder. |
| `the file changed` | The program has another SHA-256. |

`rm` asks first, then deletes the program and its entry. With no name, it shows a [pick list](concepts/pick-lists.md). `--yes` answers yes.

`ck doctor` starts each plugin and shows one row for it: its version and protocol, or the error. It also asks the plugin to check its credentials.

## Trust

`ck` runs a plugin only while its program has the saved SHA-256. If the file changes, `ck` stops using it. Remove the plugin, then add it again.

The plugins folder is `~/.local/share/cloudkit/plugins`, or `$XDG_DATA_HOME/cloudkit/plugins` when that variable is set. On Windows it is `%LOCALAPPDATA%\cloudkit\plugins`. The folder has mode 0700.

## Limits

- A plugin cloud has no session and no pass-through. If a plugin needs a target, it reads it from its own environment or takes a flag.
- A plugin cloud owns no [host entry](concepts/host-entries.md).

## Write a plugin

The plugin author guide is in the repository, in [docs/plugins.md](https://github.com/mohamed-rekiba/cloudkit-cli/blob/main/docs/plugins.md).
