# 0014: Offer the shell install after a session command

## Status

accepted

## Decision

A session command that runs in a shell with no prompt hook offers to run `ck shell install`. The offer is made once for each machine, and only in a terminal. The commands are `session`, `switch`, `logout`, and `region`. `region` changes only the shell, so with no hook it saves nothing, the same as `logout`.

- **What it asks.** "Load ck in your shell now?" The question names the startup file that `install` would change. The default answer is no.
- **When.** The command saved nothing, because `CK_SHELL_PID` is not set. The offer comes after the note "The shell is unchanged".
- **When not.** It does not ask with `--export`, with no terminal, or in a shell that set `CK_SHELL` but not `CK_SHELL_PID`, which means that ck loaded without its prompt hook. It does not ask when the shell has no known startup file or when the startup file is a link that `install` does not edit. In each case the command prints the hint `ck shell install` and nothing else.
- **A yes.** `ck` runs the same steps as `ck shell install`. It then says how to load the file in the open shell, and to run the command again as `ck`.
- **A no.** `ck` writes the file `shell-offer-declined` in the cache folder, `$XDG_CACHE_HOME/cloudkit` or else `~/.cache/cloudkit`. It prints the hint. While the file exists, `ck` does not ask again. To get the offer again, the user deletes the file.
- A no and a hint exit 0. A failed write of the declined file is not an error. A failed install is an error.

## Why

- A new user runs `ck aws session` first. With no hook, the command can change nothing in the shell. The offer fixes that at the moment the user needs it, with one key press, and the user does not need to find `ck shell install` in the docs.
- A question that returns after every no is a nag. The file in the cache folder keeps the answer, and the user can reset it.
- The default answer is no, because the install edits a startup file of the user.
- The four commands share one rule and one code path (`ShellHint`), so the same state is a note in each of them, never an error in one.

## Cost

- A second path to the install: `ck shell install` and the offer share the steps, but the offer adds the code in `internal/cli/shell_offer.go` and the file `shell-offer-declined`.
- A session command can ask a question. A script that runs it in a terminal can stop at the question. `--export` and a run with no terminal never ask.
- The answer no is kept for the machine, not for the terminal, and it has no expiry.
- The offer needs a test for each branch: the terminal, the declined file, the shell with no prompt hook, and the link.

## Where

- [../sessions.md](../sessions.md#a-shell-with-no-prompt-hook)
- `internal/app/export.go` (`ShellHint`), `internal/cli/shell_offer.go`, `internal/cli/awscmd/session.go`
