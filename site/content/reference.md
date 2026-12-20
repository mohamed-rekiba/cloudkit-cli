# Reference

This page covers the commands that are not under one cloud, and the flags that every command takes. For the commands of a cloud, see the reference page of [AWS](aws/reference.md) or [Google Cloud](gcp/reference.md).

In a usage line, `<name>` is required and `[name]` is optional. Run `ck <command> --help` for the full help of a command.

## Global flags

Every command takes these flags.

| Flag | What it does |
|---|---|
| `--explain` | Show what the command would do, and change nothing. See [Explain a command](concepts/explain.md). |
| `-o`, `--output` | `table` (the default) or `json`. See [Output, errors, and questions](concepts/output.md). |
| `--timeout` | The time limit of each short call. The default is `30s`. |
| `--verbose` | Log each system tool call to stderr. |
| `--yes` | Answer yes to every question. |
| `-h`, `--help` | Show the help of a command. |

```sh
ck aws ec2 ls -o json
ck aws ec2 stop my-instance --yes
ck aws ec2 ls --timeout 60s --verbose
```

Every `ck aws` command also takes `--profile` and `--region`. Every `ck gcp` command also takes `--project` and `--zone`.

## Commands

| Command | What it does |
|---|---|
| [`ck sync <src> <dst>`](#ck-sync) | Copy files with `rsync`. |
| [`ck doctor`](#ck-doctor) | Check the system tools, and the sign-in to each cloud. |
| [`ck plugin`](#ck-plugin) | Add, list, and remove a cloud plugin. |
| [`ck update`](#ck-update) | Install the latest release. |
| [`ck version`](#ck-version) | Print the version and the build. |
| [`ck shell`](#ck-shell) | Load `ck` in your shell, or remove it. |
| [`ck completion <shell>`](#ck-completion) | Print the completion script. |
| `ck help [command]` | Show the help of a command. |

### ck sync

```text
ck sync <src> <dst> [--flags]
```

Copy files with `rsync` between your machine and an instance, or between two instances of any cloud. A remote path is `<ssh-host>:<path>`.

| Flag | What it does |
|---|---|
| `--delete` | Delete files in the destination that the source does not have. |
| `--exclude` | Skip files that match the pattern. Repeat it for more. |
| `--dry-run` | Show what would change, and change nothing. |
| `--watch` | Run again every 5 seconds until Ctrl+C. Not for two instances. |
| `--direct` | Between two instances: run `rsync` on the first. |
| `--via` | With `--direct`, the address of the second instance: `private` (the default) or `public`. |

```sh
ck sync ./site/ my-host:/var/www/site
ck sync my-host:/var/log/app ./logs
```

See [Sync between clouds](sync-between-clouds.md).

### ck doctor

```text
ck doctor [--flags]
```

Check that the system tools of each cloud are installed, and that its credentials work. Without `--host`, a bad credential is a warning. Without `--fix`, `doctor` changes nothing: it prints the fix for each problem. It exits with 1 when a check fails.

| Flag | What it does |
|---|---|
| `--host <name>` | Check one [host entry](concepts/host-entries.md). |
| `--remote` | With `--host`, also check that `rsync` is on the instance. |
| `--fix` | Offer each local fix, and ask before each one. `--yes` skips the questions. |

```sh
ck doctor
ck doctor --host my-host --remote
```

### ck plugin

```text
ck plugin [command]
```

| Command | What it does |
|---|---|
| `add <file>` | Add a plugin program, and trust its SHA-256. |
| `ls` | List the plugins, and check their programs. |
| `rm [name]` | Remove a plugin, its program, and its SHA-256. |

```sh
ck plugin add ./ck-cloud-my-cloud
ck plugin ls
```

See [Plugins](plugins.md).

### ck update

```text
ck update [--flags]
```

Install the latest release in place of the running program. `ck` checks the archive against the `checksums.txt` of the release before it replaces anything. When Homebrew installed `ck`, the command prints `brew upgrade --cask cloudkit` and changes nothing.

| Flag | What it does |
|---|---|
| `--check` | Only say whether a newer release exists. |
| `--version <number>` | Install this version, such as `1.2.3`, instead of the latest. It can be an older one. |

```sh
ck update --check
ck update
```

### ck version

```text
ck version
```

Print the version and the build. With `-o json`, the keys are `version`, `commit`, and `date`.

```sh
ck version -o json
```

### ck shell

```text
ck shell install [shell] [--flags]
ck shell uninstall [shell] [--flags]
```

`install` writes the shell file and adds one marked line to your startup file. `uninstall` removes the line and deletes the shell file. The shells are `zsh`, `bash`, and `powershell`.

| Flag | What it does |
|---|---|
| `--print` | `install` only. Show the target and the line, and change nothing. |
| `--rc <file>` | `install`: use this startup file. `uninstall`: also look for the line in this file. |
| `--aliases` | `install` only. Also add `ec2`, `ecs`, `gce`, and `mig`. |

```sh
ck shell install zsh --print
ck shell uninstall
```

See [Sessions and terminals](concepts/sessions.md).

### ck completion

```text
ck completion <shell>
```

Print the completion script of a shell: `bash`, `zsh`, `fish`, or `powershell`. A tab then completes live values. Run `ck completion <shell> --help` to see how to load the script. `ck shell install` loads the completion for you in `zsh`, `bash`, and PowerShell.

```sh
source <(ck completion zsh)
```

## Environment variables

| Variable | What it does |
|---|---|
| `CK_NO_UPDATE_CHECK=1` | Turn off the [update notice](concepts/output.md#the-update-notice). |
| `CK_ECS_CLUSTER`, `CK_ECS_SERVICE` | The ECS cluster and service that the `ck aws ecs` commands use. |
| `NO_COLOR` | Turn off color. |

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Success. |
| 1 | An error of the user or of the setup. |
| The code of a tool | A system tool failed. |
| 130 | You pressed Ctrl+C, or the process got `SIGTERM`. |

See [Output, errors, and questions](concepts/output.md#errors-and-exit-codes).
