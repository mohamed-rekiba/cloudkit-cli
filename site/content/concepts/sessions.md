# Sessions and terminals

A session is the cloud login of one terminal: the profile or configuration, the region, and the account. Each terminal has its own session. A switch in one terminal leaves the other terminals as they are.

To get this, you load `ck` in your shell once with `ck shell install`. See [Install](../install.md).

## Why you need the prompt hook

A program cannot change the variables of the shell that started it. So `ck` writes the new variables to a small file. The prompt hook is a piece of code in your shell. It loads that file before the next prompt, and the variables change in your open terminal.

`ck shell install` adds the prompt hook.

```sh
ck shell install
ck shell install zsh --print
ck shell install bash --rc ~/.bashrc --yes
```

| Flag | What it does |
|---|---|
| `--print` | Show the target file and the line. Change nothing. |
| `--rc <file>` | Use this startup file. |
| `--aliases` | Also add the short names `ec2`, `ecs`, `gce`, and `mig`. |
| `--yes` | Answer yes to every question. |

The shells are `zsh`, `bash`, and `powershell`. With no name, `ck` uses PowerShell on Windows, and the shell in `SHELL` on other systems. fish is not supported for the prompt hook.

The command does two things:

1. It writes the shell file in the config folder of Cloud Kit (`~/.config/cloudkit/shell/`, or `%APPDATA%\cloudkit\shell` on Windows). The shell file holds the prompt hook and the tab completion. `ck` owns it: do not edit it.
2. It adds one marked line to your startup file (for example `~/.zshrc`). The line loads the shell file.

The command asks first and names the file. The default answer is yes. It adds the line once, so you can run it again. When your startup file is a link, `ck` asks before it edits the real file, and the default answer is no. On a no, `ck` writes the shell file, leaves the link alone, and prints the block to add by hand.

When the command ends, it tells you how to load the file in the open terminal: `source <file>`. A terminal that you open later loads it by itself.

## Remove the prompt hook

```sh
ck shell uninstall
```

The command removes the marked line and deletes the shell file. It asks first. `--yes` skips the question. Variables that a session set stay in the terminals that are open. Open a new terminal to clear them.

## The session of each terminal

`ck` keeps one session file for each terminal, named after the process ID of its shell. A switch in terminal A writes the file of terminal A only.

```text
# terminal A
$ ck aws session my-profile
$ ck aws whoami            # acts as my-profile

# terminal B
$ ck aws session my-profile --region us-east-1
$ ck aws whoami            # acts as my-profile, in us-east-1
```

One terminal can hold an AWS session and a Google Cloud session at the same time. They do not touch each other.

A command reads the session of its own terminal only. A variable that the terminal inherited from a parent program, such as `AWS_PROFILE`, is no session once the prompt hook is loaded. A flag such as `--profile` wins over the session.

When a terminal closes, its session files stay on disk. The next session command that saves removes the files of shells that no longer run.

## Session commands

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

With no argument, a command shows a [pick list](pick-lists.md). The row in use has the label `current`, and the cursor starts on it. See [AWS login and sessions](../aws/login.md) and [Google Cloud login and sessions](../gcp/login.md).

## The prompt

When a session is on, the prompt starts with its name:

```text
[my-profile:us-east-1] ~/work $
```

When a Google Cloud session is on, a second part follows: `[gcloud:<account>:<project>] `. After `logout`, the prompt goes back to the one that you had.

## A terminal with no prompt hook

In a terminal that did not load the shell file, `session`, `switch`, `logout`, and `region` change nothing. Each prints a note and exits with 0:

```text
The shell is unchanged. Run `ck shell install` to load ck in your shell, then run this command as `ck`.
```

In a terminal, `ck` then offers to load it for you: "Load ck in your shell now?" The default answer is no. The offer comes once for each machine. A no is saved in `shell-offer-declined` in the cache folder (`~/.cache/cloudkit`). Delete that file to get the offer again.

## A terminal with no session

A command that calls the cloud stops when the terminal has no session of that cloud. A new terminal starts that way.

```text
✗ No session in this terminal.
  try: ck aws session
```

Run the command in the hint. For Google Cloud, it is `ck gcp session`. The exit code is 1. A command that only reads local files, such as `ck aws ec2 host ls`, needs no session.

## Run any program with the session

```sh
ck aws exec -- terraform plan
ck gcp exec -- terraform plan
```

The program gets the variables of the session. The exit code is the one of the program.

A command that `ck` does not have goes to the cloud tool with the session. This is the pass-through:

```sh
ck aws s3 ls        # runs: aws s3 ls
ck gcp compute zones list
```

`ck` passes every word after the cloud as it is, flags included. To see the command without running it, put `--explain` first. See [Explain a command](explain.md).

## Short names

`ck shell install --aliases` adds `ec2`, `ecs`, `gce`, and `mig` as short names for `ck aws ec2`, `ck aws ecs`, `ck gcp gce`, and `ck gcp mig`. To remove them, run `ck shell install` again without `--aliases`.
