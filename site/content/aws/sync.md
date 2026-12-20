# Sync

`ck aws ec2 sync` copies files with `rsync` between your machine and an EC2 instance, over SSM. `ck sync` does the same for any host entry, on AWS or Google Cloud.

## What it does

A remote path is `<host>:<path>`, where `<host>` is a host entry. A local path with a colon needs a `./` prefix. `ck` checks the credentials of the cloud of the entry, then runs `rsync` over `ssh`. The `ProxyCommand` of the entry opens the SSM session.

## Why use it

- No open port, no public IP, and no key left on the instance.
- The sync starts again when the link drops.
- `--watch` keeps a folder in step while you work.

## When to use something else

- To reach a port, use a [port forward](port-forward.md) or a [tunnel](tunnel.md).
- For one command or a shell, use `ck aws ec2 ssh`. See [EC2](ec2.md).
- From EC2 to GCE, see [Sync between clouds](../sync-between-clouds.md).

## How it works

![ck sync starts rsync and ssh on your machine. The ProxyCommand of the host entry runs ck aws ec2 proxy, which pushes your public key and opens an SSM session to port 22 of the EC2 instance.](../diagrams/aws-sync.svg#only-light)
![ck sync starts rsync and ssh on your machine. The ProxyCommand of the host entry runs ck aws ec2 proxy, which pushes your public key and opens an SSM session to port 22 of the EC2 instance.](../diagrams/aws-sync-dark.svg#only-dark)

On each connection, `ck aws ec2 proxy` pushes your public key with EC2 Instance Connect. The instance accepts it for 60 seconds. Then it opens an SSM session with the document `AWS-StartSSHSession`.

## Set up

1. Sign in: `ck aws session`. See [Login and sessions](login.md).
2. Add a host entry:

   ```sh
   ck aws ec2 host add my-instance --profile my-profile --region us-east-1
   ```

   The entry is `ec2-sync`, and it logs in as `ec2-user`. `--host` sets another name, and `--user` another OS user. `host add` makes the key in `~/.ssh/cloudkit/ec2-sync`, writes the entry to `~/.config/cloudkit/ssh_config`, and asks before it adds one `Include` line at the top of `~/.ssh/config`. `--dry-run` shows each change and changes nothing.
3. Check the entry: `ck doctor --host ec2-sync --remote`. The `--remote` flag checks that `rsync` is on the instance.

The instance needs `rsync`, the EC2 Instance Connect agent (`ck aws ec2 prepare` installs it), and a managed node in Systems Manager.

## Use it

```sh
ck aws ec2 sync ./site/ ec2-sync:/var/www/site
ck aws ec2 sync ec2-sync:/var/log/app ./logs
ck sync --watch --exclude node_modules ./app/ ec2-sync:app
```

| Flag | What it does |
|---|---|
| `--dry-run` | Show what would change, and change nothing. Run this first. |
| `--delete` | Delete files in the destination that the source does not have. |
| `--exclude` | Skip files that match the pattern. Repeat for more. |
| `--watch` | Run again every 5 seconds until Ctrl+C. |
| `--direct` | Between two instances: run `rsync` on the first instance. |
| `--via` | With `--direct`: the address of the second instance, `private` (default) or `public`. |

### Between two instances

```sh
ck aws ec2 sync ec2-sync:/srv/app other-host:/srv/app
```

`ck` copies the contents of the first folder into the second, in two passes through a relay folder on your machine. The folder stays, so the next run sends only the changes. It holds a copy of your data: delete it when you no longer need it. `--watch` is an error here.

With `--direct`, `ck` runs `rsync` on the first instance, with the second as its destination. The data does not pass through your machine. The first instance needs a network path to the second, and your `ssh-agent` must hold the key of the second. Root on the first instance can use the forwarded agent while the sync runs, so use `--direct` only when you trust it.

For EC2 to GCE, see [Sync between clouds](../sync-between-clouds.md).

## Rights and needs

- `ec2-instance-connect:SendSSHPublicKey` for the OS user of the entry, on the instance.
- `ssm:StartSession` on the instance and on the document `AWS-StartSSHSession`.
- `ssm:TerminateSession`, `ssm:ResumeSession`, and `ssmmessages:OpenDataChannel` on your own sessions: the resource `arn:aws:ssm:*:*:session/*`, with the session ID equal to `${aws:userid}`.

`ck aws ec2 prepare` prints a policy with these rights. The instance owner gives it to each developer.

## Limits and safety

- One sync runs for each remote path. A second start fails at once and names the process ID of the first.
- `--delete` removes files. Run `--dry-run` first.
- The reconnect loop tries again after a drop, and gives up after 5 failed tries in a row. See [The reconnect loop](tunnel.md#the-reconnect-loop).
- `--direct` trusts the first instance with your forwarded agent.

## Explain it

Add `--explain`. `ck` prints the `rsync` command and starts nothing. Between two instances it shows both passes, or with `--direct` the `ssh` command that runs `rsync` on the first instance. `--dry-run --explain` shows `rsync --dry-run`. A full command makes no cloud call. No check runs, so the shown command can fail when you run it.

## Fixes

`Permission denied (publickey)`
: Check that your policy allows `ec2-instance-connect:SendSSHPublicKey` for the user of the entry, and that the entry points to the key that `host add` made.

`rsync: command not found`
: Install `rsync` on the instance.

`a sync for ... is already running`
: Press Ctrl+C in the first terminal, or run the `kill` command in the message.

`ExpiredTokenException`
: Run `ck aws login my-profile`, then sync again.

`ThrottlingException` from `SendSSHPublicKey`
: Wait a minute. `ck` does not try again.
