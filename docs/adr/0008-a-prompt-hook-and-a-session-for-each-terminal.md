# 0008: A prompt hook and a session for each terminal

## Status

accepted

## Decision

A session command changes the variables of the shell through a prompt hook, and each terminal keeps its own session in a file. The shell file defines no function named `ck`.

- `ck shell install` writes the shell file under `~/.config/cloudkit/shell/`: `ck.zsh`, `ck.bash`, or `ck.ps1`. It holds the prompt hook and the completion. A startup line loads it: see [0009](0009-one-marked-line-in-the-startup-file.md).
- The shell file exports `CK_SHELL_PID` once, with `CK_SHELL` and `CK_SHELL_VERSION`. `CK_SHELL_PID` is the process ID of the shell.
- `internal/session` keeps the session of one terminal in `<pid>.json` in a `sessions` folder of the state folder of `ck`. The folder has mode 0700 and the file has mode 0600. A write goes through a temp file and a rename. The file holds one entry for each cloud: the profile or configuration, the region, the account, and for GCP the project.
- A session command saves the session. It also writes the shell code of the variables to `<pid>.pending.<ext>` in the same folder: POSIX code for zsh and bash, PowerShell code for PowerShell. A second command before the next prompt adds to the file.
- The hook runs before each prompt. With no pending file, it does one file test and starts no program. With a file, it loads the file, removes it, and draws the prompt prefix. It copies the pattern of direnv: `add-zsh-hook precmd` in zsh, `PROMPT_COMMAND` in bash, and a wrap of the `prompt` function in PowerShell.
- Without `CK_SHELL_PID`, `ck` takes the session from the variables of the cloud, such as `AWS_PROFILE`. A session command then writes nothing, says that the shell is unchanged, and gives the hint `ck shell install`.
- The hidden flag `--export` prints the shell code on stdout and writes no file, for scripts.
- `ck doctor` has a `hook` row. It is ok when `CK_SHELL_PID` is set, and warns when `CK_SHELL` is set without it, which means an older shell file.

## Why

- A child process cannot change the variables or the prompt of its parent shell. Only code in the shell can.
- `which ck` must print the path of the binary. zsh shows a function before a program, so a function named `ck` hides the binary.
- A function reads the output of `ck` with `$(...)`, so stdout is a pipe, and each screen needs a special case for color. With a hook, `ck` runs as a normal program, and stdout is the terminal.
- The cloud tools run through `ck` (`ck aws s3 ls`), and the owner wants the variables in the shell too, so a plain `terraform` works. The hook sets them. The session file gives `ck` the same session with no read of the environment.
- A session for each process ID means that a switch in one terminal leaves the others as they are.

We weighed a function named `ck` in the shell that runs `eval` on the output of the binary. It works, but it hides the binary and breaks the color of the output.

## Cost

- The variables change at the next prompt, not at the end of the command. A command in the same line, such as `ck aws session && terraform plan`, still sees the old variables.
- The session file and the pending file of a shell that has ended stay on disk until the next save. `ck` removes the files of shells that no longer run when it saves a session.
- A child shell inherits `CK_SHELL_PID` and `CK_SHELL`. If the child does not load the shell file, a session command in it writes a pending file that only the parent reads. A child that loads the file sets its own `CK_SHELL_PID`.
- A shell needs a new load of the shell file to get an updated hook.
- fish has no shell file, so it has no hook.
- The tests of the PowerShell hook skip on a machine with no `pwsh`.

## Where

- [../sessions.md](../sessions.md), [../behaviour.md](../behaviour.md)
- `internal/session/`, `internal/shellinit/shellinit.go`, `internal/shellinit/powershell.go`, `internal/app/export.go`
- `internal/cli/awscmd/session.go`, `internal/cli/gcpcmd/session.go`
