# Port forward

`ck aws ec2 port-forward` opens a port on your machine that reaches a port on an EC2 instance, on a host behind it, on an RDS database, or on an ElastiCache cache.

## What it does

It starts an SSM session and keeps it open. A client on your machine connects to `localhost:<port>`, and SSM carries the traffic to the target. When the session ends, `ck` starts it again. Press Ctrl+C to close it. A closed port forward is a normal end, so the exit code is 0.

## Why use it

- No open port, no public IP, and no SSH key. The instance needs only the SSM agent.
- A database or cache in a private subnet is a port on `localhost`.
- `--rds` and `--cache` look up the endpoint and the port, so you do not copy them.

## When to use something else

- To send a port of the instance to your machine, use the [tunnel](tunnel.md). A port forward goes the other way.
- To reach a container in ECS, use `ck aws ecs port-forward`. See [ECS](ecs.md#port-forward).
- To copy files, use [sync](sync.md).
- For a shell, use `ck aws ec2 ssh`. See [EC2](ec2.md).

## How it works

![Your client connects to a local port. With --rds or --cache, ck first looks up the endpoint. Then ck opens an SSM session to the EC2 instance, and the instance reaches the database or the cache.](../diagrams/aws-port-forward.svg#only-light)
![Your client connects to a local port. With --rds or --cache, ck first looks up the endpoint. Then ck opens an SSM session to the EC2 instance, and the instance reaches the database or the cache.](../diagrams/aws-port-forward-dark.svg#only-dark)

`ck` runs `aws ssm start-session`. Without `--host`, the SSM document is `AWS-StartPortForwardingSession`, and the target is a port on the instance. With `--host`, `--rds`, or `--cache`, the document is `AWS-StartPortForwardingSessionToRemoteHost`, and the instance reaches the host for you.

## Set up

You need the AWS CLI v2 and the Session Manager plugin on your machine. Run `ck doctor` to check them. Sign in with `ck aws session`. See [Login and sessions](login.md).

The instance must be a managed node in Systems Manager, so it needs an instance profile with `AmazonSSMManagedInstanceCore` and outbound HTTPS to SSM. For a database or a cache, the security group of the target must accept traffic from the instance.

## Use it

### A port on the instance

```sh
ck aws ec2 port-forward i-0123456789abcdef0 --remote 8080
```

`--remote` is the port on the instance. `--local` is the port on your machine, and it defaults to `--remote`.

### A host that the instance can reach

```sh
ck aws ec2 port-forward i-0123456789abcdef0 --remote 5432 --host my-db.internal
```

### An RDS database

```sh
ck aws ec2 port-forward i-0123456789abcdef0 --rds my-db --local 15432
```

`ck` looks up the RDS DB instance with that identifier, else the DB cluster. A cluster gives its writer endpoint. `--local` defaults to the port of the database.

### An ElastiCache cache

```sh
ck aws ec2 port-forward i-0123456789abcdef0 --cache my-cache --local 16379
```

`ck` looks up the cache by name: a serverless cache first, then a replication group, then a cache cluster.

| Kind | Endpoint |
|---|---|
| Serverless cache | Its endpoint. |
| Replication group | The primary endpoint, or the configuration endpoint in cluster mode. |
| Cache cluster | The configuration endpoint of Memcached, or the endpoint of the one Redis node. |

### Pick from a list

A bare `--rds` or `--cache` shows a pick list. With no instance, a terminal also shows a pick list of the running instances.

```sh
ck aws ec2 port-forward --rds --local 15432
ck aws ec2 port-forward my-instance --cache
```

Put the instance first. A bare flag takes the next word as its value when that word has no dash. So `--rds my-instance` makes `my-instance` the name of the database.

`--rds` and `--cache` exclude `--remote`, `--host`, and each other.

### A container in ECS

```sh
ck aws ecs port-forward --remote 5432 --local 15432
```

See [ECS](ecs.md#port-forward).

## Rights and needs

Your role needs these IAM actions:

- `ssm:StartSession` on the instance, and on the SSM document: `AWS-StartPortForwardingSession` without `--host`, `--rds`, and `--cache`, or `AWS-StartPortForwardingSessionToRemoteHost` with one of them.
- With `--rds`: `rds:DescribeDBInstances` and `rds:DescribeDBClusters`.
- With `--cache`: `elasticache:DescribeServerlessCaches`, `elasticache:DescribeReplicationGroups`, and `elasticache:DescribeCacheClusters`.
- With a name in place of an instance ID: `ec2:DescribeInstances`.

The instance needs the SSM agent. `ssh` plays no part, so there is no host entry and no key.

## Limits and safety

- A cache with encryption in transit needs TLS from the client. Its certificate names the endpoint, not `localhost`. Tell the client the name to check, or turn off the name check for this local forward.
- A replication group in cluster mode sends the client to the address of a node, and the forward does not reach it. Use a client that stays on the one endpoint, or forward to one node with `--host` and `--remote`.
- The forward starts again after it drops. After 5 failed tries in a row, `ck` stops. See the reconnect loop in [Tunnel](tunnel.md#the-reconnect-loop).
- A port forward takes no lock. Two runs need two local ports.

## Explain it

```sh
ck aws ec2 port-forward i-0123456789abcdef0 --remote 5432 --host my-db.internal --local 15432 --explain
```

This prints the native command and starts nothing:

```text
aws ssm start-session --target i-0123456789abcdef0 --document-name AWS-StartPortForwardingSessionToRemoteHost --parameters '{"host":["my-db.internal"],"localPortNumber":["15432"],"portNumber":["5432"]}' --profile my-profile --region us-east-1
```

- A full command makes no cloud call: an instance ID, plus `--host` and `--remote`.
- A missing part is filled in. An instance name, a missing instance, `--rds my-db`, and `--cache my-cache` make `ck` read the cloud, because the answer goes into the command.
- No check runs. The command can still fail when you run it.
- A shown port forward runs once, with no reconnect loop.

## Fixes

`no DB instance or DB cluster named "my-db" in this account and region`
: Check the name in the RDS console, and the `--profile` and `--region`.

`no ElastiCache cache named "my-cache" in this account and region`
: Check the name in the ElastiCache console, and the `--profile` and `--region`.

`the cache or database has no endpoint yet`
: The status is not available. Wait, then run the command again.

`cannot read the endpoint of my-db`
: Your role lacks the `Describe` rights. Pass `--host` and `--remote` to skip the lookup.

`session-manager-plugin is not installed`
: Run `brew install --cask session-manager-plugin`, or see the AWS guide for your system.

`TargetNotConnected`
: The instance is not ready for SSM. The most common cause: the SSM agent cannot reach the endpoints of Systems Manager. Check the route to SSM, the instance profile, the state of the agent, and that `--profile` and `--region` name the account and region of the instance.

The client connects and hangs
: The security group of the database or cache does not accept the instance. Add a rule for the security group of the instance.

`AccessDeniedException` from `StartSession`
: Your role lacks `ssm:StartSession` for this instance or this document.

`ExpiredTokenException`, or `Token has expired`
: Run `ck aws login my-profile`, then start the port forward again.
