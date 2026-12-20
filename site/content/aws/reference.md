# Command reference

Every command of `ck aws`. Run `ck aws <command> --help` for the help text of one command.

## Flags of every command

| Flag | What it does |
|---|---|
| `--profile` | The profile. The default is the host entry, or the session of the terminal. |
| `--region` | The region. The default is the host entry, or the session of the terminal. |
| `--explain` | Change nothing, and show what the command would do. |
| `-o` | The output format: `table` (default) or `json`. |
| `--timeout` | The time limit for each short call (`30s`). |
| `--verbose` | Log each system tool call to stderr. |
| `--yes` | Answer yes to every question. |

A command that takes a name shows a pick list when you give none, in a terminal. Without a terminal, or with `-o json`, it fails and names the command that lists the choices.

Any other `ck aws <words>` goes to the `aws` tool with your session. See [Login and sessions](login.md).

## Sessions

### session

Pick an SSO profile, sign in when the login has expired, and set the terminal to it.

```text
ck aws session [profile]
```

```sh
ck aws session
ck aws session my-profile --region us-east-1
```

### switch

Pick any profile, sign in when needed, and set the terminal to it.

```text
ck aws switch [profile]
```

```sh
ck aws switch my-profile
```

### login

Run `aws sso login` for the SSO profile at the root of the chain. It changes no variable.

```text
ck aws login [profile]
```

```sh
ck aws login my-profile
```

### region

Change the region of this terminal.

```text
ck aws region <name>
```

```sh
ck aws region eu-west-1
```

### whoami

Show the account, the role, and the time left. It never signs in.

```text
ck aws whoami
```

```sh
ck aws whoami
```

### logout

Clear the AWS variables of this terminal.

```text
ck aws logout
```

```sh
ck aws logout
```

### exec

Run a program with the variables of the session. The exit code is the one of the program.

```text
ck aws exec -- <program>
```

```sh
ck aws exec -- terraform plan
```

## EC2

See [EC2](ec2.md).

### ec2 ls

List instances.

```text
ck aws ec2 ls
```

| Flag | What it does |
|---|---|
| `--name` | Only instances whose `Name` tag matches, with `*` for any text. |
| `--state` | Only instances in this state, such as `running` or `stopped`. |
| `--tag` | Only instances with this tag, as `k=v`. Repeat for more. |

```sh
ck aws ec2 ls --state running
ck aws ec2 ls --tag env=dev -o json
```

### ec2 start

Start an instance.

```text
ck aws ec2 start [instance]
```

| Flag | What it does |
|---|---|
| `--wait` | Wait until the instance runs. |

```sh
ck aws ec2 start my-instance --wait
```

### ec2 stop

Stop an instance.

```text
ck aws ec2 stop [instance]
```

| Flag | What it does |
|---|---|
| `--wait` | Wait until the instance stops. |

```sh
ck aws ec2 stop my-instance --wait
```

### ec2 restart

Reboot the OS of an instance. The host and the IP addresses stay.

```text
ck aws ec2 restart [instance]
```

| Flag | What it does |
|---|---|
| `--wait` | Wait until the status checks pass. |

```sh
ck aws ec2 restart my-instance --wait
```

### ec2 prepare

Set up an instance for a tunnel. The instance owner runs it once. See [Tunnel](tunnel.md).

```text
ck aws ec2 prepare [instance]
```

| Flag | What it does |
|---|---|
| `--dry-run` | Print the script, and change nothing. |
| `--port` | The one port that the tunnel user may listen on (`8080`). |
| `--tunnel-user` | The OS user that opens tunnels (`tunnel`). |

```sh
ck aws ec2 prepare my-instance --dry-run
ck aws ec2 prepare my-instance --port 8080 --yes
```

### ec2 ssh

Open an SSM shell, or run one command. It needs no host entry and no key.

```text
ck aws ec2 ssh [instance] [-- <command>]
```

```sh
ck aws ec2 ssh my-instance
ck aws ec2 ssh my-instance -- df -h
```

### ec2 port-forward

Forward a local port to the instance, a host behind it, an RDS database, or an ElastiCache cache. See [Port forward](port-forward.md).

```text
ck aws ec2 port-forward [instance]
```

| Flag | What it does |
|---|---|
| `--remote` | The port on the instance, or on `--host`. Required without `--rds` or `--cache`. |
| `--local` | The port on this machine. The default is `--remote`, or the port of the database or cache. |
| `--host` | A host that the instance can reach, such as a database endpoint. |
| `--rds` | The name of an RDS DB instance or cluster. A bare `--rds` shows a pick list. |
| `--cache` | The name of an ElastiCache cache. A bare `--cache` shows a pick list. |

```sh
ck aws ec2 port-forward my-instance --remote 8080
ck aws ec2 port-forward my-instance --rds my-db --local 15432
ck aws ec2 port-forward my-instance --cache my-cache --local 16379
```

### ec2 tunnel

Open the `RemoteForward` of a host entry over SSM, and reconnect when the link drops. The default entry is `ec2-tunnel`. See [Tunnel](tunnel.md).

```text
ck aws ec2 tunnel [ssh-host]
```

```sh
ck aws ec2 tunnel
ck aws ec2 tunnel my-host --profile my-profile
```

### ec2 proxy

The `ProxyCommand` of a host entry. `ssh` runs it, and a person does not. It pushes your public key with EC2 Instance Connect, then opens an SSM session.

```text
ck aws ec2 proxy <instance> <port>
```

| Flag | What it does |
|---|---|
| `--key` | The public key file to push. |
| `--user` | The OS user that the key is for. `ssh` fills it with `%r`. |

```sh
ProxyCommand ck aws ec2 proxy %h %p --user %r --key ~/.ssh/cloudkit/ec2-sync.pub --profile my-profile
```

### ec2 sync

Copy files with `rsync` over SSM. See [Sync](sync.md).

```text
ck aws ec2 sync <src> <dst>
```

| Flag | What it does |
|---|---|
| `--delete` | Delete files in the destination that the source does not have. |
| `--direct` | Between two instances: run `rsync` on the first. |
| `--dry-run` | Show what would change, and change nothing. |
| `--exclude` | Skip files that match the pattern. Repeat for more. |
| `--via` | With `--direct`: `private` (default) or `public`. |
| `--watch` | Run again every 5 seconds until Ctrl+C. Not for two instances. |

```sh
ck aws ec2 sync ./site/ my-host:/var/www/site
ck aws ec2 sync my-host:/var/log/app ./logs
```

### ec2 host add

Make the key and the host entry for a sync, or for a tunnel with `--tunnel`.

```text
ck aws ec2 host add [instance]
```

| Flag | What it does |
|---|---|
| `--tunnel` | Make an entry for a tunnel, with a `RemoteForward`. |
| `--port` | With `--tunnel`: the port to forward (`8080`). |
| `--host` | The `Host` name of the entry and the key (`ec2-sync`, or `ec2-tunnel` with `--tunnel`). |
| `--user` | The OS user on the instance (`ec2-user`, or `tunnel` with `--tunnel`). |
| `--dry-run` | Show each change, and change nothing. |

```sh
ck aws ec2 host add my-instance --profile my-profile --region us-east-1
ck aws ec2 host add --tunnel my-instance --port 8080
```

### ec2 host ls

List the EC2 host entries. The columns are `HOST`, `INSTANCE`, `USER`, and `KIND`.

```text
ck aws ec2 host ls
```

```sh
ck aws ec2 host ls
ck aws ec2 host ls -o json
```

### ec2 host rm

Delete the host entry and its key. It asks first.

```text
ck aws ec2 host rm [host]
```

```sh
ck aws ec2 host rm ec2-tunnel
```

## ECS

See [ECS](ecs.md). The commands that take a cluster and a service use `-c`, `-s`, `CK_ECS_CLUSTER`, `CK_ECS_SERVICE`, the saved context, the only choice, then a pick list.

### ecs clusters

List clusters.

```text
ck aws ecs clusters
```

```sh
ck aws ecs clusters
```

### ecs services

List the services of a cluster.

```text
ck aws ecs services
```

| Flag | What it does |
|---|---|
| `-c, --cluster` | The cluster. A bare `-c` shows a pick list. |

```sh
ck aws ecs services -c my-cluster
```

### ecs describe

Show the status of a service.

```text
ck aws ecs describe
```

| Flag | What it does |
|---|---|
| `-c, --cluster` | The cluster. A bare `-c` shows a pick list. |
| `-s, --service` | The service. A bare `-s` shows a pick list. |

```sh
ck aws ecs describe -c my-cluster -s my-service
```

### ecs tasks

List the running tasks of a service. Each container has its own row.

```text
ck aws ecs tasks
```

| Flag | What it does |
|---|---|
| `-c, --cluster` | The cluster. A bare `-c` shows a pick list. |
| `-s, --service` | The service. A bare `-s` shows a pick list. |
| `--all` | Add the stopped tasks that ECS still keeps. |

```sh
ck aws ecs tasks --all
```

### ecs task

Show one task.

```text
ck aws ecs task
```

| Flag | What it does |
|---|---|
| `-c, --cluster` | The cluster. A bare `-c` shows a pick list. |
| `--task` | The task ID. The default is the only running task, else a pick list. |

```sh
ck aws ecs task --task 0123456789abcdef
```

### ecs logs

Show the logs of a container with `aws logs tail`.

```text
ck aws ecs logs
```

| Flag | What it does |
|---|---|
| `-c, --cluster` | The cluster. A bare `-c` shows a pick list. |
| `-s, --service` | The service. A bare `-s` shows a pick list. |
| `--task` | The task ID. The default is the only running task, else a pick list. |
| `--container` | The container name. The default is the only container, else a pick list. |
| `-f, --follow` | Follow the log until Ctrl+C. |

```sh
ck aws ecs logs -f
```

### ecs exec

Run a shell, or a command, in a container with ECS Exec. With no command it runs `bash`, and `sh` when the container has no `bash`.

```text
ck aws ecs exec [-- <command>]
```

| Flag | What it does |
|---|---|
| `-c, --cluster` | The cluster. A bare `-c` shows a pick list. |
| `-s, --service` | The service. A bare `-s` shows a pick list. |
| `--task` | The task ID. The default is the only running task, else a pick list. |
| `--container` | The container name. The default is the only container, else a pick list. |

```sh
ck aws ecs exec
ck aws ecs exec -c my-cluster -s my-service --container app -- ls -la /app
```

### ecs port-forward

Forward a local port to a port of a container.

```text
ck aws ecs port-forward
```

| Flag | What it does |
|---|---|
| `-c, --cluster` | The cluster. A bare `-c` shows a pick list. |
| `-s, --service` | The service. A bare `-s` shows a pick list. |
| `--task` | The task ID. The default is the only running task, else a pick list. |
| `--container` | The container name. The default is the only container, else a pick list. |
| `--remote` | The port in the container. Required. |
| `--local` | The port on this machine. The default is `--remote`. |

```sh
ck aws ecs port-forward --remote 8080
ck aws ecs port-forward --remote 5432 --local 15432
```

### ecs stop

Stop a task. The service starts a new task to replace it. It asks first.

```text
ck aws ecs stop
```

| Flag | What it does |
|---|---|
| `-c, --cluster` | The cluster. A bare `-c` shows a pick list. |
| `--task` | The task ID. The default is the only running task, else a pick list. |
| `--reason` | The reason that ECS records (`Stopped via CLI`). |
| `--wait` | Wait until the task is `STOPPED`. |

```sh
ck aws ecs stop --task 0123456789abcdef --wait
```

### ecs use

Save the cluster and the service for the profile.

```text
ck aws ecs use [cluster] [service]
```

```sh
ck aws ecs use my-cluster my-service
ck aws ecs use
```
