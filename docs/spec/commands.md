# Commands

cloudkit has one command tree, cloud first. Each table maps a command to its form in the Bash version. **New** marks a command that the Bash version does not have.

## Rules for all commands

- **Output.** A table goes to stdout by default, and `-o json` gives JSON. Progress, warnings, and prompts go to stderr, so JSON on stdout stays clean.
- **Destructive commands.** They ask first. The global `--yes` skips the question.
- **Debug.** The global `--verbose` logs each system tool call to stderr before it runs.
- **Timeout.** The global `--timeout` sets the limit for each short call, 30 seconds by default. See [behaviour.md](behaviour.md).
- **Target flags.** AWS commands take `--profile` and `--region`. GCP commands take `--project` and `--zone`.
- **Wait.** These commands take `--wait`, and no others: `ec2 start`, `ec2 stop`, `ec2 restart`, `ecs stop`, `gce start`, `gce stop`, `gce restart`, `mig recreate`, `mig restart`, and `mig resize`.
- **Lookup.** An instance is a name or an ID. A cluster and a service come from flags, then environment variables, then the saved context, then an auto-pick when there is one choice, then a list. With no argument, or with two matches, the command shows a list. Without a terminal, there is no list: the command fails and prints the choices.

## Global

| Command | Bash version | What it does |
|---|---|---|
| `cloudkit doctor [--host <ssh-host>] [--remote]` | none | Runs every tool check and the credential checks. `--host` checks one SSH host entry. `--remote` also checks that `rsync` is on the instance. |
| `cloudkit version` | none | Prints the version, the commit, and the build date |
| `cloudkit shell-init [bash\|zsh]` | `source main.sh` | Prints the shell functions and the optional short aliases, such as `ec2` for `cloudkit aws ec2` |
| `cloudkit completion bash\|zsh\|fish` | none | **New.** Prints shell completion. It completes instances, clusters, and services with live calls, with no cache. |

## `cloudkit aws`

| Command | Bash version | What it does |
|---|---|---|
| `aws session` | `aws_session` | Shows a searchable profile list, logs in when needed, shows the account table, sets the prompt, and warns when the credentials expire soon |
| `aws switch` | `aws_switch` | Changes to another profile of any type, including `source_profile` chains |
| `aws logout` | `aws_logout` | Clears the AWS variables and restores the prompt |
| `aws login [profile]` | `sso_login` alias | Runs `aws sso login` |
| `aws whoami` | none | **New.** Shows the account, role, profile, region, and the time left on the credentials |
| `aws region <name>` | none | **New.** Changes the region in this shell and the prompt |

## `cloudkit aws ec2`

| Command | Bash version | What it does |
|---|---|---|
| `ec2 ls [--state running\|stopped] [--name <pattern>] [--tag k=v]` | `ec2 ls`, `ls-running`, `ls-stopped` | Shows a table of name, ID, state, type, private IP, public IP, zone, and age |
| `ec2 start <instance> [--wait]` | `ec2 start` | Starts the instance |
| `ec2 stop <instance> [--wait]` | `ec2 stop` | Stops the instance. Destructive. |
| `ec2 restart <instance> [--wait]` | `ec2 restart` | Reboots the OS. The instance keeps its host and IPs. Destructive. |
| `ec2 session [instance]` | `ec2 session` | Opens an SSM shell |
| `ec2 port-forward <instance> --remote <port> [--local <port>] [--host <host>]` | `ec2 port-forward <remote> <local> <instance> [host]` | Forwards a port over SSM, to the instance or to `--host` through it. `--local` defaults to `--remote`. Runs in the reconnect loop. The arguments are named flags, which breaks the Bash form. |
| `ec2 port-forward <instance> --rds <name> [--local <port>]` | none | **New.** Finds the RDS endpoint and port by name, then forwards to it |
| `ec2 tunnel [ssh-host]` | `ec2 tunnel` | Opens a tunnel. The default SSH host entry is `ec2-tunnel`. |
| `ec2 sync [--watch] [--delete] [--dry-run] [--exclude <pattern>] <source> <destination>` | `ec2 sync`, `ec2 upload` | Runs a sync. One path is `<ssh-host>:<path>`. It needs an SSH host entry, a key the instance accepts, and `rsync` on the instance. |

## `cloudkit aws ecs`

The cluster and the service come from the lookup.

| Command | Bash version | What it does |
|---|---|---|
| `ecs use <cluster> [service]` | none | **New.** Writes the saved context for the current profile |
| `ecs clusters` | `ecs clusters` | Lists clusters |
| `ecs services [-c <cluster>]` | `ecs services <cluster>` | Lists services |
| `ecs describe [-c] [-s <service>]` | `ecs describe <cluster> <service>` | Shows the service status, the running and desired counts, and the task definition |
| `ecs tasks [-c] [-s] [--all]` | `ecs tasks`, `ecs service-tasks` | Lists running tasks, or all with `--all`. Shows every container. |
| `ecs task [-c] [--task <id>]` | `ecs task-info` | Shows one task |
| `ecs exec [-c] [-s] [--task <id>] [--container <name>] [-- <command>]` | `ecs exec`, `ecs exec-running` | Runs a shell or a command in a container. Picks the task and the container when there is one choice. Runs `bash`, else `sh`. Checks ECS Exec first, and prints the fix when a check fails. |
| `ecs logs [-c] [-s] [--task <id>] [-f]` | `ecs logs` (prints no logs) | Reads the `awslogs` settings from the task definition and shows the logs with `aws logs tail`. `-f` follows. |
| `ecs stop [-c] [--task <id>] [--reason <text>] [--wait]` | `ecs stop <cluster> <task> [reason]` | Stops a task. `--reason` defaults to "Stopped via CLI". Destructive. |
| `ecs port-forward [-c] [-s] [--task <id>] --remote <port> [--local <port>]` | none | **New.** Forwards a port from a container over SSM |

### Checks before `ecs exec`

| Check | Message when it fails |
|---|---|
| Exec is on for the task | Exec is off. The message prints the `aws ecs update-service` command that turns it on, with a new deployment. |
| The exec agent runs in the container | The agent is not running yet, or the task role lacks the `ssmmessages` permissions |
| `session-manager-plugin` is installed | The message of its tool check |

cloudkit never runs the fix. It prints the command.

## `cloudkit gcp`

| Command | Bash version | What it does |
|---|---|---|
| `gcp session` | `gcloud_session` | Shows the configuration list, logs in when needed, shows the table, and sets the prompt |
| `gcp switch` | `gcloud_switch` | Changes to another configuration |
| `gcp logout` | `gcloud_logout` | Clears the GCP variables and restores the prompt |

## `cloudkit gcp gce`

cloudkit finds the zone from the instance name, unless the command has `--zone`.

| Command | Bash version | What it does |
|---|---|---|
| `gce ls [--state] [--name <regex>] [--label k=v]` | `gce ls [--filter <regex>]` | Shows the same columns as `ec2 ls`. `--name` is a regex on the name, as `--filter` is today. |
| `gce ssh <instance> [--iap] [-- <command>]` | `gce ssh <instance> [--zone] [command]` | Opens SSH, through IAP with `--iap` |
| `gce scp <source> <destination> [--iap]` | `gce scp <src> <dst> [--zone]` | Copies files with `gcloud compute scp`. It needs no SSH host entry. |
| `gce port-forward <instance> --remote <port> [--local <port>]` | none | **New.** Forwards a port through IAP, in the reconnect loop |
| `gce tunnel [ssh-host]` | none | **New.** Opens a tunnel through IAP |
| `gce sync [options] <source> <destination>` | none | **New.** Runs a sync through IAP, with the options of `ec2 sync` |
| `gce start <instance> [--wait]` | none | **New.** Starts the instance |
| `gce stop <instance> [--wait]` | none | **New.** Stops the instance. Destructive. |
| `gce restart <instance> [--wait]` | none | **New.** Resets the instance hard, like a power cut. The help text says so. Destructive. |

## `cloudkit gcp mig`

Regional and zonal groups both work. cloudkit finds the location from the group name, unless the command has `--region` or `--zone`.

| Command | Bash version | What it does |
|---|---|---|
| `mig list [--region <r>]` | `gce-ig list [--region <r>]` | Lists managed instance groups |
| `mig describe <group>` | `gce-ig describe <group> --region <r>` | Shows the group |
| `mig recreate <group> [--wait]` | `gce-ig recreate` | Replaces the instances, one batch at a time. Destructive. |
| `mig restart <group> [--wait]` | `gce-ig restart` | Restarts the instances, one batch at a time. Destructive. |
| `mig instances <group>` | none | **New.** Lists the instances with their state and health |
| `mig resize <group> <size> [--wait]` | none | **New.** Changes the size. Destructive. |

`--wait` on `mig` runs `gcloud compute instance-groups managed wait-until <group> --stable`, with `--region` or `--zone`.

## SSH host entries

`tunnel` and `sync` read an SSH host entry. A tunnel needs `RemoteForward`, and a sync does not. The same instance can have one entry of each kind, with different `Host` names.

AWS, over SSM:

```sshconfig
Host ec2-tunnel
    HostName i-0123456789abcdef0
    User ec2-user
    IdentityFile ~/.ssh/id_ed25519
    RemoteForward 0.0.0.0:8080 localhost:8080
    ServerAliveInterval 30
    ExitOnForwardFailure yes
    ProxyCommand sh -c "aws ssm start-session --target %h --document-name AWS-StartSSHSession --parameters 'portNumber=%p' --region us-east-1 --profile my-profile"
```

GCP, over IAP:

```sshconfig
Host gce-dev
    HostName my-instance
    User my-user
    IdentityFile ~/.ssh/google_compute_engine
    RemoteForward 0.0.0.0:8080 localhost:8080
    ProxyCommand gcloud compute start-iap-tunnel %h 22 --listen-on-stdin --project my-project --zone us-central1-a
```

A sync runs `rsync` on the instance, so its key must be able to run commands. The restricted key in [`../ec2-tunnel/README.md`](../ec2-tunnel/README.md) cannot.
