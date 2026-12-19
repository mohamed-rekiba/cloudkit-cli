# Docs

Cloud Kit is a command line tool, `ck`, for AWS and Google Cloud. It starts sessions, opens shells and tunnels, and moves files with one set of commands. These docs say how it works. Start with the topic that you need.

## Use Cloud Kit

| Doc | What it holds |
|---|---|
| [commands.md](commands.md) | Every command, with its arguments, flags, and an example, and the environment variables. |
| [sessions.md](sessions.md) | The session of a terminal, the prompt hook, the pending file, the startup line, and `ck shell`. |
| [behaviour.md](behaviour.md) | Lookups, pick lists, time limits, cancel, errors and exit codes, output formats, `--yes`, the reconnect loop, locks, and the update notice. |
| [screens.md](screens.md) | The rail, the marks, waits, questions, and the plain form. |
| [ssh.md](ssh.md) | Host entries, the Cloud Kit SSH file, `prepare`, `proxy`, keys, and the SSM and IAP connections. |
| [ec2-tunnel.md](ec2-tunnel.md) | A guide to send traffic from an instance to your laptop. |

## Change Cloud Kit

| Doc | What it holds |
|---|---|
| [../CONTRIBUTING.md](../CONTRIBUTING.md) | How to change the code and open a pull request. |
| [architecture.md](architecture.md) | The parts of the code and how they fit. |
| [plugins.md](plugins.md) | How a plugin adds a cloud to `ck`. |
| [testing.md](testing.md) | How the tests are built and how to run them. |
| [adr/0001](adr/0001-go-binary-that-runs-the-system-tools.md) to [adr/0014](adr/0014-offer-the-shell-install-after-a-session-command.md) | The decision records: one file for each costly choice. |

## Run and release

| Doc | What it holds |
|---|---|
| [release.md](release.md) | The make targets, CI, the security checks, a release, the install scripts, and `ck update`. |
| [repo-settings.md](repo-settings.md) | The settings that the owner sets by hand on GitHub. |
| [../SECURITY.md](../SECURITY.md) | How to report a vulnerability. |
