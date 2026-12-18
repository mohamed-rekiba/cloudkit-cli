# CloudKit spec

This folder is the spec of cloudkit: the Go binary that replaces the Bash version of this repo. It states what cloudkit is, how it is built, and the order of the work.

**Why it exists.** The work runs over many sessions. A new session reads these files and continues from the first step that is not done, with no other history.

**How to start.**

1. Read the word list, `CONTEXT.md`, at the repo root. It stays on the owner's machine and is not in git, so these docs do not depend on it.
2. Read the files below in order.
3. Open [implementation-order.md](implementation-order.md), and find the first step with the status `todo`.
4. Before that step, read the docs the step names, and the user's rules in `~/.claude/CLAUDE.md`.

**When to use it.** Use it before any work on cloudkit, and change it in the same commit when a step changes the design.

## Files

| File | What it holds |
|---|---|
| [decisions.md](decisions.md) | Every settled choice, in one table |
| [commands.md](commands.md) | The command tree, the rules for all commands, and the map from the Bash version |
| [behaviour.md](behaviour.md) | Cancellation, timeouts, the reconnect loop, locks, errors, and output |
| [architecture.md](architecture.md) | The packages, and the design rules |
| [testing.md](testing.md) | How the code is tested, and the failure tests that must exist |
| [pipeline.md](pipeline.md) | CI, security checks, the release flow, and the repo files |
| [implementation-order.md](implementation-order.md) | The steps, with a status for each |
| `docs/adr/` | The decision records for the choices that are costly to undo, starting at [0001](../adr/0001-go-binary-with-shell-functions.md) |

## Rules for the work

These come from the user's `~/.claude/CLAUDE.md`, and they hold for every step:

- One step is one commit. Check in with the user after each step.
- Show the diff. Commit only when the user asks.
- A dependency that [decisions.md](decisions.md) does not list needs the user's yes first.
- Check each library, action, and system tool against its docs for the version in use. Never write an API from memory.
- Fix a failing check. Never skip it or weaken it.
- Run `make ci` before you report a step done, and show the result.

## Open questions

The user has not answered these yet. Ask before the step that needs the answer.

| Question | Default in this spec | Needed by |
|---|---|---|
| Drop `jq`, `expect`, and `nc`? | Yes | Step 24 |
| Keep `gce scp`? | Yes | Step 19 |
| Keep each command marked **New** in [commands.md](commands.md)? | Yes | The step that builds it |
