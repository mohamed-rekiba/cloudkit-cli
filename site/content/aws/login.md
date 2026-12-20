# Login and sessions

Run `ck aws session` to pick a profile, sign in, and set the AWS variables of the terminal. Each terminal has its own session, so two terminals can use two profiles at once.

Run `ck shell install` once before you use these commands. It adds the prompt hook, which loads the session into the terminal before the next prompt. See [Sessions](../concepts/sessions.md) for how it works.

## The commands

| Command | What it does |
|---|---|
| `ck aws session [profile]` | Pick an SSO profile, sign in when the login has expired, and set the terminal to it. |
| `ck aws switch [profile]` | Pick any profile, sign in when needed, and set the terminal to it. |
| `ck aws login [profile]` | Run `aws sso login` only. It changes no variable. |
| `ck aws region <name>` | Change the region of this terminal. |
| `ck aws whoami` | Show the account, the role, and the time left. It never signs in. |
| `ck aws logout` | Clear the AWS variables of this terminal. |

With no profile, a command shows a pick list. The profile in use has the label `current`.

### session and switch

`session` lists the SSO profiles. When other profiles use the chosen one as their `source_profile`, it offers those too. `switch` lists every profile and skips that second step.

```sh
ck aws session
ck aws session my-profile --region us-east-1
ck aws switch my-profile
```

Both commands set `AWS_PROFILE`, `AWS_DEFAULT_PROFILE`, `AWS_REGION`, `AWS_DEFAULT_REGION`, and `AWS_ACCOUNT_ID` in the terminal.

### login

`ck aws login` runs `aws sso login` for the SSO profile at the root of the chain. The profile comes from the argument, `--profile`, `AWS_PROFILE`, or a pick list.

```sh
ck aws login my-profile
```

### region

```sh
ck aws region eu-west-1
```

This sets `AWS_REGION` and `AWS_DEFAULT_REGION` in this terminal, and updates the prompt.

### whoami

```sh
ck aws whoami
```

When the credentials are not valid, `whoami` says so. Run `ck aws session` or `ck aws login`.

### logout

```sh
ck aws logout
```

This clears the five AWS variables of the terminal.

## A terminal with no session

A command that calls AWS stops when the terminal has no session:

```text
✗ No session in this terminal.
  try: ck aws session
```

Run the command in the hint.

## The prompt hook

When `AWS_PROFILE` is set, the hook starts the prompt with `[<profile>:<region>] `, such as `[my-profile:us-east-1] `. In a shell with no prompt hook, `session`, `switch`, `logout`, and `region` change nothing and say so. Run `ck shell install`. See [Sessions](../concepts/sessions.md).

## Pass-through

A command that `ck aws` does not have goes to the `aws` tool, with the session of the terminal:

```sh
ck aws s3 ls
```

This runs `aws s3 ls` with your profile and region. The exit code is the one of `aws`.

To run any other program with the session, use `exec`:

```sh
ck aws exec -- terraform plan
```

The program gets the variables of the session. The exit code is the one of the program.

## Explain it

Add `--explain` to `session`, `switch`, or `login`. The command changes nothing. It shows the `aws sso login` command when the login has expired, or a note that names the variables it would set. `logout` and `region` show a note that names the variables.
