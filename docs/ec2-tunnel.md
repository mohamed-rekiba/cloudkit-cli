# Send API traffic to your laptop

The EC2 tunnel sends API requests to an app that runs on your laptop. You debug your code while it answers calls that come through the API.

The requests take the normal path: API Gateway, a VPC link, the Application Load Balancer (ALB), then the EC2 instance. API Gateway accepts calls only from allowed IP ranges, such as your corporate network. The tunnel does not change that. Use the tunnel in non-production environments only.

Three commands set it up:

| Who | Command | How often |
|---|---|---|
| The instance owner | `ck aws ec2 prepare` | Once for each instance |
| Each developer | `ck aws ec2 host add --tunnel` | Once |
| Each developer | `ck aws ec2 tunnel` | Each day |

The instance needs no inbound SSH port and no key on its disk.

- [How it works](#how-it-works)
- [Set up the AWS side](#set-up-the-aws-side-instance-owner)
- [Prepare the instance](#prepare-the-instance-instance-owner)
- [Developer setup](#developer-setup)
- [Daily use](#daily-use)
- [Limits and safety](#limits-and-safety)
- [Fix a problem](#fix-a-problem)

## How it works

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="diagrams/ec2-tunnel-dark.svg">
  <img alt="A request from a client on an allowed IP range goes to API Gateway, through a VPC link to the load balancer, and to port 8080 of the EC2 instance. From there it goes through the SSM session that ck opened, to your app on localhost:8080." src="diagrams/ec2-tunnel.svg">
</picture>

Your laptop opens the tunnel first. `ck aws ec2 tunnel` runs `ssh`, and `ssh` starts an SSM session to the instance. SSM (AWS Systems Manager Session Manager) carries the connection over outbound HTTPS. The SSM agent on the instance joins it to `sshd` on port 22. Then `sshd` listens on port 8080 on the instance, and sends what arrives there back to your laptop. This is a remote forward, and the `RemoteForward` line of the host entry sets it.

With the tunnel open, a request takes this path:

1. A client on an allowed IP range calls the API. API Gateway rejects every call from another range.
2. API Gateway sends the request through a VPC link to the ALB, inside the VPC.
3. The ALB sends it to its target group, which points to the EC2 instance on port 8080.
4. `sshd` on the instance takes the request on port 8080.
5. `sshd` sends it through the tunnel to `localhost:8080` on your laptop.

The response goes back the same way.

### How the login works

You log in to AWS with SSO, and the tunnel still needs an SSH key. Two parts check two different things:

- SSM checks your AWS login. Your IAM role decides if you can open a session to the instance.
- `sshd` checks your SSH key. `sshd` knows nothing about IAM or SSO.

`ck` makes the key for you and keeps it short-lived on the instance. On each connection, `ck aws ec2 proxy` pushes your public key to the instance with EC2 Instance Connect. The instance accepts it for 60 seconds, which is enough to log in. No key stays on the instance. To end the access of a person, remove the person from the IAM policy. [ssh.md](ssh.md) has the detail of the keys and the host entry.

## Set up the AWS side (instance owner)

`ck` does not create the AWS resources of this section. The instance owner makes them once for each environment, in the AWS console or with the AWS CLI. Developers go to [Developer setup](#developer-setup).

### Step 1: the API Gateway part

- An API Gateway REST API with a resource policy that allows only your allowed IP ranges. See [the resource policy](#the-resource-policy).
- A VPC link from API Gateway to the ALB. The security group of the ALB must allow only the security group of the VPC link, so that every request comes through API Gateway. An internal ALB alone is not enough: a host in the VPC, in a peered VPC, or on a VPN can still reach it and skip the IP check.
- An API resource for the tunnel, such as `/dev-tunnel/{proxy+}`, with a private integration through the VPC link.

### Step 2: the instance

1. Pick a private subnet with outbound HTTPS to SSM, through a NAT gateway or VPC endpoints. Its Availability Zone must be on in the ALB, or the ALB does not send requests to the instance.
2. Start an Amazon Linux 2023 instance in that subnet. Give it no public IP and no key pair. Amazon Linux 2 works for a sync, and does not fit the tunnel: see [Prepare the instance](#prepare-the-instance-instance-owner).
3. Set `HttpTokens` to `required` (IMDSv2), and turn on disk encryption.
4. Give it an instance profile whose role has the AWS managed policy `AmazonSSMManagedInstanceCore`, so that the SSM agent can connect.

The instance must show as a managed node in Systems Manager (Fleet Manager) before you go on.

### Step 3: the security groups

The security group of the instance needs:

- Inbound TCP on the tunnel port (8080 by default) from the security group of the ALB only. No other inbound rule.
- Outbound TCP on port 443, for SSM.

The security group of the ALB needs an outbound rule for TCP on the tunnel port to the security group of the instance.

```sh
aws ec2 authorize-security-group-ingress --group-id <instance-sg-id> \
  --protocol tcp --port 8080 --source-group <alb-sg-id>
aws ec2 authorize-security-group-egress --group-id <instance-sg-id> \
  --protocol tcp --port 443 --cidr 0.0.0.0/0
aws ec2 authorize-security-group-egress --group-id <alb-sg-id> \
  --protocol tcp --port 8080 --source-group <instance-sg-id>
```

A new security group allows all outbound traffic. Run the second command only if you removed that rule.

### Step 4: the target group and the listener rule

1. Make a target group of type `instance`, protocol `HTTP`, in the VPC of the ALB. The port is the tunnel port. Set the health check path to a path that your app answers.
2. Register only the tunnel instance, on the tunnel port.
3. Add a rule to the ALB listener that forwards one path to this target group.

```sh
aws elbv2 create-target-group --name ec2-tunnel-8080 --protocol HTTP --port 8080 \
  --target-type instance --vpc-id <vpc-id> --health-check-path /
aws elbv2 register-targets --target-group-arn <target-group-arn> \
  --targets Id=i-0123456789abcdef0,Port=8080
aws elbv2 create-rule --listener-arn <listener-arn> --priority <free-priority> \
  --conditions Field=path-pattern,Values='/dev/dev-tunnel/*' \
  --actions Type=forward,TargetGroupArn=<target-group-arn>
```

Two rules for the path:

- Use a path for the tunnel only, or a listener for the tunnel only. A pattern such as `/*` on a shared listener also takes requests meant for other targets.
- Match the path that the ALB sees. In a private integration, API Gateway adds the stage name to the path. For the `dev` stage, a call to `/dev-tunnel/orders` reaches the ALB as `/dev/dev-tunnel/orders`, so the pattern is `/dev/dev-tunnel/*`. Or remove the stage name with a parameter mapping that overrides `$context.requestOverride.path`, and match the path without it.

### The resource policy

The resource policy of the API denies every call that does not come from an allowed IP range:

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Principal": "*",
      "Action": "execute-api:Invoke",
      "Resource": "execute-api:/*"
    },
    {
      "Effect": "Deny",
      "Principal": "*",
      "Action": "execute-api:Invoke",
      "Resource": "execute-api:/*",
      "Condition": {
        "NotIpAddress": {
          "aws:SourceIp": ["203.0.113.0/24", "198.51.100.0/24"]
        }
      }
    }
  ]
}
```

- Replace the two ranges with the public IP ranges that may call the API, such as your corporate network, in CIDR form.
- The `Allow` statement is for an API without IAM authorization. When your API uses IAM authorization, keep its own `Allow` statements and add only the `Deny` statement.
- For a private API, deny calls when `aws:SourceVpce` is not the ID of your trusted VPC endpoint, and use `aws:VpcSourceIp` with the private IP ranges of the clients.
- Deploy the API again after each change to the resource policy. A change has no effect until you deploy.

## Prepare the instance (instance owner)

`prepare` sets up the instance once, over SSM. You need AWS credentials that can run SSM commands on it: `ssm:SendCommand`, and `ssm:GetCommandInvocation` to read the result. The instance must run.

```sh
ck aws ec2 prepare my-instance --profile my-profile --region us-east-1
```

With no instance name, a terminal shows a pick list of the running instances. `ck` shows a plan, and asks before it runs the script. `--yes` answers yes. `--dry-run` prints the script and changes nothing. `--tunnel-user` and `--port` change the user (default `tunnel`) and the port (default 8080).

The script takes these steps:

1. It checks the system. It supports Amazon Linux 2023.
2. It installs the EC2 Instance Connect agent when it is missing.
3. It checks that `sshd` can hold the tunnel limits: OpenSSH 8.2 or newer, and an `Include` of `/etc/ssh/sshd_config.d/` in `/etc/ssh/sshd_config`.
4. It makes the OS user `tunnel`, with no password and `/sbin/nologin` as its shell.
5. It writes `/etc/ssh/sshd_config.d/60-cloudkit-tunnel.conf`. The file lets the user `tunnel` open one remote forward, on the tunnel port, and nothing else: no shell, no command, and no other forward. [ssh.md](ssh.md#the-sshd-file-of-prepare) lists each line, and says why `GatewayPorts clientspecified` is there.
6. It checks the result with `sshd -t` and `sshd -T`. When a check fails, it puts the old file back and does not reload `sshd`.
7. It reloads `sshd`, only when something changed.

A second run changes nothing. Amazon Linux 2 has OpenSSH 7.4, which has no `PermitListen`, so the script stops there before it makes the user `tunnel`. A sync entry still works on Amazon Linux 2.

At the end, `prepare` prints the IAM policy for the developers on stdout. It allows:

- `ec2-instance-connect:SendSSHPublicKey` for the OS users `tunnel` and `ec2-user`, on this instance only.
- `ssm:StartSession` on the instance and on the document `AWS-StartSSHSession`.
- `ssmmessages:OpenDataChannel` for the own session of the developer.

With SSO, add the policy to the permission set as an inline policy. Drop `ec2-user` from the condition when a developer needs no sync.

Send each developer the instance name or ID, the account, and the region.

## Developer setup

Do these steps once. You need the policy from the instance owner, and these tools:

| Tool | Install on macOS |
|---|---|
| AWS CLI v2 | `brew install awscli` |
| Session Manager plugin | `brew install --cask session-manager-plugin` |
| OpenSSH client | In macOS |
| `ck` | `brew install --cask mohamed-rekiba/tap/cloudkit`, or `curl -fsSL https://mohamed-rekiba.github.io/cloudkit-cli/install.sh \| sh` |

`ck doctor` checks the tools and names the fix for each tool that is missing. [release.md](release.md) lists the other ways to install `ck`.

### Step 1: log in

```sh
ck aws session
```

Pick the profile of the account of the instance.

### Step 2: add the host entry

```sh
ck aws ec2 host add --tunnel my-instance --profile my-profile --region us-east-1
```

With no instance name, `ck` shows a pick list. The command:

- Makes a key pair for the entry, in `~/.ssh/cloudkit/ec2-tunnel`.
- Writes the entry `ec2-tunnel` to `~/.config/cloudkit/ssh_config`.
- Adds one `Include` line at the top of `~/.ssh/config`, after it asks. It changes no other line.
- Runs `ck doctor --host ec2-tunnel` on the entry.

`--port` sets another tunnel port, and `--host` sets another name for the entry. `--dry-run` shows each change and changes nothing. The entry looks like this:

```sshconfig
Host ec2-tunnel
    HostName i-0123456789abcdef0
    User tunnel
    IdentityFile ~/.ssh/cloudkit/ec2-tunnel
    RemoteForward 0.0.0.0:8080 localhost:8080
    ServerAliveInterval 30
    ExitOnForwardFailure yes
    ProxyCommand ck aws ec2 proxy %h %p --user %r --key ~/.ssh/cloudkit/ec2-tunnel.pub --profile my-profile --region us-east-1
```

- `HostName` is the instance ID, not an IP address.
- `RemoteForward 0.0.0.0:8080 localhost:8080` sends traffic from port 8080 on the instance to `localhost:8080` on your laptop.
- `ExitOnForwardFailure` makes `ssh` exit when `sshd` cannot open port 8080, so the tunnel never runs without its forward.

### Step 3: test the connection

```sh
ck doctor --host ec2-tunnel
```

`ck doctor` checks the tools, the host entry, and your AWS credentials, and names the fix for each problem. The user `tunnel` cannot run a command on the instance, so `ssh ec2-tunnel <command>` does not work. That is on purpose.

To remove the entry later, run `ck aws ec2 host rm ec2-tunnel`. `ck aws ec2 host ls` lists your entries.

## Daily use

1. Start your app on `localhost:8080`, and check it:

   ```sh
   curl -i http://localhost:8080/
   ```

2. Start the tunnel:

   ```sh
   ck aws ec2 tunnel
   ```

   The command opens the entry `ec2-tunnel`. To open another entry, name it: `ck aws ec2 tunnel my-host`.

3. Test the full path from a machine on an allowed IP range. Use the invoke URL of the API Gateway stage, and the API resource of the tunnel. The request must show up in the log of your app.

4. Press Ctrl+C when you are done. A closed tunnel is a normal end, so the exit code is 0.

What `ck aws ec2 tunnel` does:

- It checks your AWS credentials first. When an SSO session has expired, it runs `aws sso login` for the profile.
- It allows one tunnel for each host entry on your machine. A second `ck aws ec2 tunnel` for the same entry stops, and names the process ID of the first one. See [behaviour.md](behaviour.md#locks).
- It warns when the forward binds to the loopback of the instance only, because the ALB cannot reach such a forward.
- It never runs a command on the instance, and never stops a session there.
- When the connection drops, it connects again after 5 seconds, and waits up to 30 seconds between tries. It stops after 5 failed tries in a row. See [behaviour.md](behaviour.md#the-reconnect-loop).
- When `ssh` shows `remote port forwarding failed`, another session holds the port. `ck` stops at once and does not try again, so it never takes the port when the other session closes. A dead session of your own closes within about 90 seconds.

## Limits and safety

- Use the tunnel in non-production environments only. Requests from the API reach your laptop. Do not send production traffic or production data through it.
- One developer at a time. Only one tunnel can hold port 8080 on the instance. Agree with your team who uses it.
- With no tunnel, nothing listens on port 8080, and the ALB returns `502 Bad Gateway`.
- The ALB sends its health checks through the tunnel. Make your app answer the health check path, or the target shows as unhealthy.
- The `sshd` limits are for the user `tunnel`. That user can open one remote forward on the tunnel port, and cannot run a command. The other users of the instance keep their normal `sshd` settings.
- `sshd` listens on all addresses of the instance for the forward, because `prepare` sets `GatewayPorts clientspecified` and the host entry asks for `0.0.0.0`. The security group keeps other hosts away from your laptop, so keep it open to the ALB only.
- The IAM policy decides who gets in. The condition `ec2:osuser` limits the OS users that a developer may push a key for. The SSM document `AWS-StartSSHSession` takes any port number, so give the policy only to people who may open SSM sessions to the instance.
- Close the tunnel when you are done. An open tunnel keeps a session open to the instance.

## Fix a problem

Run `ck doctor --host ec2-tunnel` first. Each failed row names the fix. Add `--verbose` to a `ck` command to see each tool call.

### The tunnel

`Permission denied (publickey)`

1. Ask the instance owner if `prepare` ran on this instance.
2. Check that your IAM policy allows `ec2-instance-connect:SendSSHPublicKey` for the OS user `tunnel` on this instance.
3. Check that the host entry has `User tunnel`, and that `IdentityFile` points to the key that `host add` made.

`AccessDeniedException` from `StartSession` or `SendSSHPublicKey`

Your role lacks the developer policy, or the policy names another instance. Ask the instance owner.

`ThrottlingException` from `SendSSHPublicKey`

AWS got too many key pushes. `ck` does not try again. Wait a minute, then start the tunnel again. When the error stays, ask AWS Support to raise the limit.

`remote port forwarding failed for listen port 8080`

Something on the instance holds port 8080. It can be the tunnel of another developer, or a dead session of your own.

1. Ask your team if someone else has a tunnel open. If so, wait until they close it, and agree who uses the tunnel next. Do not stop their session.
2. If nobody has a tunnel open, the session is dead. `sshd` closes it within about 90 seconds. Wait, then start the tunnel again.
3. If the error stays, ask the instance owner to check the port on the instance with `sudo ss -ltnp 'sport = :8080'`. Only the instance owner decides whether to stop the process.

`ssh` hangs, or shows `Connection timed out during banner exchange`

Too many SSM sessions are open to the instance. Find the old processes on your laptop, then stop them:

```sh
ps aux | grep -E 'ck aws ec2 tunnel|session-manager-plugin'
```

`session-manager-plugin is not installed`

Install the Session Manager plugin. See [Developer setup](#developer-setup).

`ExpiredTokenException`, or `Token has expired`

Your SSO session has expired. Run `ck aws login my-profile`, then start the tunnel again.

`a tunnel for 'ec2-tunnel' is already running`

The lock of the entry is held. The message names the process ID and a command that stops it. Press Ctrl+C in the terminal of the first tunnel instead, when you can.

### The API

`403 Forbidden` from API Gateway

The call did not come from an allowed IP range. API Gateway rejects such calls on purpose, through [the resource policy](#the-resource-policy). Call the API from a machine on an allowed range.

`502 Bad Gateway`

The ALB cannot get a response on port 8080. Check these in order:

1. The tunnel runs, and shows no errors.
2. Your app runs on `localhost:8080`.
3. The security group of the ALB allows outbound traffic to the instance on port 8080. See [Step 3](#step-3-the-security-groups).

The call does not reach your laptop, and the tunnel shows no errors

The listener rule does not match the path that the ALB sees, so the ALB sends the request to its default action. API Gateway adds the stage name to the path: for the `dev` stage the ALB sees `/dev/dev-tunnel/...`. Ask the instance owner to check the path pattern of the listener rule. See [Step 4](#step-4-the-target-group-and-the-listener-rule).

`504 Gateway Timeout`

Your app took too long to answer. API Gateway and the ALB each have a time limit for a response. Make the request faster, or check that a debugger has not stopped your app.

### `prepare`

`prepare` stops with a message about the system or about `sshd`

The script stops before it changes `sshd` when the system does not fit, and it puts the old file back when a check of the `sshd` settings fails. Read the message. On Amazon Linux 2 the tunnel part does not fit. A setting on the image can win over the file of `prepare`: use the default Amazon Linux 2023 image, or ask the owner of the image to remove that setting.

`prepare` cannot reach the instance

The SSM agent did not come online. Check that the instance profile has `AmazonSSMManagedInstanceCore`, and that the subnet has outbound HTTPS to SSM.
