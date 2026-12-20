# Reconnects and locks

## The reconnect loop

A tunnel, a sync, and a port forward run in the reconnect loop. One try is one connection, from start to drop. After a failed try, the loop waits and tries again.

![The reconnect loop: a try, a wait that grows from 5 to 30 seconds, and the end after 5 failed tries in a row.](../diagrams/reconnect-loop.svg#only-light)
![The reconnect loop: a try, a wait that grows from 5 to 30 seconds, and the end after 5 failed tries in a row.](../diagrams/reconnect-loop-dark.svg#only-dark)

| Rule | Value |
|---|---|
| First wait | 5 seconds. |
| The wait doubles each time, up to | 30 seconds (5, 10, 20, 30). |
| Jitter | Each wait is shorter by up to a fifth, so two clients that dropped together do not try again together. |
| Reset | A try that ran for 60 seconds or more resets the wait to 5 seconds, and the count of failed tries to 0. |
| Give up | After 5 failed tries in a row. |
| Wait between passes of `sync --watch` | 5 seconds. |
| Connect limit | `ConnectTimeout=20`. |
| Keep-alive | `ServerAliveInterval=10` and `ServerAliveCountMax=3`. |

On a drop, `ck` prints why and the wait:

```text
Tunnel dropped (ssh exit 255). Reconnecting in 5s...
```

After the fifth failed try, it prints the end, and the command exits with the code of the last try:

```text
Giving up after 5 failed tries (ssh exit 255). Check the instance, its agent, and your key.
```

A wrong key, a stopped instance, and a broken agent fail like a dropped link. So the count is what stops the loop.

Ctrl+C ends the loop, and the command exits with 0.

### What counts as a failed try

- **Tunnel (`ssh`).** An exit of 0 is a clean end. Any other code is a drop, and the loop tries again.
- **Sync (`rsync`).**

  | Exit code | Meaning | What the loop does |
  |---|---|---|
  | 0 | Done. | Ends, or runs again after 5 seconds with `--watch`. |
  | 24 | A source file vanished during the run. | The same as 0. |
  | 10, 12, 30, 35, 255 | The link or the socket failed, or timed out. | Tries again. |
  | Any other | A problem that another try cannot fix. | Stops, and exits with that code. |

- **Port forward (SSM or IAP).** Every end is a drop. An SSM session ends when it idles, and an IAP tunnel ends with its connection. The loop always tries again, until Ctrl+C or the fifth failed try.

### A port that is held

When `ssh` prints `remote port forwarding failed`, another session holds the port. The tunnel stops at once, with no other try:

```text
✗ another session holds port 8080 on the instance. A dead session of your own closes within about 90 seconds. Ask your team if someone else has a tunnel open, then start the tunnel again
```

Another try would take the port when the other session closes, and traffic would go to your laptop with no notice.

## Locks

A lock is a file that stops a second run of the same job. It sits in `TMPDIR`, else the temp folder of the system.

| Job | Lock file | One run for each |
|---|---|---|
| `tunnel` | `cloudkit-tunnel-<host>.lock` | host entry |
| `sync` | `cloudkit-sync-<host>-<checksum>.lock` | remote path, in both directions |

The checksum is of the remote path without trailing slashes. So `/data` and `/data/` share a lock, and `/a/b` and `/a_b` do not. A port forward takes no lock.

A second start fails at once. The message has the process ID of the holder and the command to stop it (`kill <pid>`, or `taskkill /PID <pid>` on Windows):

```text
✗ a tunnel for 'my-host' is already running (pid 4242). Close it with Ctrl+C in its terminal, or run: kill 4242
```

The system releases a lock when its holder ends, so a lock of a process that died never blocks.

A sync between two instances takes the lock of both paths, in the order of the host entry names. Two runs that name the same pair in opposite order never wait for each other. When the second lock is held, the run releases the first and fails. Two paths on one host entry is an error.

`tunnel` and `sync` read the host entry, take the lock, and only then check the credentials. A second start with expired credentials fails with the lock message and runs no login.
