# Troubleshooting

Start with `ck doctor`. It checks the system tools and your sign-in, changes nothing, and prints the fix for each problem.

```sh
ck doctor
ck doctor --host my-host --remote
```

## "No session in this terminal."

```text
✗ No session in this terminal.
  try: ck aws session
```

The terminal has no session of that cloud. Run `ck aws session` or `ck gcp session`. A new terminal always starts with no session. See [Sessions and terminals](concepts/sessions.md#a-terminal-with-no-session).

## "The shell is unchanged."

```text
The shell is unchanged. Run `ck shell install` to load ck in your shell, then run this command as `ck`.
```

The prompt hook is not loaded, so a session command cannot change your terminal. Run `ck shell install`, then open a new terminal. If your startup file is a link, `ck` writes the shell file, leaves the link alone, and prints the block to add by hand. See [Sessions and terminals](concepts/sessions.md).

## A tool is missing

`ck doctor` shows a `✘` row with `not installed`. Install the tool, then run `ck doctor` again:

| Tool | Used by |
|---|---|
| `aws` (v2) | `ck aws` |
| `session-manager-plugin` | SSM shells, tunnels, port forwards, `ecs exec`, and AWS `sync` |
| `gcloud` | `ck gcp` |
| `ssh`, `rsync` | `sync`, tunnels, and host entries |

## A name matches nothing

```text
✗ no instance named "web-1"
  try: ck aws ec2 ls
```

Run the command in the hint to see the names. Check the profile and the region of the terminal too.

## No list without a terminal

```text
✗ name the instance. There is no pick list without a terminal, or with -o json
  try: ck aws ec2 ls
```

A pick list needs a person at a terminal. In a script, name the instance. To get the names, run `ck aws ec2 ls -o json`. See [Pick lists](concepts/pick-lists.md#no-terminal).

## A pick flag fails with no terminal

```text
✗ name the profile. There is no pick list without a terminal, or with -o json
```

A bare pick flag, such as `--rds` with no value, shows a pick list. With no terminal, it fails before any call. Give the value: `--rds my-db` or `--rds=my-db`. See [Pick lists](concepts/pick-lists.md#pick-flags).

## A pick flag takes the wrong word

`ck aws ec2 port-forward --rds web-1` reads `web-1` as the value of `--rds`. Put the instance first: `ck aws ec2 port-forward web-1 --rds`.

## --explain fails or shows less than you expect

- **It fails with no terminal.** A part of the command is missing, so `ck` needs a lookup, and a lookup needs a pick list or a name. Pass every part (an ID, `--host` and `--remote`, or `--zone`) and `--explain` makes no call. See [the fill-in rule](concepts/explain.md#the-fill-in-rule).
- **It names a login command.** The session has expired, and `--explain` does not log in. Run the login command, then run `--explain` again.
- **It fails with a missing tool.** `--explain` still checks that `aws`, `gcloud`, `ssh`, and `session-manager-plugin` are installed. Install the tool.
- **The shown command fails when you run it.** `--explain` does not check the credentials, the state of the instance, or whether an ID exists. Only `ck gcp session --explain` runs a token check.
- **`ck aws s3 ls --explain` runs the tool.** A `--explain` after the words goes to the cloud tool. Write `ck --explain aws s3 ls`.
- **It fails with `--export`.** The two flags do not work together.

## The credentials are not valid

The login has ended. Run `ck aws session` or `ck aws login`. For Google Cloud, run `ck gcp session`, or `gcloud auth login`. `ck aws whoami` shows the time left.

## A call timed out

Pass a longer limit: `ck aws ec2 ls --timeout 60s`. The limit is for short calls. Shells, tunnels, and waits have none. See [Output, errors, and questions](concepts/output.md#time-limits).

## SSM problems on AWS

- The instance must show as a managed node in Systems Manager, and its role needs `AmazonSSMManagedInstanceCore`.
- Your role needs `ssm:StartSession`. A tunnel or a sync also needs `ec2-instance-connect:SendSSHPublicKey` for the OS user of the entry, and `ssmmessages:OpenDataChannel`.
- `ck aws ec2 prepare` supports Amazon Linux 2023. On Amazon Linux 2 a sync works, and a tunnel does not.
- EC2 Instance Connect can throttle. `ck` shows the message of AWS and does not try again. Wait a moment.

## IAP problems on Google Cloud

- Run `gcloud compute ssh my-instance` once, so the key `~/.ssh/google_compute_engine` exists.
- With OS Login, `gcloud` logs in as a name made from your account. Pass it with `--user` in `host add`.
- Your account needs the rights to use IAP tunnels for the instance.

## A tunnel does not stay up

- `remote port forwarding failed`: another session holds the port. The tunnel stops at once. Close the other session.
- After five failed tries in a row, `ck` stops and exits with the code of the last try. Run `ck doctor --host my-host` to find the cause. See [Reconnects and locks](concepts/reconnects.md).
- `a tunnel for 'my-host' is already running`: a [lock](concepts/reconnects.md#locks) holds the host entry. Close the first tunnel, or run the `kill` command in the message.

## A sync fails

Run `ck doctor --host my-host --remote`. It checks that the entry works and that `rsync` is on the instance. Use `--dry-run` to see the plan. See [Host entries and SSH keys](concepts/host-entries.md).

## A plugin does not run

`ck plugin ls` checks the SHA-256 of each program. If the file changed, `ck` stops using it. Run `ck plugin rm <name>`, then `ck plugin add <file>` again. See [Plugins](plugins.md).

## Windows: a file named ck.exe.old

An update renames the running `ck.exe` to `ck.exe.old`, because Windows does not let a running file be deleted. The next update deletes it. While a `ck` still runs from that file, for example a tunnel, Windows keeps it, and the update renames it to `ck.exe.old.<number>` so the name is free again.

## More output

`--verbose` logs each call to a system tool on stderr. Add it to a failing command. To see the command without running it, add `--explain`.

## File an issue

If `ck doctor` does not explain the problem, [open an issue](https://github.com/mohamed-rekiba/cloudkit-cli/issues/new/choose). Add the output of `ck version` and the command with `--verbose`. Remove account IDs and names first.
