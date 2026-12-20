# Behaviour

These rules hold for every command. For what a person sees on the screen, see [screens.md](screens.md). For the session, see [sessions.md](sessions.md).

- [Lookups and pick lists](#lookups-and-pick-lists)
- [Time limits](#time-limits)
- [Ctrl+C](#ctrlc)
- [Errors and exit codes](#errors-and-exit-codes)
- [Output formats](#output-formats)
- [Questions and --yes](#questions-and---yes)
- [--verbose](#--verbose)
- [--explain](#--explain)
- [The reconnect loop](#the-reconnect-loop)
- [Locks](#locks)
- [The update notice](#the-update-notice)

## Lookups and pick lists

A lookup finds what a command acts on: an instance, a profile, a cluster, a group. It uses the first source that gives an answer:

1. The argument, such as `ck aws ec2 stop my-instance`.
2. The flags, such as `--profile` or `-c my-cluster`.
3. The session of the terminal. See [sessions.md](sessions.md).
4. The saved context. `ck aws ecs use` saves a cluster and a service for one AWS profile. For ECS the order is: the flags (`-c` and `-s`), the variables `CK_ECS_CLUSTER` and `CK_ECS_SERVICE`, the saved context, the only choice, then a list.
5. The only choice: when there is one, the command takes it.
6. A pick list.

### The argument

An instance is a name (the Name tag on AWS) or an ID.

- A name that matches one instance is used with no question.
- A name that matches none fails. The hint is the command that lists the names:

  ```text
  ✗ no instance named "my-instance"
    try: ck aws ec2 ls
  ```

- A name that matches more than one shows a pick list: `2 instances are named "my-instance". Pick one`.
- A name that you type is never filtered by state. `ck aws ec2 stop my-instance` finds the instance in any state.

### The pick list

With no name, a terminal shows a pick list. The list has a title, a header over the columns, and one row for each choice. The row in use has a dim `current` mark, and the cursor starts on it. The keys are the arrow keys to move, `/` to filter, and enter to pick.

The list keeps the choices that fit the command:

| Command | Rows in the list |
|---|---|
| `start` | stopped instances |
| `stop`, `restart`, `ssh`, `port-forward`, `prepare`, `host add` | running instances |

An instance list has the columns `NAME`, `ID`, `STATE`, and `ZONE`. When no row fits, the command fails and names the next step:

```text
✗ no running instance: all are stopped
  try: ck aws ec2 start
```

### Pick flags

A flag that names a cloud object is a pick flag: `--rds` and `--cache` on `ec2 port-forward`, and `-c`, `-s`, `--task`, and `--container` on the `ecs` commands. Each one takes its value in three forms:

| Form | What happens |
|---|---|
| `--rds my-db` | The value is `my-db`. |
| `--rds=my-db` | The same. |
| `--rds` | No value: a pick list of the databases. |

A pick flag is bare when it is the last word, or when the next word starts with a dash. So `ck aws ec2 port-forward --rds --local 15432` shows the list of the instances, then the list of the databases.

- A bare `-c` or `-s` skips `CK_ECS_CLUSTER`, `CK_ECS_SERVICE`, and the saved context, and shows the list.
- A bare `--task` or `--container` is the same as no flag: the only choice, else a list.
- A bare flag takes the next word as its value when that word has no dash. Put the instance first: `ck aws ec2 port-forward web-1 --rds`, not `--rds web-1`.
- With no terminal, a bare flag fails before any call, as a missing name does.

### The only choice

A lookup that finds one choice takes it with no question, and says so: `Using the only profile: my-profile`. The profile lists of `session`, `switch`, and `login`, the ECS lookups, and the configuration list of `ck gcp session` work this way. With more than one choice and no terminal, the command fails and names the choices.

### No terminal

A pick list needs a person who can answer it. There is no pick list when stdin or stderr is not a terminal, or with `-o json`. The command then fails before any call to the cloud, and names the command that lists the choices:

```text
✗ name the instance. There is no pick list without a terminal, or with -o json
  try: ck aws ec2 ls
```

A lookup that has the choices already lists them in the error:

```text
✗ name the profile. There is no pick list without a terminal, or with -o json
  Name one of these:
    my-profile
    my-project
```

## Time limits

`--timeout` sets the time limit for each short call. The default is 30 seconds. A short call is one call to a cloud API or to `gcloud`: a list, a describe, a check of the credentials. A call that runs out of time fails with:

```text
✗ the call timed out after 30s. Pass a longer --timeout to give it more time: context deadline exceeded
```

These have no time limit, and run until you stop them:

- A call that waits on purpose, such as `ck aws ec2 stop --wait`.
- An SSM or IAP shell, a tunnel, a port forward, and `sync --watch`.
- `ck aws ecs exec`, and `ck aws ecs logs -f`.

Tab completion has a shorter limit: the smaller of `--timeout` and 5 seconds. A person waits at the prompt, so a slow cloud must not hang the shell. A call that fails or runs late gives no values and no file names, and no error reaches the shell.

The reconnect loop sets its own limit for each connection: `ConnectTimeout=20`.

## Ctrl+C

One Ctrl+C ends the command. On Linux and macOS, `SIGTERM` does the same. On Windows, Ctrl+C and Ctrl+Break do.

- `ck` stops each system tool that it runs. On Linux and macOS it sends `SIGTERM`, and kills the tool 5 seconds later if it still runs. On Windows it kills the tool at once.
- A tool that owns the terminal, such as an SSM or SSH shell, first gets 2 seconds to exit by itself. The terminal sends Ctrl+C to it, so the interrupt goes to the remote shell.
- `ck` releases the locks before it exits.
- A pick list or a question that you cancel ends the command.

The exit code is 130. A tunnel, a port forward, and `sync --watch` are the exceptions: Ctrl+C is their normal close, so they print a stop line and exit with 0.

## Errors and exit codes

`ck` prints an error on stderr, after the output of the command. Each known failure says what to do. `ck` never runs the fix: it prints the command.

An error can carry a hint: the next command to run. The plain form has the cause on the first line and the hint on the second:

```text
✗ AWS credentials are not valid for profile 'my-profile': ...
  try: aws configure list --profile my-profile
```

An error with no hint prints the first line only. An unknown command or flag gets the hint `<command> --help`. See [screens.md](screens.md#errors) for the form with color.

| Exit code | Meaning |
|---|---|
| 0 | Success. |
| 1 | An error of the user or of the setup: a missing system tool, an unknown host, a name that matches nothing, an answer of no. `ck doctor` also exits 1 when a check fails. |
| The code of the tool | A system tool failed. This covers `ck aws exec -- <program>`, the pass-through, and an `ssh` or `rsync` that the reconnect loop gave up on. |
| 130 | You pressed Ctrl+C, or the process got `SIGTERM`. |

The pass-through (`ck aws <args>`, `ck gcp <args>`) and `exec` print no error line of their own when the tool fails. The tool printed its error already, so `ck` only ends with the code of the tool.

## Output formats

A command that prints data takes `-o table` (the default) or `-o json`.

- Data goes to stdout. Messages, warnings, questions, and the rail go to stderr. So `ck aws ec2 ls -o json | jq` reads clean JSON.
- `-o json` turns off color and the rail on stderr, and turns off the pick list. Nothing that is not JSON goes to stdout.
- A list with no rows is `[]`, never `null`.
- `ck version -o json` prints the keys `version`, `commit`, and `date`.

### The JSON of an instance

`ls -o json` prints an array. Every cloud uses the same keys and the same five state words: `pending`, `running`, `stopping`, `stopped`, and `terminated`. See [adr/0012](adr/0012-one-json-shape-for-instances.md).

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
| `name` | The Name tag on AWS, the instance name on GCP. Empty when there is none. |
| `id` | The instance ID. |
| `state` | One of the five state words. A stopped GCE instance is `stopped`, not `terminated`. |
| `type` | The machine type. |
| `private_ip`, `public_ip` | The addresses. An empty string when there is none. |
| `zone` | The zone. |
| `created` | The creation time, in RFC 3339. |
| `labels` | The tags on AWS, the labels on GCP. `{}` when there are none, so one key has one type. |

The table form of `ls` prints `-` for a missing name or address.

## Questions and --yes

A command that stops, restarts, replaces, or resizes something asks first. The default answer is no:

- `ck aws ec2 stop`, `ck aws ec2 restart`, `ck gcp gce stop`, `ck gcp gce restart`
- `ck aws ecs stop`
- `ck gcp mig restart`, `ck gcp mig recreate`, `ck gcp mig resize`

These ask before they change your machine, an instance, or a program: `ck plugin add`, `ck plugin rm`, `ck aws ec2 prepare`, `ck aws ec2 host rm`, `ck gcp gce host rm`, `ck shell install`, `ck shell uninstall`, and each fix of `ck doctor --fix`. `host add` asks before it adds the `Include` line to `~/.ssh/config`. For `ck shell install` and `host add`, the default answer is yes, because you asked for the change by running the command.

`--yes` answers yes to every question. On the rail, the answer line says so: `✔ Stop my-instance? Yes (--yes)`.

With no terminal and no `--yes`, a command fails and does nothing:

```text
✗ Stop my-instance (i-0123456789abcdef0, running, us-east-1a)? There is no terminal to ask. Pass --yes to go on
```

An answer of no stops the command with `stopped: you answered no`, and the exit code is 1. See [screens.md](screens.md#questions).

## --verbose

`--verbose` writes one line to stderr before each call to a system tool: a `+`, then the command with its arguments as the shell would quote them.

```text
+ aws sts get-caller-identity --profile my-profile --region us-east-1
```

The output of a tool that runs inside a wait shows on the rail, dim, while the tool runs. Without `--verbose`, `ck` holds the output, and puts its first lines in the error if the tool fails.

## --explain

`--explain` makes a command change nothing and start no tool. The command shows what it would do instead. [adr/0015](adr/0015-explain-what-a-command-would-do.md) gives the reason.

A call to the cloud runs only when its answer goes into the shown command. That is the fill-in rule:

- **A full command makes no call.** An instance ID, a zone of GCE, a `--host` and `--remote`, or a task, a container, and a cluster of ECS: `ck` shows the command at once. It works offline.
- **A part that is missing is filled in.** A name such as `web-1`, a missing argument, or `--rds my-db` makes `ck` read the cloud for the answer. A missing argument gives a pick list. With no terminal, the command fails and names what to pass.
- **No check runs.** `ck` does not check the credentials, the state of the instance, whether an ID exists, the session of the terminal, the SSH port, the SSH agent, or ECS Exec. A shown command can fail when you run it.
- **Local files are read.** The host entries, the saved ECS context, and the session file fill in parts with no call.
- **The tools are checked.** A missing `aws`, `gcloud`, `ssh`, or `session-manager-plugin` still fails the command, because the check reads this machine only.

```text
$ ck aws ec2 ssh web-1 --explain
aws ssm start-session \
  --target i-0123456789abcdef0 \
  --profile my-profile
```

- The native command goes to stdout. A terminal gets each flag on its own line. A pipe gets one line, so `$(ck aws ec2 ssh web-1 --explain)` holds the command.
- The rail goes to stderr, and closes with `■ explained · nothing ran`.
- With `-o json`, stdout gets `{"steps": [{"tool": "aws", "args": [...]}]}`.
- A shown command never carries the variables of the session or of the cloud tool.
- The quotes are POSIX quotes.

| Command | What it shows |
|---|---|
| `ssh`, `port-forward` (`ec2`, `gce`) | The `aws` or `gcloud` command, with the endpoint of `--rds` or `--cache`. |
| `tunnel` | The `ssh -N` command. |
| `sync`, `ck sync` | The `rsync` command. Between two instances: both passes, or with `--direct`, the `ssh` command that runs `rsync` on the first. |
| `ecs exec`, `ecs logs`, `ecs port-forward` | The `aws` command. |

A shown `port-forward`, `tunnel`, or `sync` runs once: the reconnect loop and the lock are part of `ck`. `sync --dry-run --explain` shows the `rsync` command with `--dry-run`.

A write that ck makes through the AWS SDK starts no tool, so ck shows a note on stderr in its place, such as `would stop web-1 (i-0123456789abcdef0) with ec2 StopInstances`. A write that ck makes in its own files shows its plan, the same as its dry run.

| Command | What it shows |
|---|---|
| `start`, `stop`, `restart` (`ec2`) | A note with the call of the SDK, and the wait. |
| `start`, `stop`, `restart` (`gce`) | The `gcloud compute instances` command. `restart` is `reset`. |
| `mig resize`, `mig restart`, `mig recreate` | The `gcloud` command, and with `--wait` the `wait-until --stable` command. |
| `ecs stop` | A note with the call of the SDK. |
| `aws login` | The `aws sso login` command of the root profile. |
| `aws session`, `aws switch` | The `aws sso login` command when the session has expired. Else a note that names the variables it would set. |
| `gcp session`, `gcp switch` | The `gcloud config configurations activate` command, `gcloud auth login` when the token fails, and a note that names the variables. |
| `aws logout`, `gcp logout`, `aws region` | A note that names the variables. |
| `ecs use` | A note that names the file. |
| `host add`, `host rm`, `prepare` | The dry run: each change, or the script. `host rm` asks nothing. |
| `shell install` | The plan of `--print`. |
| `shell uninstall` | The plan, with no question. |
| `plugin add`, `plugin rm` | A note that names the file and the sum. `plugin add` does not start the program. |
| `update` | A note that names the release and the file it would replace. |
| `doctor --fix` | The report, with no fix. |

A read shows its call the same way, and reads nothing:

| Command | What it shows |
|---|---|
| `ls` (`ec2`) | A note with `ec2 DescribeInstances`. |
| `ls` (`gce`) | The `gcloud compute instances list` command. |
| `proxy` | A note that names the key it would push and the port. |
| `ecs clusters`, `services`, `describe`, `tasks`, `task` | A note with the call of the SDK. |
| `aws whoami` | A note with `sts GetCallerIdentity`. |
| `mig ls`, `mig describe`, `mig instances` | The `gcloud` command. |
| `ck aws <words>`, `ck gcp <words>`, `exec -- <program>` | The tool command, as typed. Put `--explain` before the words: `ck --explain aws s3 ls`. A `--explain` after the words goes to the tool. It needs no session. |

The credentials are checked only before a call that fills in a part. A session that has expired does not log in: the command fails and names the login command, or shows it as a step. The guard of a hook shell with no session lets `--explain` run.

When the lookup of `--rds` or `--cache` fails, the error says to pass `--host` and `--remote`, which need no call.

`--explain` with `--export` fails: the shell would run what `--explain` prints.

A plugin cloud gives its own steps, the same as EC2 and GCE. A plugin built before `--explain` cannot: its `start`, `stop`, `restart`, and `ls` fail under `--explain` and say to update it.

## The reconnect loop

A tunnel, a sync, and a port forward run in the reconnect loop. The loop runs one try: one connection, from start to drop. After a failed try, it waits and tries again.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="diagrams/reconnect-loop-dark.svg">
  <img alt="The reconnect loop: a try, a wait that grows from 5 to 30 seconds, and the end after 5 failed tries in a row." src="diagrams/reconnect-loop.svg">
</picture>

| Rule | Value |
|---|---|
| First wait | 5 seconds |
| The wait doubles each time, up to | 30 seconds (5, 10, 20, 30) |
| Jitter | Each wait is shorter by up to a fifth, so two clients that dropped together do not try again together. |
| Reset | A try that ran for 60 seconds or more resets the wait to 5 seconds and the count of failed tries to 0. |
| Give up | After 5 failed tries in a row. |
| Wait between passes of `sync --watch` | 5 seconds |
| Connect limit | `ConnectTimeout=20` |
| Keep-alive | `ServerAliveInterval=10` and `ServerAliveCountMax=3` |

On a drop, the loop prints why and the wait:

```text
Tunnel dropped (ssh exit 255). Reconnecting in 5s...
```

After the fifth failed try, it prints the end, and the command exits with the code of the last try:

```text
Giving up after 5 failed tries (ssh exit 255). Check the instance, its agent, and your key.
```

A wrong key, a stopped instance, and a broken agent fail like a dropped link, so the count is what stops the loop.

### What counts as a failed try

- `ssh` (tunnel): an exit of 0 is a clean end. Any other code is a drop, and the loop tries again.
- `rsync` (sync):

  | Exit code | Meaning | What the loop does |
  |---|---|---|
  | 0 | Done | Ends, or runs again after 5 seconds with `--watch`. |
  | 24 | A source file vanished during the run | Same as 0. |
  | 10, 12, 30, 35, 255 | The link or the socket failed, or timed out | Tries again. |
  | Any other | A problem that another try cannot fix | Stops, and exits with that code. |

- Port forward (SSM or IAP): every end is a drop, because an SSM session ends when it idles, and an IAP tunnel ends with its connection. The loop always tries again, until Ctrl+C or the fifth failed try.

### A port that is held

When `ssh` prints `remote port forwarding failed`, another session holds the port. The tunnel stops at once, with no other try:

```text
✗ another session holds port 8080 on the instance. A dead session of your own closes within about 90 seconds. Ask your team if someone else has a tunnel open, then start the tunnel again
```

Another try would take the port when the other session closes, and traffic would go to your laptop with no notice. `ck` keeps the first 4096 bytes of the output of `ssh` for each try, to see this message.

## Locks

A lock stops two runs of the same job. It is an `flock` on a lock file in `TMPDIR`, else the temp folder of the system. On Windows it is a `LockFileEx` lock.

| Job | Lock file | One run for each |
|---|---|---|
| `tunnel` | `cloudkit-tunnel-<host>.lock` | host entry |
| `sync` | `cloudkit-sync-<host>-<checksum>.lock` | remote path, in both directions |

The checksum is of the remote path without trailing slashes. So `/data` and `/data/` share a lock, and `/a/b` and `/a_b` do not. A port forward takes no lock.

A second start fails at once. The message has the process ID of the holder and the command to stop it (`kill <pid>`, or `taskkill /PID <pid>` on Windows):

```text
✗ a tunnel for 'my-host' is already running (pid 4242). Close it with Ctrl+C in its terminal, or run: kill 4242
```

The kernel releases the lock when the holder ends, so a lock of a process that died never blocks.

A sync between two instances takes the lock of both paths, in the order of the host entry names. Two runs that name the same pair in opposite order then never wait for each other. When the second lock is held, the run releases the first and fails. Two paths on one host entry is an error.

`tunnel` and `sync` read the host entry, take the lock, and only then check the credentials. A second start with expired credentials fails with the lock message and runs no login.

## The update notice

After a command, `ck` can print one line when a newer release exists:

```text
A new release of ck is out: 1.2.3 -> 1.3.0. Run: ck update
```

The check never delays or fails a command.

- It reads `update-check.json` in the cache folder (`$XDG_CACHE_HOME/cloudkit`, else `~/.cache/cloudkit`).
- When that file is older than 24 hours, `ck` writes the time of this check first. Then it looks up the latest release while the command runs, with a limit of 2 seconds. After the command, `ck` waits at most 300 ms for the answer. So a slow network costs one short wait for each day.
- The notice shows only when stdin and stderr are terminals and the output is not `-o json`.
- No notice shows for a development build, for `ck update`, `ck shell`, `ck completion`, and tab completion, for a hidden `--export` run, or for `ck aws ec2 proxy`.
- `CK_NO_UPDATE_CHECK=1` turns the check off.
