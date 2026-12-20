# Output, errors, and questions

## Output formats

A command that prints data takes `-o table` (the default) or `-o json`.

- Data goes to stdout. Messages, warnings, questions, and the rail go to stderr. So `ck aws ec2 ls -o json | jq` reads clean JSON.
- `-o json` turns off color, the rail, and the [pick list](pick-lists.md). Nothing that is not JSON goes to stdout.
- A list with no rows is `[]`, never `null`.
- `ck version -o json` prints the keys `version`, `commit`, and `date`.

`ck` draws color and the rail on a terminal. It turns them off when the stream is not a terminal, when `NO_COLOR` is set, when `TERM=dumb`, and with `-o json`.

### The JSON of an instance

`ls -o json` prints an array. Every cloud uses the same keys and the same five state words: `pending`, `running`, `stopping`, `stopped`, and `terminated`.

```json
[
  {
    "cloud": "aws",
    "name": "my-instance",
    "id": "i-0123456789abcdef0",
    "state": "running",
    "type": "t3.micro",
    "private_ip": "",
    "public_ip": "203.0.113.7",
    "zone": "us-east-1a",
    "created": "2025-01-15T09:30:00Z",
    "labels": {
      "team": "my-group"
    }
  }
]
```

| Key | Meaning |
|---|---|
| `cloud` | `aws` or `gcp`. |
| `name` | The Name tag on AWS, the instance name on Google Cloud. Empty when there is none. |
| `id` | The instance ID. |
| `state` | One of the five state words. A stopped GCE instance is `stopped`, not `terminated`. |
| `type` | The machine type. |
| `private_ip`, `public_ip` | The addresses. An empty string when there is none. |
| `zone` | The zone. |
| `created` | The creation time, in RFC 3339. |
| `labels` | The tags on AWS, the labels on Google Cloud. `{}` when there are none. |

The table form prints `-` for a missing name or address.

## The rail

The rail is the line on the left of stderr. It shows the steps of a command, so you see what `ck` does while it works. A script that reads stdout never sees it.

## --verbose

`--verbose` writes one line to stderr before each call to a system tool: a `+`, then the command with its arguments.

```text
+ aws sts get-caller-identity --profile my-profile --region us-east-1
```

While a tool runs in a wait, its output shows on the rail, dim. Without `--verbose`, `ck` holds that output, and puts its first lines in the error if the tool fails. Add `--verbose` to a command that fails.

## Errors and exit codes

`ck` prints an error on stderr, after the output of the command. Each known failure says what to do. `ck` never runs the fix: it prints the command.

An error can carry a hint, which is the next command to run:

```text
✗ AWS credentials are not valid for profile 'my-profile': ...
  try: aws configure list --profile my-profile
```

An unknown command or flag gets the hint `<command> --help`.

| Exit code | Meaning |
|---|---|
| 0 | Success. |
| 1 | An error of the user or of the setup: a missing tool, an unknown host, a name that matches nothing, an answer of no. `ck doctor` also exits 1 when a check fails. |
| The code of a tool | A system tool failed. This covers `ck aws exec -- <program>`, the pass-through, and an `ssh` or `rsync` that the [reconnect loop](reconnects.md) gave up on. |
| 130 | You pressed Ctrl+C, or the process got `SIGTERM`. |

The pass-through and `exec` print no error line of their own when the tool fails. The tool printed its error already, so `ck` only ends with the code of the tool.

## Time limits

`--timeout` sets the time limit for each short call. The default is 30 seconds. A short call is one call to a cloud API or to `gcloud`: a list, a describe, a check of the credentials.

```sh
ck aws ec2 ls --timeout 60s
```

A call that runs out of time fails:

```text
✗ the call timed out after 30s. Pass a longer --timeout to give it more time: context deadline exceeded
```

These have no time limit, and run until you stop them:

- A call that waits on purpose, such as `ck aws ec2 stop --wait`.
- An SSM or IAP shell, a tunnel, a port forward, and `sync --watch`.
- `ck aws ecs exec`, and `ck aws ecs logs -f`.

Tab completion has a shorter limit: the smaller of `--timeout` and 5 seconds. A call that fails or runs late gives no values, and no error reaches the shell.

## Ctrl+C

One Ctrl+C ends the command. On Linux and macOS, `SIGTERM` does the same. On Windows, Ctrl+C and Ctrl+Break do.

- `ck` stops each system tool that it runs. On Linux and macOS it sends `SIGTERM`, and kills the tool 5 seconds later if it still runs. On Windows it kills the tool at once.
- A tool that owns the terminal, such as an SSM or SSH shell, first gets 2 seconds to exit by itself. The interrupt goes to the remote shell.
- `ck` releases its [locks](reconnects.md#locks) before it exits.
- A pick list or a question that you cancel ends the command.

The exit code is 130. A tunnel, a port forward, and `sync --watch` are the exceptions. Ctrl+C is their normal close, so they print a stop line and exit with 0.

## Questions and --yes

A command that stops, restarts, replaces, or resizes something asks first. The default answer is no:

- `ck aws ec2 stop`, `ck aws ec2 restart`, `ck gcp gce stop`, `ck gcp gce restart`
- `ck aws ecs stop`
- `ck gcp mig restart`, `ck gcp mig recreate`, `ck gcp mig resize`

These also ask before they change your machine, an instance, or a program: `ck plugin add`, `ck plugin rm`, `ck aws ec2 prepare`, `ck aws ec2 host rm`, `ck gcp gce host rm`, `ck shell install`, `ck shell uninstall`, and each fix of `ck doctor --fix`. `host add` asks before it adds the `Include` line to `~/.ssh/config`. For `ck shell install` and `host add`, the default answer is yes, because you asked for the change.

`--yes` answers yes to every question. The rail says so: `✔ Stop my-instance? Yes (--yes)`.

With no terminal and no `--yes`, a command fails and does nothing:

```text
✗ Stop my-instance (i-0123456789abcdef0, running, us-east-1a)? There is no terminal to ask. Pass --yes to go on
```

An answer of no stops the command with `stopped: you answered no`, and the exit code is 1.

## The update notice

After a command, `ck` can print one line when a newer release exists:

```text
A new release of ck is out: 1.2.3 -> 1.3.0. Run: ck update
```

The check never delays or fails a command. It runs at most once each day. The notice shows only when stdin and stderr are terminals and the output is not `-o json`. It does not show for `ck update`, `ck shell`, `ck completion`, or tab completion. Set `CK_NO_UPDATE_CHECK=1` to turn the check off.
