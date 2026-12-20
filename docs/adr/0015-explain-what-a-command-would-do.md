# 0015: Explain what a command would do

## Status

accepted

## Decision

The global flag `--explain` makes a command change nothing and start no tool. The command shows what it would do instead.

- **The rule.** The job of the command does not run: no tool starts, no write goes to a cloud, and no file changes.
- **The fill-in rule.** A call to the cloud runs only when its answer goes into the shown command, such as the ID of a name, or the endpoint of `--rds`. A full command, such as one with an instance ID, makes no call and works offline. A missing part gives a pick list, or with no terminal an error that names what to pass. Local files, such as the host entries and the saved ECS context, are read.
- **No checks.** `--explain` does not validate. The checks of the credentials, the state, the session, the SSH port, the SSH agent, and ECS Exec are skipped. The credentials are checked only before a call that fills in a part. The check that a tool such as `aws` or `gcloud` is installed still runs: it reads this machine only, and `gcloud` also makes the lookups of GCE. Each cloud part decides when a reference is enough, with `ExplainFind` of `job.Explainer`.
- **A native command.** When the job is a call of a tool, such as `aws ssm start-session`, `gcloud compute instances stop`, `ssh`, or `rsync`, stdout gets the command. A terminal gets each flag on its own line, with a backslash at the end. A pipe gets one line for each command.
- **A note.** When the job has no native command, such as a call of the AWS SDK or a write of a local file, stderr gets a note that says what would happen.
- **JSON.** With `-o json`, stdout gets `{"steps": [...]}`. A step is `{"tool", "args"}` or `{"note"}`.
- **Secrets.** A shown command never carries its environment. A session variable shows by its name only.
- **Where it applies.** The command decides at the point where it would act, with `app.Act` or `app.Explain`. A wrapper of the runner cannot decide: some reads run with `Run`, some writes run with `Output`, and a loop would retry a call that returns at once.
- **The name.** `--dry-run` already means "show the changes" on `host add`, `prepare`, and `sync`, and `sync` passes it on to `rsync`. Those flags stay. `sync --dry-run --explain` shows the `rsync` line with `--dry-run` in it.

## Why

- A user who passes every part wants the command, not a check. A lookup that refreshes the credentials of SSO fails offline, and its answer is not in the command.
- A user who knows what `ck` runs can run it by hand, put it in a script, or debug it. `--verbose` shows every call, lookups too, and it runs them.
- One flag on every command is easier to learn than a flag on a few. A global flag needs a meaning on every command, and "change nothing, say what would happen" is the one meaning that fits a read, a write, and a hand-off.
- The command that `ck` shows and the command that `ck` runs come from the same `run.Cmd`, so they cannot drift apart.

## Cost

- Each command has two paths to the end: the real one and the explained one. Each path needs a test.
- A shown command can differ from a run by hand: it has no reconnect loop, no lock, and no environment of the session.
- A shown command is not validated: an ID that does not exist, or an instance that is stopped, fails only when the command runs.
- The quotes of a shown command are POSIX quotes. A PowerShell user must change a value that has a quote in it.

## Where

- [../behaviour.md](../behaviour.md#--explain)
- `internal/app/explain.go` (`Act`, `Explain`, `Step`), `internal/ui/command.go` (`CommandText`)
- `internal/job/connect.go`, `internal/sshrun/client.go` (`Explain`), `internal/cli/awscmd/ecs_exec.go`
