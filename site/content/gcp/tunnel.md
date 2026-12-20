# Tunnel

`ck gcp gce tunnel` sends a port of a GCE instance to a port on your machine. It uses the reverse forward of a host entry, over IAP.

## What it does

It runs `ssh -N` on a host entry that has a `RemoteForward`. The SSH link goes through IAP. A caller that reaches the port on the instance reaches your machine. When the link drops, `ck` connects again. Press Ctrl+C to close it. A closed tunnel is a normal end, so the exit code is 0.

## Why use it

- Debug an app on your laptop while real requests reach it.
- The instance needs no public IP.
- One command, with the reconnect loop and the lock of `ck`.

## When to use something else

- To reach a port of the instance from your machine, use the [port forward](port-forward.md). A tunnel goes the other way.
- To copy files, use [sync](sync.md).

## How it works

![A caller reaches port 8080 on the GCE instance. The reverse forward goes through IAP to the ssh program on your machine, which ends at your app on localhost.](../diagrams/gcp-tunnel.svg#only-light)
![A caller reaches port 8080 on the GCE instance. The reverse forward goes through IAP to the ssh program on your machine, which ends at your app on localhost.](../diagrams/gcp-tunnel-dark.svg#only-dark)

The host entry holds the forward and the route:

- `RemoteForward 0.0.0.0:8080 localhost:8080`: port 8080 on the instance reaches port 8080 on your machine.
- `ProxyCommand gcloud compute start-iap-tunnel %h 22 --listen-on-stdin --zone my-zone --project my-project`: the SSH link goes through IAP.

`ck` runs `ssh -N` with `ServerAliveInterval=10`, `ServerAliveCountMax=3`, `ExitOnForwardFailure=yes`, and `ConnectTimeout=20`.

## Set up

1. Sign in: `ck gcp session`. See [Login and sessions](login.md).
2. Run `gcloud compute ssh my-instance --zone us-central1-a` once, so the key `~/.ssh/google_compute_engine` exists.
3. Make the entry:

```sh
ck gcp gce host add --tunnel my-instance --port 8080 --zone us-central1-a --project my-project
```

The default host name is `gce-tunnel`, and the default port is 8080. With OS Login, pass the OS Login name with `--user`. Without it, the user is your local user name.

`ck gcp` has no `prepare` command. It does not change `sshd` on the instance. To let hosts other than the instance reach the port, the instance owner sets `GatewayPorts clientspecified` in `sshd`. By default, `sshd` listens on the loopback of the instance only. See [Host entries](../concepts/host-entries.md).

## Use it

```sh
ck gcp gce tunnel
ck gcp gce tunnel my-host
```

With no name, `ck` opens the entry `gce-tunnel`. While it runs, `ck` keeps one status line up to date with the state, the ports, and the time up.

## Rights and needs

- `gcloud`, `ssh`, and a session.
- The role IAP-secured Tunnel User (`roles/iap.tunnelResourceAccessor`) on the instance or the project. It holds the permission `iap.tunnelInstances.accessViaIAP`.
- A firewall rule that lets IAP reach the port: ingress from `35.235.240.0/20` to the port, such as `22` for SSH. `ck` does not check it.
- Your key on the instance, through OS Login or the metadata. `gcloud compute ssh` sets it.
- The tunnel needs a free port on the instance.

## Limits and safety

- One tunnel runs for each host entry. A second start fails at once, and the message gives the process ID of the first and the command to stop it. The lock is a file named `cloudkit-tunnel-<host>.lock` in the temp folder. The system releases it when the first tunnel ends.
- When the link drops, `ck` waits 5 seconds, then 10, 20, and 30, and tries again. A try that runs for 60 seconds or more resets the wait. After 5 failed tries in a row, `ck` stops with the code of the last try.
- When `ssh` says `remote port forwarding failed`, another session holds the port. The tunnel stops at once, with no other try. A dead session of your own closes within about 90 seconds.
- `tunnel` reads the entry and takes the lock before it checks the token. A second start with a dead token fails with the lock message and runs no login.
- A forward that binds to the loopback of the instance only gives a warning.

## Explain it

```sh
ck gcp gce tunnel my-host --explain
```

It shows the `ssh -N` command with its options and the host entry name. It takes no lock, checks no token, and starts nothing. It still reads your SSH files and checks that `ssh` and `gcloud` exist. The shown command runs once. The reconnect loop and the lock are part of `ck`. See [Explain a command](../concepts/explain.md).

## Fixes

| You see | Fix |
|---|---|
| `the SSH host entry ... does not run gcloud compute start-iap-tunnel` | The entry is not a GCE entry. Run `ck doctor --host my-host`. |
| `no RemoteForward found` | Make the entry with `--tunnel`: `ck gcp gce host add --tunnel my-instance`. |
| `a tunnel for 'my-host' is already running (pid ...)` | Close the first with Ctrl+C in its terminal, or run the `kill` command in the message. |
| `another session holds port 8080 on the instance` | Close the other session, or wait about 90 seconds for a dead one. |
| `Giving up after 5 failed tries` | Check the instance, the key, and your IAP rights. Run `ck doctor --host my-host`. |
| `Permission denied (publickey)` | With OS Login, rerun `host add` with `--user` set to the OS Login name. |
