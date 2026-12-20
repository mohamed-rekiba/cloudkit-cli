# Port forward

`ck gcp gce port-forward` opens a port on your machine that reaches a port on a GCE instance, over IAP.

## What it does

It runs `gcloud compute start-iap-tunnel` and keeps it open. A client on your machine connects to `localhost:<port>`, and IAP carries the traffic to the port on the instance. When the tunnel ends, `ck` starts it again. Press Ctrl+C to close it. A closed port forward is a normal end, so the exit code is 0.

## Why use it

- The instance needs no public IP and no open port 22.
- A database or a web app on the instance is a port on `localhost`.
- It needs no host entry and no key.

## When to use something else

- To send a port of the instance to your machine, use the [tunnel](tunnel.md). A port forward goes the other way.
- To copy files, use [sync](sync.md).
- For a shell, use `ck gcp gce ssh`. See [GCE](gce.md#ssh).

## How it works

![Your app connects to a local port. gcloud, kept up by ck, opens an IAP tunnel to the port on the GCE instance in Google Cloud.](../diagrams/gcp-port-forward.svg#only-light)
![Your app connects to a local port. gcloud, kept up by ck, opens an IAP tunnel to the port on the GCE instance in Google Cloud.](../diagrams/gcp-port-forward-dark.svg#only-dark)

`ck` runs this command, with `--project` added when you pass it:

```text
gcloud compute start-iap-tunnel my-instance 5432 --local-host-port=localhost:15432 --zone us-central1-a
```

The port forward always goes through IAP. It has no `--iap` flag.

## Set up

You need `gcloud` on your machine and a session. See [Login and sessions](login.md). Run `ck doctor` to check the tools.

## Use it

```sh
ck gcp gce port-forward my-instance --remote 8080
ck gcp gce port-forward my-instance --remote 5432 --local 15432 --zone us-central1-a
```

`--remote` is the port on the instance. It is required. `--local` is the port on your machine, and it defaults to `--remote`. Both are numbers from 1 to 65535. Then connect to `localhost:15432`.

With no instance, a terminal shows a pick list of the running instances.

While it runs, `ck` prints `Forwarding localhost:15432 -> my-instance:5432 through IAP. Press Ctrl+C to close.`

## Rights and needs

- A session, and a token that works. `ck` checks the token first. In a terminal, a dead token starts `gcloud auth login`. Without a terminal, the command fails and names `gcloud auth login`.
- The role IAP-secured Tunnel User (`roles/iap.tunnelResourceAccessor`) on the instance or the project. It holds the permission `iap.tunnelInstances.accessViaIAP`.
- A firewall rule that lets IAP reach the port: ingress from `35.235.240.0/20` to the port of `--remote`. `ck` does not check it.

## Limits and safety

- The forward listens on `localhost`. Another host cannot use it.
- The forward starts again after it drops. After 5 failed tries in a row, `ck` stops. See [Reconnects](../concepts/reconnects.md).
- A port forward takes no lock. Two runs need two local ports.
- `--local` and `--remote` are the only ways to name ports. The forward reaches the instance, and no host behind it.

## Explain it

```sh
ck gcp gce port-forward my-instance --zone us-central1-a --remote 5432 --explain
```

```text
gcloud compute start-iap-tunnel my-instance 5432 --local-host-port=localhost:5432 --zone us-central1-a
```

A name with `--zone` is a full command: it makes no call and does not check the token. A name with no `--zone` makes one read call to find the zone and fills it in. The shown command runs once. The reconnect loop is part of `ck`. See [Explain a command](../concepts/explain.md).

## Fixes

| You see | Fix |
|---|---|
| `No session in this terminal.` | Run `ck gcp session`. |
| `gcloud credentials are not valid` | Run `gcloud auth login`, or `ck gcp session`. |
| `--remote` is missing or not a port | Pass `--remote` with a number from 1 to 65535. |
| The port is in use on your machine | Pick another `--local` port. |
| The forward ends and starts again, then `Giving up after 5 failed tries` | Check that the instance runs, that your account may use IAP for it, and that the network lets IAP reach the port. Run with `--verbose`. |
