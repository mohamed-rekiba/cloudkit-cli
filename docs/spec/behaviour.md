# Behaviour

These rules hold for every command.

## Cancellation

`main` makes one context with `signal.NotifyContext` for Ctrl+C and `SIGTERM`. Every function that does I/O takes that context as its first argument. The runner starts each system tool with `exec.CommandContext`, and sends it a clean stop before it kills it. One Ctrl+C stops the system tools, releases the locks, and exits.

## Timeouts

Each AWS SDK call and each short `gcloud` call runs under `context.WithTimeout`, 30 seconds by default. The global `--timeout` flag changes it. Inside that time, the AWS SDK repeats a failed call by itself, with backoff.

Long commands have no overall deadline. They run until Ctrl+C: `tunnel`, `sync --watch`, `port-forward`, `ecs exec`, `ecs logs -f`, and the shells.

## Reconnect loop

`tunnel`, `sync`, and `port-forward` run in the reconnect loop:

1. Each try has a connect timeout.
2. After a failed try, cloudkit prints why, and waits. The wait starts at 5 seconds and doubles up to 30, with jitter.
3. A try that ran for 60 seconds or more resets the wait and the count of failed tries.
4. After 5 failed tries in a row, cloudkit stops and exits with the code of the last try. A wrong key, a stopped instance, and a broken agent all fail in the same way as a dropped link, so the loop cannot run for ever.
5. A one-shot sync stops after its first clean run. `sync --watch` waits 5 seconds and runs again.

Before each try of a tunnel, cloudkit closes the old tunnel session on the instance. Over SSH, it runs `sudo -n ss` and kills the `sshd` processes that listen on the forwarded port. This is best effort: the try goes on when it fails.

### `rsync` exit codes

| Code | Meaning | What cloudkit does |
|---|---|---|
| 0 | Done | Success |
| 24 | A source file was removed during the run | Success |
| 10, 12, 30, 35, 255 | The link or the socket failed, or timed out | Another try |
| Any other | A problem that a new try cannot fix | Stop, and exit with that code |

## Locks

A lock is an `flock` on a file under `TMPDIR`:

- One tunnel for each SSH host entry: `cloudkit-tunnel-<host>.lock`.
- One sync for each remote path, in both directions: `cloudkit-sync-<host>-<checksum>.lock`. The checksum is of the remote path without trailing slashes, so `/data` and `/data/` share a lock, and `/a/b` and `/a_b` do not.

A second start fails at once, with the pid of the holder and the `kill` command. The kernel releases the lock when the holder ends, so a lock from a process that died never blocks.

## Credentials

- **AWS.** cloudkit takes the profile and the region from `--profile` and `--region`, then from the `ProxyCommand` of the SSH host entry, then from the environment. It checks them with an SDK `sts` call. For an SSO profile with an expired session, it runs `aws sso login`, then checks again.
- **GCP.** cloudkit takes the project and the zone from the flags, then from the `ProxyCommand`, then from the active `gcloud` configuration. It checks them with `gcloud auth print-access-token`, and runs `gcloud auth login` when needed.
- **Expiry warning.** `aws session` and `aws whoami` warn when the credentials expire soon, at the same thresholds as `_warn_if_expiring_soon` in `session.sh`.

## Errors and exit codes

- cloudkit wraps each error with `fmt.Errorf("...: %w", err)`, and checks errors with `errors.Is` and `errors.As`.
- One small error type carries the exit code. Only `main` calls `os.Exit`.
- No code uses `panic` for control flow.

| Exit code | Meaning |
|---|---|
| 0 | Success |
| 1 | A user error or a setup error, such as a missing system tool or an unknown host |
| The code of the system tool | `ssh` or `rsync` failed, and the reconnect loop stopped |

Each known failure prints what to do. cloudkit never runs the fix: it prints the command.

## Output

- Tables and `-o json` go to stdout. Progress, warnings, prompts, and `--verbose` logs go to stderr.
- Colour is off when stdout is not a terminal, or when `NO_COLOR` is set.
- Lists and confirm prompts need a terminal. Without one, a command that needs a choice fails and prints the choices, and a destructive command fails unless it has `--yes`.

## Config files

cloudkit writes its own files under `$XDG_CONFIG_HOME/cloudkit`, else `~/.config/cloudkit`. The saved context lives there, one file for each AWS profile. cloudkit reads `~/.aws/config`, `~/.ssh/config`, and the `gcloud` configurations, and never writes them.
