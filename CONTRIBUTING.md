# Contributing

This file lists the rules for a change to `ck`. A reviewer checks each pull request against them. [docs/architecture.md](docs/architecture.md) describes the layers of the code. [docs/testing.md](docs/testing.md) describes the tests.

## Set up

1. Install Go (the version in `go.mod`), `golangci-lint`, `shellcheck`, `gitleaks`, and `pre-commit`. `pwsh` is optional: with it, `make test` also tests `install.ps1`. `buf` needs no install, because the Makefile runs it with `go run`.
2. Run `pre-commit install` once. Before each commit, the hooks run `shellcheck`, `gofmt`, `golangci-lint`, and `gitleaks`. At the `commit-msg` step, a hook checks the subject.
3. Run `make ci`. CI runs the same target, so a pass on your machine is a pass on the pull request.

The tests need no cloud credentials and no network.

| Target | What it does |
|---|---|
| `make lint` | `golangci-lint` and `shellcheck -x` |
| `make test` | The Go tests with the race detector, the script tests, and the PowerShell test |
| `make build` | A static `ck` in `bin/ck` |
| `make tidy-check` | Runs `go mod tidy`, and fails when `go.mod` or `go.sum` change |
| `make proto-check` | Lints the plugin protocol, and fails when its generated code is old |
| `make proto` | Writes the generated code of the plugin protocol |
| `make ci` | `lint`, `test`, `build`, `tidy-check`, and `proto-check` |
| `make docs-serve` | A preview of the site at `http://localhost:8000/cloudkit-cli/`. It needs `uv`. `make ci` does not run it. |

[docs/release.md](docs/release.md) describes the workflows.

## Run from source

Run one command with `go run ./cmd/ck <command>`. Name the package, not `main.go`: `cmd/ck` has a file for each OS, and `go run main.go` builds only the files you name.

The prompt hook calls the `ck` on `PATH`, so `go run` does not set the profile or the prompt. To test the hook with your build:

1. Run `make build`.
2. Put `bin/` first on `PATH`: `export PATH="$PWD/bin:$PATH"`.
3. Run `ck shell install` once.
4. Open a new terminal, then run `ck aws session`.

[docs/sessions.md](docs/sessions.md) explains the session and the prompt hook.

## Rules for code

Lint enforces the first four rules. `make ci` fails on a break.

- **Layers.** An import goes one way, from the command packages down to `internal/run`, `internal/text`, and `internal/cmdtag`. `internal/cloud` sits beside `internal/job`. The `depguard` rules in `.golangci.yml` name each layer. A command package of one cloud never imports the one of another cloud.
- **Terminal.** Only `internal/ui` reads from the terminal.
- **Processes.** Only `internal/run` starts a process. A command builds a `run.Cmd`, and the runner starts it. The exceptions are in `.golangci.yml`: the launch of a plugin, the build of the test plugin, and the tests.
- **Exit.** Only `cmd/ck/main.go` calls `os.Exit`.
- **One home for each helper.** Two commands with the same job call the same function. The `dupl` linter fails a clone of 75 tokens or more.
- **Search first.** Before you write a helper, search this repo for one that does the same thing. Then look in the Go standard library and in the libraries that `ck` already uses. A helper for more than one command goes in a shared package, with its test.
- **A new library needs a yes from the owner.** Give the reason in the pull request.
- **No global state and no `init()`.** A test builds its own command tree with fakes.
- **Interfaces.** Accept interfaces and return structs. Keep an interface small, in the package that uses it.
- **Context.** A function that does I/O takes a `context.Context` first.
- **Errors.** Handle an error or pass it on. Wrap it with `fmt.Errorf("...: %w", err)`.
- **Terms.** Name each thing as the [docs](docs/README.md) name it, and use the same word each time.
- **Library calls.** Read the docs or the source of the version in `go.mod`. Never write an API from memory.
- **Unfinished code.** Mark it with a `TODO` comment that says what is missing.
- **Comments.** A comment says why. It holds a reason, a trap, or a rule from outside. Cut a comment that repeats the code.

### The command contract

Every command follows one set of rules for arguments, flags, writes, output, errors, and progress. [docs/behaviour.md](docs/behaviour.md) lists them. Tree tests walk the command tree and check each rule. An exception sits in the test, with its reason.

### Add a cloud

A cloud is a `job.Parts` value and one entry in the list of clouds. The shared builder makes the instance commands, so a new cloud writes none of them. To add a cloud without a change to `ck`, write a plugin: see [docs/plugins.md](docs/plugins.md).

1. Put the SDK or `gcloud` calls in `internal/cloud/<name>`. This folder imports no command package.
2. Make `internal/cli/<name>cmd`. Write the cloud part: `Info`, find and list, power, shell, port forward, the SSH part, and `Hoster`. Add `Flagger`, `Preparer`, or `Proxier` only when the cloud needs one. Map the SDK types to the types of `internal/job`, with its five instance states: `pending`, `running`, `stopping`, `stopped`, and `terminated`.
3. Call `job.Instances` for the group of instance commands. Add the commands that only this cloud has, such as `session`.
4. Add the cloud to `Clouds()` in `internal/cli/clouds.go`. The root, `ck doctor`, and `ck sync` loop over that list. The `OwnsProxy` method tells each of them which host entries belong to the cloud.
5. Write the tests first. `jobtest.RunCloud` checks the cloud part. `jobtest.Run` with `jobtest.ContractRules()` checks the tree, with an empty list of known failures. `jobtest.Parity` compares it with `ec2` and `gce`, and each allowed difference has a reason.
6. Add the cloud to [docs/commands.md](docs/commands.md) and [docs/architecture.md](docs/architecture.md).

### Lint and suppressions

`.golangci.yml` turns on `errcheck`, `govet`, `staticcheck`, `revive`, `gosec`, `nolintlint`, `ineffassign`, `unused`, `perfsprint`, `depguard`, `forbidigo`, and `dupl`. It formats with `gofmt` and `goimports`. `shellcheck -x` must pass on each shell script.

A suppression names the check and gives its reason on the same line: `//nolint:linter // reason`, or `# shellcheck disable=SC... # reason`. `nolintlint` fails a `//nolint` with no name or no reason.

## Tests

- Write the test first. A change of behavior has a test that proves it. A bug fix has a test that fails without the fix.
- A test checks what our code does with the result of a fake: the next call, the output, or the exit code. A test that only checks what a fake returned proves nothing.
- Test the failure paths, not only the happy path.
- Never make a check pass by weakening it. Do not delete or skip a test, loosen an assertion, or change an expected value without a reason. The same holds for lint rules.
- Write table tests with `t.Run`. Call `t.Parallel` where the cases share no state.
- Golden files hold the expected tables and JSON of `internal/ui`. `go test ./internal/ui -update` writes them again. Run it for that package only.
- The tests of the scripts in `scripts/` are in `test/`. `make test` runs them.

## Commits and pull requests

- One pull request does one thing. Put an unrelated refactor or rename in its own pull request.
- The title and each commit subject have the form `type(area): subject`, for example `fix(ec2): keep the lock on Ctrl+C`.
  - Always give an area, in lower case. `scripts/check-commit-subject.sh` accepts a subject with no area, but this repo does not.
  - The types are `feat`, `fix`, `docs`, `style`, `refactor`, `perf`, `test`, `build`, `ci`, `chore`, and `revert`.
  - A `!` after the area marks a breaking change.
  - CI checks the title. The `commit-msg` hook checks each commit.
- The body of a commit says why. No line of a commit or a pull request credits an AI.
- The owner merges with a squash merge, so the title becomes the commit subject. `release-please` reads the subjects to set the next version and to write `CHANGELOG.md`.
- Fill in each part of the pull request template.
- Update the docs that your change makes false, in the same pull request. A doc describes what exists.
- A choice that is costly to undo gets a decision record in `docs/adr/`, with the sections Status, Decision, Why, Cost, and Where. A new decision that replaces an old one supersedes it. In the old record, change only the Status line.

## Writing

These rules hold for docs, comments, commit messages, and pull requests. Write like a plain-spoken engineer who talks to someone who knows the project.

- Lead with the answer, the fix, or the action.
- Write short sentences: one instruction in each sentence, one topic in each paragraph.
- Use one word for each thing. Use the term of the docs each time.
- Use everyday words. Explain a technical term in a few words the first time.
- Keep a noun chain to three words or fewer.
- Use the active voice, with a named actor in an instruction.
- Use a colon or a period, not a long dash.
- Say plainly when something is unfinished, untested, or unverified.
- Cut filler words, such as "leverage", "utilize", and "delve".
- Describe the thing as it is. Do not tell its history.
- A diagram is a JSON spec in `docs/diagrams/src`, drawn as SVG. Never use a Mermaid block or a picture of text.

The Tollgate plugin of Claude Code has a writing check, `setup/check_writing.py`. It finds banned words, long dashes, filler, Mermaid blocks, and links to files that do not exist. Run it with `--staged` before you commit. Without the plugin, read your change against the list above.

## Security

Never commit a key, a token, an account ID of a real account, or a real profile name. Use placeholders, such as `i-0123456789abcdef0`, `111111111111`, and `my-profile`. Report a security problem as [SECURITY.md](SECURITY.md) says. Never report it in an issue.
