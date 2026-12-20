# EC2

`ck aws ec2` starts, stops, and reaches EC2 instances. It never needs an open port or a public IP: it connects over SSM.

An `<instance>` is a name (the `Name` tag) or an ID. A name that matches one instance is used at once. A name that matches two instances shows a pick list. With no instance, a terminal shows a pick list of the instances that fit the command: the stopped ones for `start`, the running ones for the others. Without a terminal, or with `-o json`, the command fails and names `ck aws ec2 ls`.

## Instances

| Command | What it does |
|---|---|
| `ls` | List instances. |
| `start [instance]` | Start an instance. |
| `stop [instance]` | Stop an instance. |
| `restart [instance]` | Reboot the OS. The host and the IP addresses stay. |
| `prepare [instance]` | Set up an instance for a tunnel. The instance owner runs it once. |

```sh
ck aws ec2 ls
ck aws ec2 ls --state running --name 'web-*'
ck aws ec2 ls --tag env=dev -o json
ck aws ec2 start my-instance --wait
ck aws ec2 stop --wait
ck aws ec2 restart my-instance --wait
```

- `ls` takes `--name` (the `Name` tag, with `*` for any text), `--state`, and `--tag k=v` (repeat for more).
- `--wait` makes `start` wait until the instance runs, `stop` wait until it stops, and `restart` wait until the status checks pass.
- `prepare` is for the [tunnel](tunnel.md). See [Prepare the instance](tunnel.md#set-up).

Rights: `ec2:DescribeInstances` for `ls`, and `ec2:StartInstances`, `ec2:StopInstances`, or `ec2:RebootInstances` for the others. `--wait` also reads the state of the instance (`ec2:DescribeInstanceStatus` for `restart --wait`).

## Connect

| Command | What it does | Page |
|---|---|---|
| `ssh [instance]` | Open an SSM shell, or run one command. | below |
| `port-forward [instance]` | Forward a local port to the instance, a host behind it, an RDS database, or an ElastiCache cache. | [Port forward](port-forward.md) |
| `tunnel [ssh-host]` | Send a port of the instance to your machine, with `ssh -R` over SSM. | [Tunnel](tunnel.md) |
| `proxy <instance> <port>` | The `ProxyCommand` of a host entry. `ssh` runs it, and a person does not. | [Sync](sync.md) |

### ssh

```sh
ck aws ec2 ssh my-instance
ck aws ec2 ssh i-0123456789abcdef0 -- df -h
```

This opens an SSM shell. It uses no SSH, so it needs no host entry and no key. The OS user comes from the Run As setting of Session Manager, not from `ck`. Words after `--` are one command, which runs on the instance through the SSM document `AWS-StartInteractiveCommand`.

Rights: `ssm:StartSession` on the instance and on the document. You need the Session Manager plugin on your machine.

## Files

| Command | What it does | Page |
|---|---|---|
| `sync <src> <dst>` | Copy files with `rsync` over SSM. | [Sync](sync.md) |

```sh
ck aws ec2 sync ./site/ my-host:/var/www/site
```

`ck sync` does the same, and also works for GCE host entries.

## Setup

The `host` group writes and removes the host entries that `sync` and `tunnel` read.

| Command | What it does |
|---|---|
| `host add [instance]` | Make the key and the host entry. |
| `host ls` | List your EC2 host entries. The columns are `HOST`, `INSTANCE`, `USER`, and `KIND`. |
| `host rm [host]` | Delete the host entry and its key. |

```sh
ck aws ec2 host add my-instance --profile my-profile --region us-east-1
ck aws ec2 host add --tunnel my-instance --port 8080
ck aws ec2 host ls
ck aws ec2 host rm ec2-sync
```

- `host add` makes an entry named `ec2-sync` for a sync, or `ec2-tunnel` with `--tunnel`. `--host` sets another name.
- `host add` writes the entry to `~/.config/cloudkit/ssh_config` and the key to `~/.ssh/cloudkit/<host>`. It asks before it adds one `Include` line at the top of `~/.ssh/config`. It changes no other line.
- `--dry-run` shows each change and changes nothing.
- `host rm` asks first. `--yes` skips the question.

`KIND` is `tunnel` for an entry with a `RemoteForward`, and `sync` for the rest.

## Explain it

Add `--explain` to any command. It changes nothing and starts no tool. `ssh` and `port-forward` show the `aws ssm start-session` command. `start`, `stop`, and `restart` show a note with the AWS call and the wait. `host add`, `host rm`, and `prepare` show their plan.

A full command makes no cloud call. A name such as `my-instance` makes `ck` look up the ID, because the ID goes into the shown command.

## More

- [Login and sessions](login.md)
- [Command reference](reference.md)
