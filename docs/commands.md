# Commands

This page lists every command of `ck`, grouped by cloud, with its arguments and flags. Run `ck <command> --help` for the full help text of a command. For the rules that all commands share, see [behaviour.md](behaviour.md).

In a usage line, `<name>` is a required argument and `[name]` is an optional one. An `<instance>` is a name or an ID. A default shows in parentheses.

- [Global flags](#global-flags)
- [Root commands](#root-commands)
- [AWS](#aws)
- [Google Cloud](#google-cloud)
- [The pass-through](#the-pass-through)
- [Environment variables](#environment-variables)

## Global flags

All commands take these flags.

| Flag | Meaning |
|---|---|
| `-o`, `--output` | The output format: `table` or `json` (`table`). |
| `--explain` | Show what the command would do, and change nothing. See [behaviour.md](behaviour.md#--explain). |
| `--timeout` | The time limit for each short call (`30s`). |
| `--verbose` | Log each system tool call to stderr. |
| `--yes` | Answer yes to every question. |
| `-h`, `--help` | Show the help of the command. |

## Root commands

### ck sync

```text
ck sync <src> <dst> [--delete] [--direct] [--dry-run] [--exclude <pattern>] [--via private|public] [--watch]
```

Copies files with `rsync` between this machine and an instance, or between two instances of any cloud. A remote path is `<ssh-host>:<path>`, where `<ssh-host>` is a [host entry](ssh.md). A local path with a colon needs a `./` prefix. `ck` finds the cloud of each entry from its `ProxyCommand`, and checks the credentials of that cloud.

| Flag | Meaning |
|---|---|
| `--delete` | Delete files in the destination that the source does not have. |
| `--direct` | Between two instances: run `rsync` on the first instance, with the second as its destination. |
| `--dry-run` | Show what would change, and change nothing. |
| `--exclude` | Skip files that match the pattern. Repeat it for more. |
| `--via` | The address of the second instance for `--direct`: `private` or `public` (`private`). |
| `--watch` | Run again every 5 seconds until Ctrl+C. It is an error between two instances, and with `--dry-run`. |

- With one remote path, the sync tries again when the link drops. One sync runs for each remote path.
- With two remote paths, `ck` copies the contents of the first folder into the second, in two passes through a cache folder on this machine: `$XDG_CACHE_HOME/cloudkit/relay/<host-a>-<checksum>`, else `~/.cache/cloudkit/relay/...`. The folder stays, so the next run sends only the changes, and it holds a copy of the data. Remove it when you no longer need it. With `--dry-run`, the second pass compares with the folder as it is, not with what the first pass would copy.
- With `--direct`, `ck` runs `rsync` on the first instance, so the data does not pass through this machine. Before the copy, `ck` checks from the first instance that port 22 of the second answers, and that your `ssh-agent` holds the key for the second instance (run `ssh-add <key>`). For an EC2 instance, `ck` pushes the public key with EC2 Instance Connect. The private key stays on this machine, but root on the first instance can use the forwarded agent while the sync runs. Use `--direct` only when you trust that instance.
- The first `--direct` run adds the host key of the second instance to the `known_hosts` of the first (`StrictHostKeyChecking=accept-new`). A GCE second instance must already accept your `gcloud` key: run `gcloud compute ssh` once.

```sh
ck sync ./site/ my-host:/var/www/site
ck sync my-host:/var/log/app ./logs
ck sync --delete my-host:/srv/app my-instance:/srv/app
ck sync --direct --via private my-host:/srv/app my-instance:/srv/app
```

### ck doctor

```text
ck doctor [--fix] [--host <host>] [--remote]
```

Checks the system tools and the credentials of each cloud, the shell file, and each plugin. With `--host`, it checks one host entry (see [ssh.md](ssh.md#what-ck-doctor---host-checks)). It exits 1 when a check fails. A warning is not a failure.

| Flag | Meaning |
|---|---|
| `--fix` | Offer each local fix, and ask before each one. Without `--host` only. |
| `--host` | Check this host entry. |
| `--remote` | With `--host`, also check that `rsync` is on the instance. |

Without `--fix`, `doctor` changes nothing and prints the fix for each problem.

### ck shell

```text
ck shell install [shell] [--aliases] [--print] [--rc <file>]
ck shell uninstall [shell] [--rc <file>]
```

`install` writes the shell file and adds one marked line to a startup file. `uninstall` removes the line and the shell file. The shell is `zsh`, `bash`, or `powershell`. See [sessions.md](sessions.md#install-the-shell-file) for the target, the drop-in folders, and the rules for links.

| Flag | Command | Meaning |
|---|---|---|
| `--aliases` | `install` | Also define the short names `ec2`, `ecs`, `gce`, and `mig`. |
| `--print` | `install` | Show the target and the line, and change nothing. |
| `--rc` | both | Use this file as the target (`uninstall`: also look in this file). |

### ck completion

```text
ck completion bash|zsh|fish|powershell
```

Prints the completion script of a shell. Run `ck completion <shell> --help` to see how to load it. `ck shell install` loads the completion for you.

### ck plugin

```text
ck plugin add <file>
ck plugin ls
ck plugin rm [name]
```

`add` copies the program `ck-cloud-<name>` to the plugins folder, saves its SHA-256 in `plugins.json`, and starts it once to check the handshake. It shows the sum and asks first, with no as the default answer. `ls` lists the plugins and checks the SHA-256 of each program. `rm` deletes the program and its entry, and asks first. See [plugins.md](plugins.md).

### ck update

```text
ck update [--check] [--version <version>]
```

Installs the latest release of `ck` in place of the running binary, after it checks the archive against `checksums.txt`. When Homebrew installed `ck`, it prints `brew upgrade --cask cloudkit` and changes nothing.

| Flag | Meaning |
|---|---|
| `--check` | Only say whether a newer release exists. With `-o json`: the keys `current`, `latest`, and `update_available`. |
| `--version` | Install this version, such as `1.2.3`, in place of the latest. It can be an older one. |

See [release.md](release.md#update-ck).

### ck version

Prints the version, the commit, and the build date. With `-o json`, it prints the keys `version`, `commit`, and `date`.

## AWS

Every `ck aws` command takes the target flags:

| Flag | Meaning |
|---|---|
| `--profile` | The profile (default: the host entry, else the environment). |
| `--region` | The region (default: the host entry, else the environment). |

### Sessions

See [sessions.md](sessions.md) for what each command writes.

| Command | What it does |
|---|---|
| `ck aws session [profile]` | Pick an SSO profile, log in when the session has expired, and show the account. Offers the profiles that use the chosen one as `source_profile`. |
| `ck aws switch [profile]` | Pick any profile, log in when needed, and show the account. |
| `ck aws login [profile]` | Run `aws sso login` for the SSO profile at the root of the chain. |
| `ck aws logout` | Clear the AWS variables. |
| `ck aws region <name>` | Change `AWS_REGION` and `AWS_DEFAULT_REGION` in this terminal. |
| `ck aws whoami` | Show the account, the role, and the time left. It never logs in. |
| `ck aws exec -- <program>` | Run a program with the variables of the session. The exit code is the one of the program. |

### EC2

An `<instance>` is a name (the Name tag) or an ID. With no instance, a terminal shows a pick list. See [behaviour.md](behaviour.md#lookups-and-pick-lists).

| Command | What it does |
|---|---|
| `ck aws ec2 ls` | List instances. |
| `ck aws ec2 start [instance]` | Start an instance. |
| `ck aws ec2 stop [instance]` | Stop an instance. It asks first. |
| `ck aws ec2 restart [instance]` | Reboot the OS of an instance. The host and the IP addresses stay. It asks first. |
| `ck aws ec2 prepare [instance]` | Prepare an instance for a tunnel. The instance owner runs it. |
| `ck aws ec2 ssh [instance] [-- <command>]` | Open an SSM shell, or run one command. |
| `ck aws ec2 port-forward [instance]` | Forward a local port over SSM. |
| `ck aws ec2 tunnel [ssh-host]` | Open the `RemoteForward` of a host entry over SSM. The default entry is `ec2-tunnel`. |
| `ck aws ec2 sync <src> <dst>` | The same as `ck sync`, for EC2 entries. |
| `ck aws ec2 proxy <instance> <port>` | The `ProxyCommand` of a host entry. `ssh` runs it. |
| `ck aws ec2 host add\|ls\|rm` | Manage the host entries. See [ssh.md](ssh.md). |

| Flag | Command | Meaning |
|---|---|---|
| `--name` | `ls` | Only instances whose Name tag matches. `*` stands for any text. |
| `--state` | `ls` | Only instances in this state, such as `running` or `stopped`. |
| `--tag` | `ls` | Only instances with this tag, as `k=v`. Repeat it for more. |
| `--wait` | `start`, `stop`, `restart` | Wait until the instance runs, stops, or passes the status checks. |
| `--dry-run` | `prepare` | Print the script, and change nothing. |
| `--tunnel-user` | `prepare` | The OS user that opens tunnels (`tunnel`). |
| `--port` | `prepare` | The one port that the tunnel user may listen on (`8080`). |
| `--remote` | `port-forward` | The port on the instance, or on `--host`. Required without `--rds` or `--cache`. |
| `--local` | `port-forward` | The port on this machine (`--remote`, or the port of the database or cache). |
| `--host` | `port-forward` | A host that the instance can reach, such as a database endpoint. |
| `--rds` | `port-forward` | The name of an RDS DB instance or cluster. A bare `--rds` shows a list. It excludes `--remote` and `--host`. |
| `--cache` | `port-forward` | The name of an ElastiCache cache: serverless, a replication group, or a cache cluster. A bare `--cache` shows a list. It excludes `--rds`, `--remote`, and `--host`. |
| `--key` | `proxy` | The public key file to push. |
| `--user` | `proxy` | The OS user on the instance that the key is for. |
| `--delete`, `--direct`, `--dry-run`, `--exclude`, `--via`, `--watch` | `sync` | The same as `ck sync`. |

`port-forward` starts again when the SSM session ends. Press Ctrl+C to close it. `host add` takes `--host`, `--user`, `--tunnel`, `--port`, and `--dry-run`:

| Flag | Meaning |
|---|---|
| `--host` | The `Host` name of the entry, and the name of the key (`ec2-sync`, or `ec2-tunnel` with `--tunnel`). |
| `--user` | The OS user on the instance (`ec2-user`, or `tunnel` with `--tunnel`). |
| `--tunnel` | Make an entry for a tunnel, with a `RemoteForward`. |
| `--port` | With `--tunnel`, the port to forward from the instance to the same port on this machine (`8080`). |
| `--dry-run` | Show each change, and change nothing. |

```sh
ck aws ec2 ls --state running
ck aws ec2 ssh i-0123456789abcdef0 -- df -h
ck aws ec2 port-forward i-0123456789abcdef0 --remote 5432 --host my-host --local 15432
ck aws ec2 port-forward i-0123456789abcdef0 --rds my-instance --local 15432
ck aws ec2 port-forward i-0123456789abcdef0 --cache my-cache --local 16379
```

### ECS

A command finds its cluster and service in this order: the flags `-c` and `-s`, the variables `CK_ECS_CLUSTER` and `CK_ECS_SERVICE`, the context that `ck aws ecs use` saved for the profile, the only choice, then a list. Without a terminal there is no list: the command fails and prints the choices.

| Command | What it does |
|---|---|
| `ck aws ecs use [cluster] [service]` | Save the cluster and the service for the profile in `ecs-<profile>.json`, in `$XDG_CONFIG_HOME/cloudkit` (else `~/.config/cloudkit`). The profile is `--profile`, else `AWS_PROFILE`, else `default`. |
| `ck aws ecs clusters` | List clusters. |
| `ck aws ecs services` | List the services of a cluster. |
| `ck aws ecs describe` | Show the status of a service. |
| `ck aws ecs tasks` | List the running tasks of a service. `--all` adds the stopped tasks that ECS keeps. Each container has its own row. |
| `ck aws ecs task` | Show one task. |
| `ck aws ecs logs` | Show the logs of a container with `aws logs tail`. `-f` follows the log until Ctrl+C. A container with no `awslogs` driver has no logs. |
| `ck aws ecs exec [-- <command>]` | Run a shell, or a command, in a container with ECS Exec. With no command it runs `bash`, and `sh` when there is no `bash`. |
| `ck aws ecs port-forward` | Forward a local port over SSM to a port of a container. |
| `ck aws ecs stop` | Stop a task. A service starts a new task to replace it. It asks first. |

| Flag | Meaning |
|---|---|
| `-c`, `--cluster` | The cluster (`CK_ECS_CLUSTER`, the saved context, then a list). |
| `-s`, `--service` | The service (`CK_ECS_SERVICE`, the saved context, then a list). |
| `--task` | The task ID (the only running task, else a list). |
| `--container` | The container name (the only container, else a list). |
| `-f`, `--follow` | `logs`: follow the log until Ctrl+C. |
| `--all` | `tasks`: add the stopped tasks. |
| `--remote` | `port-forward`: the port in the container. Required. |
| `--local` | `port-forward`: the port on this machine (`--remote`). |
| `--reason` | `stop`: the reason that ECS records (`Stopped via CLI`). |
| `--wait` | `stop`: wait until the task is `STOPPED`. |

Not every command takes every flag: `ck aws ecs <command> --help` shows the ones that it takes. Before `exec` and `port-forward` connect, `ck` checks that ECS Exec is on for the task, that the exec agent runs in the container, and that `session-manager-plugin` is installed. When a check fails, `ck` prints the fix and never runs it. A command with one word after `--` goes as it is. A command with more words goes as one word for each argument, quoted for the shell of the container.

## Google Cloud

Every `ck gcp` command takes the target flags:

| Flag | Meaning |
|---|---|
| `--project` | The project (default: the active `gcloud` configuration). |
| `--zone` | The zone (default: found from the name). |

### Sessions

| Command | What it does |
|---|---|
| `ck gcp session [configuration]` | Pick a `gcloud` configuration, activate it, log in when the login has ended, and show the account and the project. |
| `ck gcp switch [configuration]` | Pick a configuration, activate it, and show the account and the project. It never logs in. |
| `ck gcp logout` | Clear the `gcloud` variables. |
| `ck gcp exec -- <program>` | Run a program with the variables of the session. The exit code is the one of the program. |

### GCE

An `<instance>` is a name or an ID. Without `--zone`, `ck` finds the zone from the name. When two zones hold an instance of that name, it shows a list.

| Command | What it does |
|---|---|
| `ck gcp gce ls` | List instances. |
| `ck gcp gce start [instance]` | Start an instance. |
| `ck gcp gce stop [instance]` | Stop an instance. It asks first. |
| `ck gcp gce restart [instance]` | Reset an instance hard, like a power cut. The guest OS gets no clean shutdown. It asks first. |
| `ck gcp gce ssh [instance] [-- <command>]` | Open SSH with `gcloud compute ssh`. |
| `ck gcp gce port-forward [instance]` | Forward a local port through IAP. |
| `ck gcp gce tunnel [ssh-host]` | Open the `RemoteForward` of a host entry through IAP. The default entry is `gce-tunnel`. |
| `ck gcp gce sync <src> <dst>` | The same as `ck sync`, for GCE entries. |
| `ck gcp gce host add\|ls\|rm` | Manage the host entries. See [ssh.md](ssh.md). |

| Flag | Command | Meaning |
|---|---|---|
| `--label` | `ls` | Only instances with this label, as `k=v`. Repeat it for more. |
| `--name` | `ls` | Only instances whose name matches this regular expression. |
| `--state` | `ls` | Only instances in this state, such as `running` or `stopped`. |
| `--wait` | `start`, `stop`, `restart` | Wait until the operation is done. A restart always waits, and accepts the flag for the same form. |
| `--iap` | `ssh` | Go through Identity-Aware Proxy. |
| `--remote` | `port-forward` | The port on the instance. Required. |
| `--local` | `port-forward` | The port on this machine (`--remote`). |
| `--host`, `--user`, `--tunnel`, `--port`, `--dry-run` | `host add` | As for EC2. The defaults are `gce-sync` and `gce-tunnel`, and your local user name for `--user`. |

```sh
ck gcp gce ssh my-instance --iap --zone us-central1-a -- df -h
ck gcp gce port-forward my-instance --remote 5432 --local 15432 --zone us-central1-a
ck gcp gce host add --tunnel my-instance --port 8080 --project my-project
```

### MIG

Managed instance groups, regional and zonal. These commands take `--region` as well as `--zone` and `--project`. Without `--region` or `--zone`, `ck` finds the location from the name of the group. When two locations hold a group of that name, it shows a list.

| Command | What it does |
|---|---|
| `ck gcp mig ls` | List managed instance groups. |
| `ck gcp mig describe [group]` | Show a group. With `-o json`, the output is the whole `gcloud` description. |
| `ck gcp mig instances [group]` | List the instances of a group. |
| `ck gcp mig resize [group] <size>` | Change the target size of a group. A smaller size deletes instances, in an order that `gcloud` picks. With one argument, the argument is the size. |
| `ck gcp mig restart [group]` | Restart the instances, batch by batch. |
| `ck gcp mig recreate [group]` | Replace the instances, batch by batch. |

`resize`, `restart`, and `recreate` ask first. They return when `gcloud` accepts the request. With `--wait`, they wait until the group is stable.

```sh
ck gcp mig resize my-group 5 --region us-central1 --wait
ck gcp mig restart my-group --wait
```

## The pass-through

`ck aws <command>` and `ck gcp <command>` run `aws` or `gcloud` with the arguments, for a command that `ck` does not have. The program gets the session of the terminal. See [sessions.md](sessions.md#the-pass-through).

```sh
ck aws s3 ls
```

## Environment variables

`ck` reads these variables.

| Variables | Use |
|---|---|
| `AWS_PROFILE`, `AWS_DEFAULT_PROFILE`, `AWS_REGION`, `AWS_DEFAULT_REGION`, `AWS_ACCOUNT_ID` | The AWS target and session. A session command sets them in the shell. |
| `AWS_CONFIG_FILE`, `AWS_SHARED_CREDENTIALS_FILE` | The AWS files that the profile reader opens. |
| `CLOUDSDK_ACTIVE_CONFIG_NAME`, `GCLOUD_ACTIVE_CONFIG`, `GCLOUD_ACCOUNT`, `GCLOUD_PROJECT`, `CLOUDSDK_CORE_PROJECT`, `CLOUDSDK_COMPUTE_REGION` | The GCP target and session. |
| `CK_ECS_CLUSTER`, `CK_ECS_SERVICE` | The default cluster and service of `ck aws ecs`. |
| `CK_SHELL`, `CK_SHELL_PID`, `CK_SHELL_VERSION`, `CK_SHELL_COMPLETION` | Set by the shell file. See [sessions.md](sessions.md). |
| `SHELL`, `ZDOTDIR`, `ZSH`, `ZSH_CUSTOM` | How `ck shell install` picks the shell and the startup file. |
| `CK_NO_UPDATE_CHECK` | Set to `1` to turn off the update notice. |
| `HOMEBREW_PREFIX` | Tells `ck update` that Homebrew owns the binary. |
| `CK_CLOUD_PLUGIN` | The magic cookie of the plugin handshake. See [plugins.md](plugins.md). |
| `NO_COLOR`, `TERM` | Turn off color, and motion. See [screens.md](screens.md#the-plain-form). |
| `HOME`, `USERPROFILE`, `APPDATA`, `LOCALAPPDATA`, `XDG_CONFIG_HOME`, `XDG_CACHE_HOME`, `XDG_STATE_HOME`, `XDG_DATA_HOME`, `TMPDIR` | Where `ck` keeps its files and its locks. |
| `PATH`, `SSH_AUTH_SOCK`, `USER`, `USERNAME` | The system tools, the agent for `--direct`, and the default user of a GCE host entry. |

The install scripts read `CK_VERSION`, `CK_INSTALL_DIR`, `CK_NO_MODIFY_RC`, and on Windows `CK_NO_MODIFY_PATH`. See [release.md](release.md#the-install-scripts).
