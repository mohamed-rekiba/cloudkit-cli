# Cloud Kit

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/diagrams/overview-dark.svg">
  <img alt="Cloud Kit in one picture: your machine, ck, the system tools, and the two clouds" src="docs/diagrams/overview.svg">
</picture>

Cloud Kit is one Go program, `ck`, for work on AWS and Google Cloud from a terminal. It handles sessions, instances, containers, port forwards, tunnels, and file syncs. It runs on Linux, macOS, and Windows.

**Why.** A task in the cloud is often a chain of long commands: an SSO login, a profile, a lookup of an instance ID, then an SSM session with JSON parameters. `ck` makes each chain one short command. It finds an instance by name, logs in when the credentials end, and opens the tunnel again when the link drops. It runs the AWS CLI, `gcloud`, `ssh`, and `rsync` for you, and it does not replace them.

**When to use it.** Use `ck` when you work in many AWS accounts or Google Cloud projects, and each day you open shells, forward ports, or copy files to instances. Do not use it to create or change infrastructure: use Terraform or the console. `ck aws exec` and `ck gcp exec` run a program, such as Terraform, with the session of your terminal.

**How to start.** Install `ck`, then run `ck aws session` or `ck gcp session`. The steps are below.

Full guides are on the site: <https://mohamed-rekiba.github.io/cloudkit-cli/>.

## Install

Pick one way.

```sh
brew install --cask mohamed-rekiba/tap/cloudkit                            # macOS and Linux
curl -fsSL https://mohamed-rekiba.github.io/cloudkit-cli/install.sh | sh   # macOS and Linux
go install github.com/mohamed-rekiba/cloudkit-cli/cmd/ck@latest            # from source
```

```powershell
irm https://mohamed-rekiba.github.io/cloudkit-cli/install.ps1 | iex        # Windows
```

An install script fetches the archive for your OS and CPU from the latest [release](https://github.com/mohamed-rekiba/cloudkit-cli/releases). It compares the archive with `checksums.txt` before it installs anything. It writes `ck` to `~/.local/bin`, or to `%LOCALAPPDATA%\Programs\cloudkit\bin` on Windows. Set `CK_VERSION` to pick a version and `CK_INSTALL_DIR` to pick the folder. A build from `go install` has the version `dev`. To update later, run `ck update`.

## First steps

1. Install the tools that your cloud needs: the AWS CLI v2 and the Session Manager plugin for AWS, `gcloud` for Google Cloud, and OpenSSH and `rsync` for `sync`, tunnels, and host entries. Run `ck doctor`. It lists each missing tool and the fix.

2. Load `ck` in your shell. The install scripts offer to do this.

   ```sh
   ck shell install
   ```

   The command adds a short block between two marker comments to your startup file. The block loads the prompt hook and the tab completion. [docs/sessions.md](docs/sessions.md) explains both.

3. Open a new terminal and start a session.

   ```sh
   ck aws session      # pick an SSO profile, log in, and set this terminal to it
   ck aws ec2 ls       # list the instances of that account
   ```

   For Google Cloud, run `ck gcp session`, then `ck gcp gce ls`.

## Commands

Run `ck --help` or `ck <command> --help` for the list at any level.

| Area | Commands |
|---|---|
| `ck` | `doctor`, `sync`, `shell install`, `shell uninstall`, `completion`, `plugin`, `update`, `version` |
| `ck aws` | `session`, `switch`, `login`, `logout`, `region`, `whoami`, `exec` |
| `ck aws ec2` | `ls`, `start`, `stop`, `restart`, `prepare`, `ssh`, `port-forward`, `tunnel`, `sync`, `host` |
| `ck aws ecs` | `use`, `clusters`, `services`, `describe`, `tasks`, `task`, `exec`, `logs`, `port-forward`, `stop` |
| `ck gcp` | `session`, `switch`, `logout`, `exec` |
| `ck gcp gce` | `ls`, `start`, `stop`, `restart`, `ssh`, `port-forward`, `tunnel`, `sync`, `host` |
| `ck gcp mig` | `ls`, `describe`, `instances`, `resize`, `restart`, `recreate` |

Examples:

```sh
ck aws ec2 ssh my-instance                         # an SSM shell on the instance
ck aws ec2 ssh my-instance -- uptime               # one command over SSM
ck aws ec2 port-forward my-instance --remote 5432  # localhost:5432 to port 5432 on the instance
ck aws ecs use my-cluster my-service               # save the cluster and the service for this profile
ck aws ecs exec                                    # a shell in a container of the saved service
ck gcp gce ssh my-instance --iap                   # SSH through IAP
ck gcp mig restart my-group --wait                 # restart a group, and wait until it is stable
ck sync ./app/ my-host:/srv/app/                   # rsync to an instance of either cloud
```

A command that stops, restarts, replaces, or resizes something asks first. `--yes` answers yes to each question. `-o json` prints JSON on stdout.

## Read more

- [docs/README.md](docs/README.md): the index of the docs.
- [docs/commands.md](docs/commands.md): each command, flag, and environment variable.
- [docs/architecture.md](docs/architecture.md): the layers of the code.
- [docs/ec2-tunnel.md](docs/ec2-tunnel.md): send API traffic from an instance to your laptop.
- [CONTRIBUTING.md](CONTRIBUTING.md): how to change the code.
- [SECURITY.md](SECURITY.md): how to report a vulnerability.

## License

[MIT](LICENSE)
