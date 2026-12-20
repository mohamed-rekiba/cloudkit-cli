# Commands

Every command that you run, grouped by cloud, with one example. Run `ck <command> --help` for the flags of a command.

In a usage line, `<name>` is required and `[name]` is optional. An `<instance>` is a name or an ID.

## All commands

Every command takes these flags:

| Flag | What it does |
|---|---|
| `-o`, `--output` | `table` (the default) or `json`. Data goes to stdout. |
| `--explain` | Show what the command would do, and change nothing. The native command goes to stdout. |
| `--timeout` | The time limit of each short call (`30s`). |
| `--verbose` | Log each system tool call to stderr. |
| `--yes` | Answer yes to every question. |

Every `ck aws` command takes `--profile` and `--region`. Every `ck gcp` command takes `--project` and `--zone`.

## Top level

| Command | What it does | Example |
|---|---|---|
| `ck sync <src> <dst>` | Copy files with `rsync`, to or from an instance, or between two. | `ck sync ./site/ my-host:/var/www/site` |
| `ck doctor` | Check the system tools and the sign-in to each cloud. | `ck doctor --host my-host --remote` |
| `ck shell install [shell]` | Load `ck` in your shell. | `ck shell install zsh` |
| `ck shell uninstall [shell]` | Remove the startup line and the shell file. | `ck shell uninstall` |
| `ck completion <shell>` | Print the completion script. | `source <(ck completion zsh)` |
| `ck plugin add <file>` | Add a cloud plugin. | `ck plugin add ./ck-cloud-my-cloud` |
| `ck plugin ls` | List the plugins and check their programs. | `ck plugin ls` |
| `ck plugin rm [name]` | Remove a plugin. | `ck plugin rm my-cloud` |
| `ck update` | Install the latest release. | `ck update --check` |
| `ck version` | Print the version and the build. | `ck version` |

## AWS sessions

| Command | What it does | Example |
|---|---|---|
| `ck aws session [profile]` | Pick an SSO profile, log in, and set the terminal. | `ck aws session my-profile` |
| `ck aws switch [profile]` | Pick any profile and set the terminal. | `ck aws switch my-profile` |
| `ck aws login [profile]` | Run `aws sso login`. | `ck aws login my-profile` |
| `ck aws logout` | Clear the AWS variables of the terminal. | `ck aws logout` |
| `ck aws region <name>` | Change the region of the terminal. | `ck aws region us-east-1` |
| `ck aws whoami` | Show the account, the role, and the time left. | `ck aws whoami` |
| `ck aws exec -- <program>` | Run a program with the session. | `ck aws exec -- terraform plan` |
| `ck aws <command>` | Run `aws <command>` with the session. | `ck aws s3 ls` |

## AWS EC2

| Command | What it does | Example |
|---|---|---|
| `ck aws ec2 ls` | List instances. Flags: `--name`, `--state`, `--tag`. | `ck aws ec2 ls --state running --name 'web-*'` |
| `ck aws ec2 start [instance]` | Start an instance. | `ck aws ec2 start my-instance --wait` |
| `ck aws ec2 stop [instance]` | Stop an instance. It asks first. | `ck aws ec2 stop my-instance --wait` |
| `ck aws ec2 restart [instance]` | Reboot the OS. It asks first. | `ck aws ec2 restart my-instance --wait` |
| `ck aws ec2 ssh [instance]` | Open an SSM shell, or run one command after `--`. | `ck aws ec2 ssh my-instance -- df -h` |
| `ck aws ec2 port-forward [instance]` | Forward a local port over SSM. | `ck aws ec2 port-forward my-instance --rds my-db --local 15432` |
| `ck aws ec2 tunnel [ssh-host]` | Open the reverse tunnel of a host entry. | `ck aws ec2 tunnel my-host` |
| `ck aws ec2 sync <src> <dst>` | `ck sync` for EC2 host entries. | `ck aws ec2 sync --watch ./app/ my-host:app` |
| `ck aws ec2 prepare [instance]` | Prepare an instance for a tunnel. The owner runs it once. | `ck aws ec2 prepare my-instance --dry-run` |
| `ck aws ec2 host add [instance]` | Write a host entry. | `ck aws ec2 host add --tunnel my-instance --port 8080` |
| `ck aws ec2 host ls` | List the host entries. | `ck aws ec2 host ls` |
| `ck aws ec2 host rm [host]` | Remove a host entry. | `ck aws ec2 host rm ec2-tunnel` |

## AWS ECS

| Command | What it does | Example |
|---|---|---|
| `ck aws ecs use [cluster] [service]` | Save the cluster and the service. | `ck aws ecs use my-cluster my-service` |
| `ck aws ecs clusters` | List clusters. | `ck aws ecs clusters` |
| `ck aws ecs services` | List the services of a cluster. | `ck aws ecs services -c my-cluster` |
| `ck aws ecs describe` | Show the status of a service. | `ck aws ecs describe -c my-cluster -s my-service` |
| `ck aws ecs tasks` | List the tasks of a service. | `ck aws ecs tasks --all` |
| `ck aws ecs task` | Show one task. | `ck aws ecs task --task 0123456789abcdef` |
| `ck aws ecs logs` | Show the logs of a container. | `ck aws ecs logs -f` |
| `ck aws ecs exec` | Run a shell or a command in a container. | `ck aws ecs exec -- ls -la /app` |
| `ck aws ecs port-forward` | Forward a local port to a container. | `ck aws ecs port-forward --remote 5432 --local 15432` |
| `ck aws ecs stop` | Stop a task. It asks first. | `ck aws ecs stop --task 0123456789abcdef --wait` |

## Google Cloud sessions

| Command | What it does | Example |
|---|---|---|
| `ck gcp session [configuration]` | Pick a configuration, activate it, and log in. | `ck gcp session my-config` |
| `ck gcp switch [configuration]` | Pick a configuration. It never logs in. | `ck gcp switch my-config` |
| `ck gcp logout` | Clear the gcloud variables of the terminal. | `ck gcp logout` |
| `ck gcp exec -- <program>` | Run a program with the session. | `ck gcp exec -- terraform plan` |
| `ck gcp <command>` | Run `gcloud <command>` with the session. | `ck gcp compute zones list` |

## Google Cloud GCE

| Command | What it does | Example |
|---|---|---|
| `ck gcp gce ls` | List instances. Flags: `--label`, `--name`, `--state`. | `ck gcp gce ls --state running --label env=dev` |
| `ck gcp gce start [instance]` | Start an instance. | `ck gcp gce start my-instance --wait` |
| `ck gcp gce stop [instance]` | Stop an instance. It asks first. | `ck gcp gce stop my-instance --wait` |
| `ck gcp gce restart [instance]` | Reset an instance, like a power cut. It asks first. | `ck gcp gce restart my-instance` |
| `ck gcp gce ssh [instance]` | Open SSH, with `--iap` through IAP. | `ck gcp gce ssh my-instance --iap --zone us-central1-a` |
| `ck gcp gce port-forward [instance]` | Forward a local port through IAP. | `ck gcp gce port-forward my-instance --remote 5432 --local 15432` |
| `ck gcp gce tunnel [ssh-host]` | Open the reverse tunnel of a host entry. | `ck gcp gce tunnel my-host` |
| `ck gcp gce sync <src> <dst>` | `ck sync` for GCE host entries. | `ck gcp gce sync ./site/ my-host:/var/www/site` |
| `ck gcp gce host add [instance]` | Write a host entry. | `ck gcp gce host add --tunnel my-instance` |
| `ck gcp gce host ls` | List the host entries. | `ck gcp gce host ls` |
| `ck gcp gce host rm [host]` | Remove a host entry. | `ck gcp gce host rm gce-tunnel` |

## Google Cloud MIG

| Command | What it does | Example |
|---|---|---|
| `ck gcp mig ls` | List managed instance groups. | `ck gcp mig ls` |
| `ck gcp mig describe [group]` | Show a group. | `ck gcp mig describe my-group -o json` |
| `ck gcp mig instances [group]` | List the instances of a group. | `ck gcp mig instances my-group` |
| `ck gcp mig resize [group] <size>` | Change the target size. It asks first. | `ck gcp mig resize my-group 5 --wait` |
| `ck gcp mig restart [group]` | Restart the instances. It asks first. | `ck gcp mig restart my-group --wait` |
| `ck gcp mig recreate [group]` | Replace the instances. It asks first. | `ck gcp mig recreate my-group --wait` |

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Success. A tunnel, a port forward, and `sync --watch` end with 0 when you press Ctrl+C. |
| 1 | An error of the user or of the setup: a missing tool, a name that matches nothing, an answer of no. |
| The code of a tool | A system tool failed, for example in `ck aws exec` and the pass-through. |
| 130 | You pressed Ctrl+C, or the process got `SIGTERM`. |

## Color and plain output

`ck` draws color and the line down the left side on a terminal. It turns them off when the stream is not a terminal, when `NO_COLOR` is set, when `TERM=dumb`, and with `-o json`.
