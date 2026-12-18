# 0001: A Go binary, with shell functions for sessions

## Status

accepted

## Decision

cloudkit is one Go binary that replaces the Bash version. The session commands stay as shell functions that `cloudkit shell-init` prints, because only a function in your shell can set its variables and its prompt.

## Why

The Bash version is hard to test, behaves differently in bash and zsh, and needs `jq` and `expect`. A Go binary gives unit tests, one file to install, typed AWS calls, and safe locks and signal handling.

A Go binary is a child process. It cannot set `AWS_PROFILE` or change the prompt of the shell that started it. So the session commands print `export` lines, and a shell function runs `eval` on them. Tools such as `direnv` work the same way.

We weighed:

- **Keep Bash.** It needs no port, but the test and portability problems stay.
- **A full Go port with no shell part.** The session commands cannot work.

## Cost

- A user adds `eval "$(cloudkit shell-init)"` to the shell rc file.
- The port takes weeks, and the Bash version and the Go code live side by side until step 24.

## Where

- [`../spec/architecture.md`](../spec/architecture.md)
- [`../spec/commands.md`](../spec/commands.md)
- `internal/shellinit/`, `cmd/cloudkit/`
