# Login and sessions

`ck gcp session` picks a gcloud configuration for the terminal and signs you in when the login has ended. Each terminal has its own session.

## The commands

| Command | What it does |
|---|---|
| `ck gcp session [configuration]` | Pick a configuration, activate it, log in when the token fails, and show the account and the project. |
| `ck gcp switch [configuration]` | Pick a configuration, activate it, and show the account and the project. It never logs in. |
| `ck gcp logout` | Clear the gcloud variables of this terminal. |

```sh
ck gcp session
ck gcp session my-config
ck gcp switch my-config
ck gcp logout
```

With no name, a terminal shows a pick list of the configurations. With one configuration, `ck` takes it. Without a terminal and with more than one configuration, the command fails and names them.

## What session does

1. It activates the configuration with `gcloud config configurations activate`.
2. It checks the token with `gcloud auth print-access-token`.
3. In a terminal, a failed check starts `gcloud auth login`. Then it checks the token again. Without a terminal, the command fails and names `gcloud auth login`.
4. It shows a table: the configuration, the account, the project, and the region and the zone when the configuration sets them.
5. It sets four variables in the terminal: `CLOUDSDK_ACTIVE_CONFIG_NAME`, `GCLOUD_ACTIVE_CONFIG`, `GCLOUD_ACCOUNT`, and `GCLOUD_PROJECT`.

`CLOUDSDK_ACTIVE_CONFIG_NAME` makes `gcloud` in this terminal use the configuration, whatever configuration is active on the machine. So two terminals can use two configurations.

`switch` takes the same steps and leaves out the token check and the login.

`logout` clears the four variables and removes the session of the terminal. It runs no `gcloud` command, so the login of `gcloud` stays.

## When the token fails

Run `ck gcp session`. It starts `gcloud auth login` for you in a terminal. You can also run `gcloud auth login` yourself.

Commands that open a port forward, a tunnel, or a sync check the token too. In a terminal, a dead token starts `gcloud auth login` and the command goes on. Without a terminal, the command fails and names `gcloud auth login`.

## The prompt hook

`ck shell install` adds the prompt hook once. The hook loads the new variables into your open terminal before the next prompt, so a session command can change the terminal. Without the hook, `session`, `switch`, and `logout` change nothing and say so. See [Sessions and terminals](../concepts/sessions.md).

## The pass-through

A command that `ck` does not have goes to `gcloud` with the session of the terminal. `gcloud` gets every word after `gcp` as you typed it.

```sh
ck gcp compute instances list
ck gcp compute zones list
```

`ck gcp exec -- <program>` runs any program with the same variables. The exit code is the one of the program.

```sh
ck gcp exec -- terraform plan
```

The pass-through and `exec` need a session. A terminal with no session stops with `No session in this terminal.` and the hint `ck gcp session`. Put `--explain` before the words to see the `gcloud` command: `ck --explain gcp compute zones list`.

## Explain it

`--explain` shows the `gcloud config configurations activate` command, and `gcloud auth login` when the token fails. It also shows a note that names the variables. It changes nothing. To tell if `session` would log in, it runs the token check, which only reads. `switch` and `logout` show the note with the variables only.

```sh
ck gcp session my-config --explain
```

## Fixes

| You see | Fix |
|---|---|
| `No session in this terminal.` | Run `ck gcp session`. A new terminal always starts with no session. |
| `The shell is unchanged.` | Run `ck shell install`, then open a new terminal. |
| `gcloud credentials are not valid` | Run `ck gcp session`, or `gcloud auth login`. |
| `the configuration ... has no account after the login` | Run `gcloud auth login` and pick the right account. |
| `--explain and --export do not work together` | Drop one of the two flags. `--export` is a hidden flag for scripts. |
