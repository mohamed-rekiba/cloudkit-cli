# Get started

This page takes you from a new terminal to a shell on an instance. You need `ck` installed and loaded in your shell. See [Install](install.md).

## 1. Start a session

A session is the cloud, the profile, the region, and the account of one terminal.

=== "AWS"

    ```sh
    ck aws session
    ```

    `ck` shows a list of your SSO profiles. Pick one. It logs in when the login has ended, and shows the account:

    ```text
    ╭  AWS  session
    │
    │ ✔ Checked the credentials  my-profile · us-east-1 0.84s
    │
    │ ✔ Session ─────────────────────────────────────────────────────────────╮
    │   Account       1111-1111-1111                                         │
    │   Profile       my-profile                                             │
    │   Region        us-east-1                                              │
    │   Identity ARN  arn:aws:sts::111111111111:assumed-role/my-role/my-user │
    │   Expires       2025-01-15T17:30:00Z (in 42 min)                       │
    ├────────────────────────────────────────────────────────────────────────╯
    ╰
    ```

    To skip the list, name the profile: `ck aws session my-profile`.

=== "Google Cloud"

    ```sh
    ck gcp session
    ```

    `ck` shows a list of your gcloud configurations. Pick one. It activates the configuration, logs in when the login has ended, and shows the account and the project.

Your prompt now starts with the session, for example `[my-profile:us-east-1] ~/work $`.

## 2. List instances

```sh
ck aws ec2 ls
ck gcp gce ls
```

The list is a table on stdout:

```text
NAME         ID                   STATE    TYPE      PRIVATE IP  PUBLIC IP    ZONE        AGE
my-instance  i-0123456789abcdef0  running  t3.micro  10.0.0.12   203.0.113.7  us-east-1a  3d
```

Use `-o json` to get JSON for a script. To narrow the list, use `--state running`, `--name 'web-*'` (AWS), or `--tag k=v`.

## 3. Open a shell

```sh
ck aws ec2 ssh my-instance
ck gcp gce ssh my-instance --iap
```

On AWS, `ck` opens an SSM shell. The instance needs no public IP and no open port 22. Type `exit` to leave. To run one command, put it after `--`:

```sh
ck aws ec2 ssh my-instance -- df -h
```

With no instance name, `ck` shows a list of the running instances.

## A session for each terminal

Each terminal keeps its own session. A switch in one terminal leaves the others as they are. One terminal can work in AWS `my-profile` while another works in the GCP project `my-project`. A new terminal starts with no session.

## Next steps

- [Sessions and terminals](concepts/sessions.md): switch profiles, change the region, and log out.
- Port forward on [AWS](aws/port-forward.md) or [Google Cloud](gcp/port-forward.md): reach a port on an instance, or a database behind it.
- Tunnel on [AWS](aws/tunnel.md) or [Google Cloud](gcp/tunnel.md): reach a port on your machine from an instance.
- [Sync between clouds](sync-between-clouds.md): copy files to an instance, or between two instances.
- [Reference](reference.md): the commands of `ck` and the global flags. Each cloud has its own command reference.
