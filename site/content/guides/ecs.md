# ECS containers

`ck aws ecs` finds a cluster, a service, a task, and a container for you. Each command looks in this order: the flags (`-c` and `-s`), the variables `CK_ECS_CLUSTER` and `CK_ECS_SERVICE`, the saved context of your profile, the only choice, then a list. Without a terminal there is no list: the command fails and prints the choices.

## Save a context

```sh
ck aws ecs use my-cluster my-service
```

With no arguments, `ck` shows a list. Later commands use the saved cluster and service.

## Look around

```sh
ck aws ecs clusters
ck aws ecs services -c my-cluster
ck aws ecs describe -c my-cluster -s my-service
ck aws ecs tasks
ck aws ecs task --task 0123456789abcdef
```

`tasks --all` adds the stopped tasks that ECS still keeps.

## Read logs

```sh
ck aws ecs logs -f
```

`ck` runs `aws logs tail` for the container. Press Ctrl+C to stop. A container with no `awslogs` driver has no logs to read.

## Open a shell in a container

```sh
ck aws ecs exec
ck aws ecs exec -c my-cluster -s my-service --container app -- ls -la /app
```

With no command, `ck` runs `bash`, and `sh` when the container has no `bash`. Before it connects, `ck` checks that ECS Exec is on for the task, that the exec agent runs in the container, and that `session-manager-plugin` is installed. When a check fails, `ck` prints the fix. It never runs the fix.

```text
╭  AWS  ecs exec
│
│ ✔ Checked the credentials  my-profile · us-east-1 0.90s
│ ✔ Checked ECS Exec on the task 0123456789abcdef, container app
╰ ● Running bash in app. Type exit to leave.
```

## Forward a port

```sh
ck aws ecs port-forward --remote 5432 --local 15432
```

## Stop a task

```sh
ck aws ecs stop --task 0123456789abcdef --wait
```

The service starts a new task to replace it. `ck` asks first. `--yes` answers yes.
