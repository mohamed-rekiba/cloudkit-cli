# Explain a command

`--explain` makes a command change nothing, and shows what it would do. Add it to any command.

```text
$ ck aws ec2 ssh web-1 --explain
aws ssm start-session \
  --target i-0123456789abcdef0 \
  --profile my-profile
```

You can run the shown command by hand, put it in a script, or read it to learn what `ck` does.

## Where the output goes

- The native command goes to stdout. A native command is the command of a cloud tool or a system tool that `ck` runs, such as `aws ssm start-session` or `rsync`.
- A terminal gets each flag on its own line, with a backslash at the end. A pipe gets one line, so `$(ck aws ec2 ssh web-1 --explain)` holds the whole command.
- A step that has no native command, such as a call of the AWS SDK, gives a note on stderr. A note says what `ck` would do: `would stop web-1 (i-0123456789abcdef0) with ec2 StopInstances`.
- The rail on stderr closes with `■ explained · nothing ran`.
- The quotes are POSIX quotes. In PowerShell, change a value that has a quote in it.
- A shown command never carries the variables of the session.

With `-o json`, stdout gets the steps:

```json
{"steps": [{"tool": "aws", "args": ["ssm", "start-session", "--target", "i-0123456789abcdef0"]}]}
```

A step is `{"tool", "args"}` for a native command, or `{"note"}` for a note.

## The fill-in rule

A call to the cloud runs only when its answer goes into the shown command.

![With --explain, ck asks if every part is given. If yes, it prints the native command and makes no call. If no, a lookup fills the part, then ck prints the command.](../diagrams/explain-fill-in.svg#only-light)
![With --explain, ck asks if every part is given. If yes, it prints the native command and makes no call. If no, a lookup fills the part, then ck prints the command.](../diagrams/explain-fill-in-dark.svg#only-dark)

- **Every part given: no call.** You pass an instance ID, a zone for GCE, a `--host` and `--remote`, or a task, a container, and a cluster for ECS. `ck` shows the command at once, and it works offline.
- **A part is missing: a lookup fills it.** A name such as `web-1`, a missing argument, or `--rds my-db` makes `ck` read the cloud. A missing argument shows a [pick list](pick-lists.md). With no terminal, the command fails and names what to pass.
- **Local files are read.** The host entries, the saved ECS context, and the session file fill in parts with no call.

When the lookup of `--rds` or `--cache` fails, the error says to pass `--host` and `--remote`. Those need no call.

## What `--explain` does not check

`ck` does not check the credentials, the state of the instance, whether an ID exists, the session of the terminal, the SSH port, the SSH agent, or ECS Exec. A shown command can fail when you run it.

`ck gcp session --explain` is the one exception. It runs the token check of `gcloud`, which only reads, to tell whether `session` would log in. See [Google Cloud login](../gcp/login.md#explain-it).

The tools check still runs. A missing `aws`, `gcloud`, `ssh`, or `session-manager-plugin` fails the command, because that check reads this machine only.

A session that has expired does not log in. The command fails and names the login command, or shows it as a step. A terminal with no session can still run `--explain`.

## What each command shows

A command that starts a tool shows the tool command:

| Command | What it shows |
|---|---|
| `ssh`, `port-forward` (EC2 and GCE) | The `aws` or `gcloud` command, with the endpoint of `--rds` or `--cache`. |
| `tunnel` | The `ssh -N` command. |
| `sync`, `ck sync` | The `rsync` command. Between two instances: both passes, or with `--direct`, the `ssh` command that runs `rsync` on the first. |
| `ecs exec`, `ecs logs`, `ecs port-forward` | The `aws` command. |
| `gce start`, `stop`, `restart` | The `gcloud compute instances` command. `restart` is `reset`. |
| `mig resize`, `restart`, `recreate` | The `gcloud` command, and with `--wait` the `wait-until --stable` command. |
| `aws login` | The `aws sso login` command. |
| `ls` (GCE), `mig ls`, `mig describe`, `mig instances` | The `gcloud` command. |

A command that calls the AWS SDK shows a note:

| Command | What it shows |
|---|---|
| `ec2 start`, `stop`, `restart` | The call of the SDK, and the wait. |
| `ec2 ls` | `ec2 DescribeInstances`. |
| `ecs stop` | The call of the SDK. |
| `ecs clusters`, `services`, `describe`, `tasks`, `task` | The call of the SDK. |
| `aws whoami` | `sts GetCallerIdentity`. |
| `proxy` | The key it would push, and the port. |

A command that writes your own files shows its plan:

| Command | What it shows |
|---|---|
| `aws session`, `aws switch` | The `aws sso login` command when the session has expired. Else a note that names the variables it would set. |
| `gcp session`, `gcp switch` | The `gcloud config configurations activate` command, `gcloud auth login` when the token fails, and a note that names the variables. |
| `aws logout`, `gcp logout`, `aws region` | A note that names the variables. |
| `ecs use` | A note that names the file. |
| `host add`, `host rm`, `prepare` | The plan of `--dry-run`: each change, or the script. `host rm` asks no question. |
| `shell install` | The plan of `--print`. |
| `shell uninstall` | The plan, with no question. |
| `plugin add`, `plugin rm` | A note that names the file and the SHA-256. `plugin add` does not start the program. |
| `update` | A note that names the release and the file it would replace. |
| `doctor --fix` | The report, with no fix. |

## Port forwards, tunnels, and syncs

A shown `port-forward`, `tunnel`, or `sync` runs once. The [reconnect loop](reconnects.md) and the lock are part of `ck`, so they are not in the shown command.

`--dry-run` is a different flag. On `host add`, `prepare`, and `sync` it shows the changes. `sync --dry-run --explain` shows the `rsync` command with `--dry-run` in it.

## Pass-through

Put `--explain` before the words of a [pass-through](sessions.md#run-any-program-with-the-session):

```sh
ck --explain aws s3 ls
```

A `--explain` after the words goes to the cloud tool, not to `ck`. The command needs no session.

## Not with `--export`

`--explain` with the hidden flag `--export` fails. The shell would run what `--explain` prints.

## Plugins

A plugin cloud gives its own steps, the same as EC2 and GCE. See [Plugins](../plugins.md).
