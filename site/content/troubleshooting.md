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

The terminal has no session of that cloud. Run `ck aws session` or `ck gcp session`. A new terminal always starts with no session.

## "The shell is unchanged."

```text
The shell is unchanged. Run `ck shell install` to load ck in your shell, then run this command as `ck`.
```

The shell hook is not loaded, so a session command cannot change your terminal. Run `ck shell install`, then open a new terminal. If your startup file is a link, `ck` writes the shell file, leaves the link alone, and prints the block to add by hand.

`ck aws region` fails in this case, because it only changes the shell.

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

A pick list needs a person at a terminal. In a script, name the instance.

## The credentials are not valid

The login has ended. Run `ck aws session` or `ck aws login`. For Google Cloud, run `ck gcp session`, or `gcloud auth login`. `ck aws whoami` shows the time left.

## A call timed out

Pass a longer limit: `ck aws ec2 ls --timeout 60s`. The limit is for short calls. Shells, tunnels, and waits have none.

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
- After five failed tries in a row, `ck` stops and exits with the code of the last try. Run `ck doctor --host my-host` to find the cause.

## A sync fails

Run `ck doctor --host my-host --remote`. It checks that the entry works and that `rsync` is on the instance. Use `--dry-run` to see the plan.

## A plugin does not run

`ck plugin ls` checks the SHA-256 of each program. If the file changed, `ck` stops using it. Run `ck plugin rm <name>`, then `ck plugin add <file>` again.

## Windows: a file named ck.exe.old

An update renames a running `ck.exe` to `ck.exe.old`. `ck` deletes it on its next run. If a tunnel from an older version still runs, Windows keeps the file until that tunnel ends.

## More output

`--verbose` logs each call to a system tool on stderr. Add it to a failing command.

## File an issue

If `ck doctor` does not explain the problem, [open an issue](https://github.com/mohamed-rekiba/cloudkit-cli/issues/new/choose). Add the output of `ck version` and the command with `--verbose`. Remove account IDs and names first.
