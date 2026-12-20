# ECS

`ck aws ecs` browses clusters, services, and tasks, reads logs, opens a shell in a container, forwards a port to a container, and stops a task. It finds the cluster, the service, the task, and the container for you.

## The commands

| Group | Command | What it does |
|---|---|---|
| Browse | `clusters` | List clusters. |
| Browse | `services` | List the services of a cluster. |
| Browse | `describe` | Show the status of a service. |
| Browse | `tasks` | List the running tasks of a service. `--all` adds the stopped tasks that ECS keeps. Each container has its own row. |
| Browse | `task` | Show one task. |
| Browse | `logs` | Show the logs of a container. `-f` follows the log until Ctrl+C. |
| Connect | `exec` | Run a shell or a command in a container with ECS Exec. |
| Connect | `port-forward` | Forward a local port to a port of a container. |
| Change | `stop` | Stop a task. The service starts a new task to replace it. |
| Change | `use` | Save the cluster and the service to use. |

```sh
ck aws ecs clusters
ck aws ecs services -c my-cluster
ck aws ecs describe -c my-cluster -s my-service
ck aws ecs tasks --all
ck aws ecs task --task 0123456789abcdef
```

## How `ck` finds the cluster and the service

Each command uses the first source that gives an answer:

1. The flags: `-c` and `-s`.
2. The variables `CK_ECS_CLUSTER` and `CK_ECS_SERVICE`.
3. The context that `ck aws ecs use` saved for the profile. A saved service is used only with the saved cluster.
4. The only choice: when the account has one cluster, or the cluster has one service, `ck` takes it.
5. A pick list.

Without a terminal there is no pick list. The command fails and prints the choices.

When `ck` takes a cluster or a service from a variable or from the saved context, it shows a line on the rail, such as `Using cluster my-cluster, service my-service (saved context)`.

### Save a context

```sh
ck aws ecs use my-cluster my-service
ck aws ecs use my-cluster
ck aws ecs use
```

With no cluster, a terminal shows a pick list. The context belongs to one profile. The profile is `--profile`, else `AWS_PROFILE`, else `default`. The file is `ecs-<profile>.json` in `$XDG_CONFIG_HOME/cloudkit`, else `~/.config/cloudkit`.

### The pick flags

| Flag | A bare flag |
|---|---|
| `-c`, `--cluster` | Skips the variable and the saved context. Shows a pick list of the clusters. |
| `-s`, `--service` | Skips the variable and the saved context. Shows a pick list of the services. |
| `--task` | The same as no flag: the only running task, else a pick list. |
| `--container` | The same as no flag: the only container, else a pick list. |

A bare flag is the flag with no value after it. A bare flag takes the next word as its value when that word has no dash, so give it last, or before another flag.

```sh
ck aws ecs exec -c
ck aws ecs logs -s -f
```

## Logs

```sh
ck aws ecs logs -f
ck aws ecs logs -c my-cluster -s my-service --container app
```

`ck` reads the `awslogs` options of the container from its task definition, then runs `aws logs tail` on its log stream. A container with no `awslogs` driver has no logs to read, and `ck` says so.

## Exec

```sh
ck aws ecs exec
ck aws ecs exec -c my-cluster -s my-service --container app -- ls -la /app
ck aws ecs exec --task 0123456789abcdef -- 'ps aux | head'
```

With no command, `ck` runs `bash`, and `sh` when the container has no `bash`. A command with one word after `--` goes as it is. A command with more words goes as one word for each argument, quoted for the shell of the container.

Before it connects, `ck` checks that ECS Exec is on for the task, that the exec agent runs in the container, and that `session-manager-plugin` is installed. When a check fails, `ck` prints the fix. It never runs the fix.

Rights: `ecs:ExecuteCommand` and `ecs:DescribeTasks`. The task role needs `ssmmessages:CreateControlChannel`, `ssmmessages:CreateDataChannel`, `ssmmessages:OpenControlChannel`, and `ssmmessages:OpenDataChannel`.

## Port forward

```sh
ck aws ecs port-forward --remote 8080
ck aws ecs port-forward -c my-cluster -s my-service --container app --remote 5432 --local 15432
```

`--remote` is the port in the container, and it is required. `--local` is the port on your machine, and it defaults to `--remote`. The forward starts again when the session ends. Press Ctrl+C to close it. It runs the same checks as `exec`.

For a forward to an instance, a database, or a cache, see [Port forward](port-forward.md).

## Stop a task

```sh
ck aws ecs stop --task 0123456789abcdef --wait
```

`ck` asks first. `--yes` answers yes. With no `--task`, it lists the running tasks of the cluster, and shows a pick list when there is more than one. `--reason` sets the reason that ECS records (`Stopped via CLI`). `--wait` waits until the task is `STOPPED`.

## Rights

- Browse: `ecs:ListClusters`, `ecs:ListServices`, `ecs:ListTasks`, `ecs:DescribeServices`, `ecs:DescribeTasks`, and `ecs:DescribeTaskDefinition`.
- Logs: the rights of `aws logs tail` for the log group.
- Exec: `ecs:ExecuteCommand` and `ecs:DescribeTasks`, and the four `ssmmessages` actions on the task role.
- Port forward: `ssm:StartSession` on the container target, for the document `AWS-StartPortForwardingSession`.
- Stop: `ecs:StopTask`.

## Explain it

Add `--explain` to `exec`, `logs`, or `port-forward`. The command shows the `aws` command and starts nothing. A missing part is filled in with a lookup.

- `exec` with the cluster, `--task`, and `--container` makes no cloud call.
- `stop` with the cluster and `--task` makes no cloud call. It shows a note with the AWS call.
- `port-forward` always reads the task, because its target holds the runtime ID of the container.
- `logs` always reads the task definition, because it holds the log group.
- `use` shows a note that names the file.

## More

- [Command reference](reference.md)
