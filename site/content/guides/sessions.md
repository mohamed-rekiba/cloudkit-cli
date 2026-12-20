# Sessions and terminals

A session is the cloud, the profile or configuration, the region, and the account of one terminal. Each terminal has its own session.

## How it works

A program cannot change the variables of the shell that started it. So `ck` writes a small file, and the shell hook (a small piece of code in your startup file) loads it before the next prompt. `ck shell install` adds the hook. See [Install](../install.md).

## Commands

| Command | What it does |
|---|---|
| `ck aws session [profile]` | Pick an SSO profile, log in when needed, and set the terminal to it. |
| `ck aws switch [profile]` | Pick any profile, and set the terminal to it. |
| `ck aws region <name>` | Change the region of this terminal. |
| `ck aws whoami` | Show the account, the role, and the time left. It never logs in. |
| `ck aws login [profile]` | Run `aws sso login` only. It changes no variable. |
| `ck aws logout` | Clear the AWS variables of this terminal. |
| `ck gcp session [configuration]` | Pick a gcloud configuration, activate it, and log in when needed. |
| `ck gcp switch [configuration]` | Pick a configuration. It never logs in. |
| `ck gcp logout` | Clear the gcloud variables of this terminal. |

With no argument, a command shows a list. The row in use has the label `current`, and the cursor starts on it.

```text
│ ◆ Pick an AWS profile  ↑↓ move · / filter · enter pick
│     PROFILE     ACCOUNT         REGION
│   ○ my-dev      2222-2222-2222  us-east-1
│ > ● my-profile  1111-1111-1111  us-east-1  current
```

## The prompt

When `AWS_PROFILE` is set, the prompt starts with `[<profile>:<region>] `. When a GCP session is on, a second part follows: `[gcloud:<account>:<project>] `.

## The session of two clouds

One terminal can hold an AWS session and a GCP session at the same time. They do not touch each other.

## Run any program with the session

```sh
ck aws exec -- terraform plan
ck gcp exec -- terraform plan
```

The program gets the variables of the session. The exit code is the one of the program.

A command that `ck` does not have goes to the cloud tool with the session:

```sh
ck aws s3 ls        # runs: aws s3 ls
ck gcp compute zones list
```

## No session

A command that calls the cloud stops when the terminal has no session:

```text
✗ No session in this terminal.
  try: ck aws session
```

Run the command in the hint. A variable that the terminal inherited, such as `AWS_PROFILE`, is no session once the shell hook is loaded.

## Short names

`ck shell install --aliases` adds `ec2`, `ecs`, `gce`, and `mig` as short names for `ck aws ec2`, `ck aws ecs`, `ck gcp gce`, and `ck gcp mig`.
