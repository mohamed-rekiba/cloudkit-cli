# 0010: EC2 Instance Connect gives the SSH key for sync and tunnel

## Status

accepted

## Decision

`ck aws ec2 tunnel` and `ck aws ec2 sync` log in with a key that EC2 Instance Connect pushes on each connect. The key lives 60 seconds in the instance metadata, and no key stays in `authorized_keys`.

- `ck aws ec2 proxy` is the `ProxyCommand` of the host entry. It pushes the public key with `SendSSHPublicKey`, then opens an SSM session with the document `AWS-StartSSHSession`.
- The limits of a tunnel live in two places: an sshd `Match User` block on the instance, and the IAM condition `ec2:osuser` on the developer.
- `ck aws ec2 prepare` sets up the instance once, over SSM. It installs the Instance Connect agent when it is missing, makes the tunnel user with no password, writes `/etc/ssh/sshd_config.d/60-cloudkit-tunnel.conf`, checks it with `sshd -t` and `sshd -T`, and reloads sshd. It prints the IAM policy for the developers.
- `ck aws ec2 host add` writes the key pair and the host entry on the laptop. With `--tunnel`, the entry is for a tunnel: it logs in as the tunnel user and has a `RemoteForward`.
- The setup needs no Terraform.

The `Match` block for the tunnel user allows remote forwarding of one port (`AllowTcpForwarding remote` and `PermitListen`), and sets `ForceCommand /bin/false` and `PermitTTY no`, so the user can open a forward and run nothing.

## Why

- A long-lived key needs a place on each instance, and someone to find and remove it. With a pushed key, access is an IAM permission. Removing a developer from the policy ends access at once, and CloudTrail records each push with the IAM identity.
- A pushed key cannot carry options such as `restrict` or `permitlisten`, because the agent gives sshd the key with no options. So the limits go to sshd and to IAM.
- `prepare` checks the result with `sshd -T` for the tunnel user. A file that sshd does not read, or a limit that another setting undoes, shows before the reload.
- AWS documents the pairing of EC2 Instance Connect with SSM, and `ssh` expands `%r` in a `ProxyCommand`, so one `ProxyCommand` serves `ssh`, `scp`, `rsync`, and editors that use SSH.

We weighed:

- **A key pair on the instance, with `authorized_keys` options.** It can limit a key, but it needs a way to put the key on each instance and to remove it, and nothing tells who holds a key.
- **Terraform for the setup of the instance.** It needs a state, and a person to run it for each instance. A command that the owner of the instance runs fits the daily work better.
- **EC2 Instance Connect Endpoint.** It needs an endpoint in each VPC, and the work already runs over SSM.

## Cost

- Each connect makes one more AWS call. On a throttle, `proxy` stops and shows the message of AWS. It does not try again.
- `prepare` supports Amazon Linux 2023. Amazon Linux 2 has OpenSSH 7.4, with no `PermitListen` and no `Include`, so `prepare` stops there. `host add` for a sync still works. OpenSSH older than 8.2 stops `prepare` too.
- `prepare` changes sshd on a live instance. It shows the plan and asks first. When `sshd -t` or `sshd -T` fails, it puts the old file back and reloads nothing.
- Developers need `ec2-instance-connect:SendSSHPublicKey` and `ssm:StartSession`. `prepare` prints the policy.
- Dependencies: the SDK packages `ec2instanceconnect` and `ssm`.

## Where

- [../ssh.md](../ssh.md), [../ec2-tunnel.md](../ec2-tunnel.md)
- [../commands.md](../commands.md)
- `internal/cloud/aws/proxy.go`, `internal/cloud/aws/setupscript.go`, `internal/cli/awscmd/ec2cloud.go`
