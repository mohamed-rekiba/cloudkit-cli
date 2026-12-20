# Sessions and the shell

A session is the cloud login of one terminal: the profile or configuration, the region, the account, and for GCP the project. Each terminal has its own session. A switch in one terminal leaves the others as they are.

A child process cannot change the variables of its parent shell. So `ck` keeps the session in files, and a prompt hook in your shell loads the new variables before the next prompt. `ck shell install` sets the hook up.

- [The session of a terminal](#the-session-of-a-terminal)
- [The prompt hook](#the-prompt-hook)
- [What each command writes](#what-each-command-writes)
- [A shell with no prompt hook](#a-shell-with-no-prompt-hook)
- [A terminal with no session](#a-terminal-with-no-session)
- [The pass-through](#the-pass-through)
- [Install the shell file](#install-the-shell-file)

## The session of a terminal

The shell file sets `CK_SHELL_PID` to the process ID of the shell, once, when the shell starts. Every file of a terminal has that number in its name.

| Variable | Set by | Meaning |
|---|---|---|
| `CK_SHELL_PID` | the shell file | The process ID of this shell. |
| `CK_SHELL` | the shell file | `zsh`, `bash`, or `powershell`. It picks the kind of pending file. |
| `CK_SHELL_VERSION` | the shell file | The version of `ck` that wrote the shell file. |
| `CK_SHELL_COMPLETION` | the shell file | `1` when the shell file holds the completion. |

`ck doctor` reads these variables to check that the shell file is loaded and current.

### The files

The files sit in the folder `sessions` of the state folder:

| System | Folder |
|---|---|
| Linux and macOS | `$XDG_STATE_HOME/cloudkit/sessions`, else `~/.local/state/cloudkit/sessions` |
| Windows | `%LOCALAPPDATA%\cloudkit\state\sessions` |

The folder has mode 0700. Each file has mode 0600. A write goes to a temp file first, then a rename puts it in place.

- `<pid>.json` is the session file. It holds one entry for each cloud.
- `<pid>.pending.<ext>` is the pending file. It holds shell code. The extension is `zsh`, `bash`, or `ps1`.

A session file of a terminal that has both clouds:

```json
{"aws":{"cloud":"aws","name":"my-profile","region":"us-east-1","account":"111111111111"},"gcp":{"cloud":"gcp","name":"my-project","project":"my-project"}}
```

A pending file for zsh or bash, written by `ck aws session`:

```sh
export AWS_PROFILE='my-profile'
export AWS_DEFAULT_PROFILE='my-profile'
export AWS_REGION='us-east-1'
export AWS_DEFAULT_REGION='us-east-1'
export AWS_ACCOUNT_ID='111111111111'
```

Each value sits in single quotes, so the shell never expands it. A variable with no value becomes `unset NAME`. In PowerShell the lines are `$env:NAME = 'value'` and `Remove-Item Env:NAME`. When a pending file exists already, because the prompt has not run yet, a new command adds its lines at the end.

### Two terminals

Terminal A has the shell with ID 4242. Terminal B has ID 5151. Each runs its own session command:

```text
# terminal A
$ ck aws session my-profile
$ ck aws whoami            # acts as my-profile

# terminal B
$ ck aws session my-profile --region us-east-1
$ ck aws whoami            # acts as my-profile, in us-east-1
```

The folder then holds one session file for each terminal: `4242.json` and `5151.json`. A switch in terminal B does not change terminal A.

### How a command reads the session

The source depends on the shell:

- A shell that loaded the shell file has `CK_SHELL_PID`. The session file of this terminal is the only source. A new terminal has no file, so it has no session. A variable that the terminal inherited, such as `AWS_PROFILE` from a parent process, is no session. A command never reads the file of another terminal.
- A shell that did not load the shell file reads the variables that the cloud tools read. For AWS these are `AWS_PROFILE`, `AWS_DEFAULT_PROFILE`, `AWS_REGION`, `AWS_DEFAULT_REGION`, and `AWS_ACCOUNT_ID`. For GCP they are `CLOUDSDK_ACTIVE_CONFIG_NAME`, `GCLOUD_ACTIVE_CONFIG`, `CLOUDSDK_COMPUTE_REGION`, `GCLOUD_ACCOUNT`, `GCLOUD_PROJECT`, and `CLOUDSDK_CORE_PROJECT`.

A flag such as `--profile` wins over both. See [the order of a lookup](behaviour.md#lookups-and-pick-lists).

### The prune of dead shells

A shell that closes leaves its files behind. Each time a session command saves, it removes the files of shells that no longer run. It keeps the files of its own shell. It never removes a file whose name is not a process ID. A command that only reads the session removes nothing.

A failed removal is not an error. The next save tries again. The system can give the process ID of a closed shell to a new process. When that process is a new shell, the shell file removes the old files at load. For another kind of process, the files stay until that process ends.

## The prompt hook

The prompt hook is a function in the shell file. The shell runs it before each prompt.

- zsh: `add-zsh-hook precmd`.
- bash: the hook goes to the front of `PROMPT_COMMAND`, which can be a string or an array.
- PowerShell: the hook wraps the `prompt` function. It reads the pending file with `Invoke-Expression`, so the execution policy for script files does not apply.

fish is not supported. `ck shell install` accepts `zsh`, `bash`, and `powershell`.

The hook takes these steps:

1. It looks for `<pid>.pending.<shell>` in the sessions folder. With no file, it does one file test and starts no program.
2. It loads the file, so the variables change in the live shell.
3. It removes the file.
4. It draws the prompt again.
5. It keeps the exit status of the last command, so `$?` does not change.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="diagrams/session-hook-dark.svg">
  <img alt="A session command writes the session file and the pending file. The prompt hook loads the pending file before the next prompt." src="diagrams/session-hook.svg">
</picture>

Before the hook exists, the shell file removes the session file and the pending file of its own process ID, unless this shell loaded the file once already. So a new shell never gets the session of a dead shell whose number the system reused. The tests of these files are shell built-ins, so a shell with no old file starts no program.

The shell file also removes a function named `ck` that you may have defined, so `which ck` shows the binary.

### The prompt prefix

When `AWS_PROFILE` is set, the prompt starts with `[<profile>:<region>] `. When `GCLOUD_ACTIVE_CONFIG` is set, a second part follows: `[gcloud:<account>:<project>] `.

```text
[my-profile:us-east-1] ~/work $
```

The hook keeps only letters, digits, the characters `. _ @ : / - [ ]`, and the space. So a profile name cannot add a prompt escape, a command substitution, or a quote.

The hook saves the original prompt in a variable that it does not export, the first time it adds a prefix. When the prefix is empty again, after `logout`, it puts the original prompt back.

### Short names

`ck shell install --aliases` adds four short names to the shell file:

| Name | Runs |
|---|---|
| `ec2` | `ck aws ec2` |
| `ecs` | `ck aws ecs` |
| `gce` | `ck gcp gce` |
| `mig` | `ck gcp mig` |

In PowerShell they are functions, because a PowerShell alias cannot take arguments. `ck update` writes the shell file again and keeps them. To remove them, run `ck shell install` again without `--aliases`.

## What each command writes

| Command | Session file | Variables set in the shell |
|---|---|---|
| `ck aws session [profile]` | writes the `aws` entry | `AWS_PROFILE`, `AWS_DEFAULT_PROFILE`, `AWS_REGION`, `AWS_DEFAULT_REGION`, `AWS_ACCOUNT_ID` |
| `ck aws switch [profile]` | writes the `aws` entry | the same five |
| `ck aws region <name>` | changes `region` in the `aws` entry | `AWS_REGION`, `AWS_DEFAULT_REGION` |
| `ck aws login [profile]` | nothing | nothing. It runs `aws sso login`. |
| `ck aws logout` | removes the `aws` entry | clears the five `AWS_` variables |
| `ck gcp session [configuration]` | writes the `gcp` entry | `CLOUDSDK_ACTIVE_CONFIG_NAME`, `GCLOUD_ACTIVE_CONFIG`, `GCLOUD_ACCOUNT`, `GCLOUD_PROJECT` |
| `ck gcp switch [configuration]` | writes the `gcp` entry | the same four |
| `ck gcp logout` | removes the `gcp` entry | clears the same four |

`session` and `switch` differ in what they offer:

- `ck aws session` lists the SSO profiles. When other profiles use the chosen one as their `source_profile`, it offers those too.
- `ck aws switch` lists every profile, and skips the chained step.
- `ck gcp session` activates the configuration, and logs in when the login has ended.
- `ck gcp switch` activates the configuration and never logs in.

`CLOUDSDK_ACTIVE_CONFIG_NAME` makes `gcloud` in this shell use the configuration, whatever configuration is active on the machine.

A command that fails writes no pending file, so the shell does not change. Each command that succeeds shows a result box: see [screens.md](screens.md#the-result-box). With no argument, a command shows a pick list. See [behaviour.md](behaviour.md#lookups-and-pick-lists).

The hidden flag `--export` prints the shell code on stdout and writes no file, so a script can evaluate the output. The messages and the table go to stderr. The hidden flag `--export-format` picks `posix` (the default) or `powershell` for that code.

## A shell with no prompt hook

In a shell that did not load the shell file, `session`, `switch`, `logout`, and `region` save nothing, remove nothing, and change nothing. Each ends with a note and exits 0:

```text
The shell is unchanged. Run `ck shell install` to load ck in your shell, then run this command as `ck`.
```

`logout` does not say that the variables are cleared, and `region` does not say that the region changed, because they changed none.

In a terminal, the command then offers to load ck: "Load ck in your shell now?" The question names the startup file, and the default answer is no. The offer comes once for each machine.

- A yes runs the steps of `ck shell install`. Then `ck` says how to load the file in the open shell, and to run the command again as `ck`.
- A no writes the file `shell-offer-declined` in the cache folder (`$XDG_CACHE_HOME/cloudkit`, else `~/.cache/cloudkit`), and prints the hint. To get the offer again, delete that file.
- There is no offer with `--export`, with no terminal, when `ck` cannot tell the shell, or when the startup file is a link that `install` does not edit.

A shell that has `CK_SHELL` but no `CK_SHELL_PID` loaded the shell file of an earlier version. It gets a note to run `ck shell install` and to open a new shell, with no offer. See [adr/0014](adr/0014-offer-the-shell-install-after-a-session-command.md).

## A terminal with no session

A command that calls the cloud stops before the call when the terminal has no session for that cloud. A new terminal starts that way. The plain form of the stop:

```text
✗ No session in this terminal.
  try: ck aws session
```

For GCP, the hint is `ck gcp session`. The exit code is 1. For a plugin cloud, no command stops this way: see [adr/0011](adr/0011-a-registry-of-clouds-and-cloud-plugins.md).

A terminal has a session when one of these holds:

- The shell did not load the shell file (no `CK_SHELL_PID`). The cloud tools read their own variables then.
- The session file of this terminal has an entry with a name for the cloud.

A variable that the terminal inherited, such as `AWS_PROFILE` or `GOOGLE_APPLICATION_CREDENTIALS`, is no session in a shell that loaded the shell file. `ck aws exec` and `ck gcp exec` stop too. Run `ck aws session` or `ck gcp session` first.

A command that only reads local files, such as `ck aws ec2 host ls`, needs no session.

## The pass-through

`ck aws <command>` and `ck gcp <command>` run `aws` or `gcloud` for a command that `ck` does not have. The tool gets every word after the cloud as it is, flags included. `ck` first checks that the terminal has a session. Then it runs the tool with the variables of that session.

```sh
ck aws s3 ls
ck gcp compute zones list
```

`ck aws exec -- <program>` and `ck gcp exec -- <program>` run any program with the same variables. The exit code is the one of the program.

```sh
ck aws exec -- terraform plan
```

A variable with no value is not set for the tool. Tab completion of the pass-through asks `aws_completer` or `gcloud` with the same variables.

## Install the shell file

`ck shell install [shell]` writes the shell file, then adds one marked line to a startup file that loads it. The shell is the argument (`zsh`, `bash`, or `powershell`). With no argument, it is PowerShell on Windows, else the shell in `SHELL`. On Windows, `bash` and `zsh` work in Git Bash: name the shell, as in `ck shell install bash`.

```sh
ck shell install
ck shell install zsh --print
ck shell install bash --rc ~/.bashrc --yes
```

| Flag | Effect |
|---|---|
| `--print` | Show the target and the line, and change nothing. |
| `--rc <file>` | Use this file as the target. |
| `--aliases` | Also define `ec2`, `ecs`, `gce`, and `mig`. |
| `--yes` | Answer yes to every question. |

### The shell file

The shell file is `ck.zsh`, `ck.bash`, or `ck.ps1` in the folder `shell` of the config folder of Cloud Kit. The config folder is `$XDG_CONFIG_HOME/cloudkit`, else `~/.config/cloudkit`, or `%APPDATA%\cloudkit` on Windows. The file holds the prompt hook and the completion. The completion code is part of the file, so a shell start runs no `ck`.

`ck` owns this file: do not edit it. `ck update` writes it again, and `ck shell uninstall` deletes it.

### The startup line

The startup line sits between two markers:

```sh
# >>> Cloud Kit >>>
[ -f "$HOME/.config/cloudkit/shell/ck.zsh" ] && source "$HOME/.config/cloudkit/shell/ck.zsh"
# <<< Cloud Kit <<<
```

For PowerShell the line is `if (Test-Path "<file>") { . "<file>" }`.

On Windows, the `bash` and `zsh` line is for Git Bash, and the path in it has forward slashes, as the `Include` line of SSH has. A path under the home folder uses `$HOME`: Git Bash sets `$HOME` to `/c/Users/<name>`, and `$HOME/AppData/Roaming/cloudkit/shell/ck.zsh` also works there. A path outside the home folder is written in full, as `D:/Data/cloudkit/shell/ck.zsh`.

The command picks the target in this order:

1. The file of `--rc`.
2. A startup file that holds the marked line already, or another line that loads the shell file.
3. For PowerShell, the profile that `$PROFILE` names.
4. For zsh, the custom folder of Oh My Zsh, when `ZSH_CUSTOM` is set or `$ZSH/custom` exists.
5. The startup file of the shell: `$ZDOTDIR/.zshrc` or `~/.zshrc` for zsh. For bash on macOS, `~/.bash_profile` (or `~/.bashrc` when `.bash_profile` loads it). Otherwise `~/.bashrc`. When that file loads a drop-in folder with a glob, the target is `ck.zsh` or `ck.bash` in that folder.

When the target changes, `ck` also removes its old block from the other startup file.

### Drop-in folders

Some setups load every file in a folder. For those, `ck` writes its block into a file of its own in the folder, and leaves the startup file as it is. The file is `ck.zsh` for zsh and `ck.bash` for bash.

| Folder | Shell | When `ck` uses it |
|---|---|---|
| The custom folder of Oh My Zsh | zsh | `ZSH_CUSTOM` is set, or `$ZSH/custom` exists. |
| `~/.zshrc.d` | zsh | The startup file loads it with a glob. |
| `~/.config/zsh/conf.d` | zsh | The startup file loads it with a glob. |
| `~/.bashrc.d` | bash | The startup file loads it with a glob. |

A glob that skips the file name, such as `*.sh`, does not count. `ck shell uninstall` removes the file when it holds nothing but the block. See [adr/0013](adr/0013-drop-in-folders-for-the-shell-file.md).

### Rules of the command

- It adds the line once. When a line in a startup file of your shell loads the shell file already, with markers or without, `ck` adds nothing and says where the line is. See [adr/0009](adr/0009-one-marked-line-in-the-startup-file.md).
- It asks first. The command names the target file and asks "Write the shell file and the line?". The default answer is yes, because you asked for the change. `--yes` answers yes. With no terminal and no `--yes`, it prints what it would do, and fails with the hint `ck shell install --yes`. A linked startup file is the one exception: see the next item.
- A link gets its own question. When the target is a link, or a drop-in file in a folder that is a link, `ck` follows the link to the real file. It asks to add the line there, and the default answer is no. It asks only for a regular file that you can write and that a tool such as Nix does not build. `--yes` answers yes. On a no, or with no terminal, `ck` writes the shell file, leaves the link alone, prints the block to add to your dotfiles, and exits 0.
- A startup file that is a folder is an error. `.zshrc`, `.bashrc`, `.bash_profile`, or the PowerShell profile can be a folder, or a link to a folder. `install` and `uninstall` then stop, name the path, and write nothing. Move the folder away, point the name at a file, or pass another file with `--rc`. `ck doctor` shows its `line` row as `fail` with the same text.
- An old form is replaced. A block with the markers `# >>> ck >>>` becomes the Cloud Kit block. A line with `ck shell-init` is removed after a yes.

When the command ends, it says how to load the file in the open shell: `source <file>`, or `. <file>` for PowerShell. A shell that you open later loads it by itself.

### Uninstall

`ck shell uninstall [shell]` removes the block with its markers, a block with the old markers `# >>> ck >>>`, and a line with no markers. Then it deletes the shell file. It asks first ("Remove ck from your shell?"), and `--yes` skips the question. For a link, it asks to edit the real file, and `--yes` answers that question too. `--rc <file>` also looks for the line in this file.

The command ends with a note to open a new shell. Variables that a session set stay in the shells that are open.

### The install script

The script `install.sh` ends with the question "Load ck in your shell?". To skip it, pass `--no-modify-rc`, or set `CK_NO_MODIFY_RC=1`. Those belong to the script. `ck shell install` has neither. See [release.md](release.md#the-install-scripts).
