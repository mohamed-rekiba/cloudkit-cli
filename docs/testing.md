# Testing

Cloud Kit uses the standard `testing` package. `make test` runs every test with no cloud credentials and no network.

The tests prove the logic of `ck`: the calls that it makes, what it prints, and the exit code. They do not prove the behavior of the system tools. A change that depends on a system tool, such as a reverse forward through IAP, also needs one run against a real instance, and the change says so.

## Run the tests

| Command | What it runs |
|---|---|
| `make test` | `gotest`, `scripttest`, and `pstest`. |
| `make gotest` | `go test -race -cover ./...` |
| `make scripttest` | `test/test_commit_subject.sh` and `test/test_install.sh`. |
| `make pstest` | `test/test_install.ps1`, when `pwsh` is installed. Without `pwsh`, it prints a line and skips. |
| `make lint` | `golangci-lint` and `shellcheck`. |
| `make proto-check` | Lints `cloud.proto`, makes the Go code again, and fails when it differs. |
| `make tidy-check` | Runs `go mod tidy`, and fails when `go.mod` or `go.sum` changes. |
| `make ci` | `lint`, `test`, `build`, `tidy-check`, and `proto-check`. CI runs the same target. |

One package: `go test ./internal/job/...`. One test: `go test ./internal/cli -run TestWholeTreeFollowsTheContractRules`.

CI has a second job that runs `go test ./...` on a Windows runner, and `test/test_install.ps1` in PowerShell 7 and in Windows PowerShell 5.1. The race detector needs cgo, so that job runs without it.

## How tests are written

- A table test with `t.Run` where cases share a shape. `t.Parallel` where tests share no state.
- A fake is a plain struct that implements the runner or an SDK interface.
- A test checks what our code does with the result of a fake: the next call, the output, or the exit code. A test that only checks what the fake returned proves nothing.
- A test builds its own command tree with a `Factory` of fakes, and runs it with arguments, as a person does.
- A test never weakens a check to pass. A skipped or loosened test needs a reason in the code.

## The kinds of test

### Unit tests

Each package has tests next to its code. Most of the logic sits in packages that have no cobra command, such as `internal/cloud/aws`, `internal/sshrun`, `internal/session`, and `internal/shellinit`, so these tests call the code directly.

Golden files hold the expected table and doctor output of `internal/ui`, in `internal/ui/testdata`. `go test ./internal/ui -update` rewrites them. The `-update` flag belongs to that package only, so run it for that package, never for `./...`. The diff of the golden files shows in review.

### Command tests

A command test runs a command tree through `apptest.Run`. It builds the root with the global flags, runs the arguments, and returns the exit code, stdout, and stderr. The test checks the output and the calls that the fake runner recorded. `apptest` also has helpers for the width of the rail, host files, the completion of a command line, and the values of a table.

### Tree tests and the command contract

The command contract is the set of rules that every command follows: help text, examples, flags, errors, and output. `internal/job/jobtest` checks the rules by walking the tree.

- `jobtest.Run(t, root, rules, known)` visits every visible command and runs each rule on it. A `Rule` is a name and a check.
- `jobtest.ContractRules()` returns `arguments-have-a-lookup`, `arguments-have-an-example`, `writes-take-yes`, `lists-take-output`, `pick-flags-have-a-lookup`, and `commands-declare-explain`. The rules read the tags of a command, never its name.
  - `pick-flags-have-a-lookup`: a flag that `app.MarkPick` tags is a string flag with a completion.
  - `commands-declare-explain`: each command without subcommands has an `app.MarkExplain` tag. `ExplainShows` stops where the command would act. `ExplainRuns` changes nothing and calls no cloud, so the command runs as usual. A command that writes or starts a tool must be `ExplainShows`.
- `jobtest.HintsNameACommand` checks that each hint names a command and flags that exist.
- A rule can have an exception for one command path. An exception needs a reason, and a test fails on an exception for a command that passes.
- `known` lists failures that nobody has fixed yet. The list may only shrink: a test fails on an entry that passes. In the tests of `ck` it is empty.

`internal/cli/tree_test.go` runs the rules on the whole tree. `internal/cli/awscmd` and `internal/cli/gcpcmd` run them on their own trees.

### `jobtest.Parity`

`jobtest.Parity(t, a, b, allowed)` compares two cloud subtrees, such as `ck aws ec2` and `ck gcp gce`. They must have the same commands. Each command must have the same flags, with the same type, default, and help, and the same short help. `allowed` maps each difference to its reason. A reason is required, and an entry for a difference that is gone fails the test, so the table only shrinks. A command that one cloud has by design carries a `job.MarkCloudOnly` tag with a reason, and needs no entry.

### `jobtest.RunCloud`

`jobtest.RunCloud(t, c)` checks the contract of one cloud part with calls that need no network: the names in `Info`, the help text, the flags, and the answers that a part gives with no call. Every cloud passes it:

- the AWS and the GCP cloud part, in process (the `awscmd` and `gcpcmd` tests),
- the fake cloud, in process, and the client of a test plugin, through gRPC (`internal/plugin`).

`plugintest.RunCloud` runs `jobtest.RunCloud`, then checks a cloud against the data of the fake cloud. [plugins.md](plugins.md#test-a-plugin) describes the plugin tests.

### Script tests

`test/` holds the tests of the scripts in `scripts/`:

- `test_commit_subject.sh` tests `check-commit-subject.sh`, the check of a commit subject.
- `test_install.sh` tests `install.sh` with fake releases in a temp folder, over `file://` URLs and a fake `uname`.
- `test_install.ps1` runs the same cases for `install.ps1`, with fake releases.

`shellcheck` checks the scripts and their tests.

### Tests that need a shell

- The tests of the bash and zsh hook in `internal/shellinit` need `sh`, so they run on Unix only. A zsh test skips when `zsh` is not on `PATH`.
- The tests of the PowerShell hook run when `pwsh` is on `PATH`, and skip when it is not.
- A test that needs a link skips on a system that has none.

## The fakes

| Fake | Package | What it does |
|---|---|---|
| The runner | `internal/run` (`run.Fake`) | Records each call. Its `Handle` function returns a `run.Result` (stdout, stderr, exit code, or an error). `Missing` lists tools that `LookPath` does not find. `Calls()` and `Names()` read the record. |
| AWS SDK clients | `internal/cloud/aws/awstest` | Fakes of the SDK clients. They answer the identity call, hold instances, apply the filters that `ck` sends, and record the calls that change an instance. |
| `gcloud` output | `internal/cloud/gcp/gcptest` | Builds the JSON that `gcloud` prints for an instance, a list, and a managed instance group. Pair it with `run.Fake`. |
| A command tree | `internal/app/apptest` | `Root`, `Run`, and `Execute` build and run a tree with a `Factory` of fakes. |
| A cloud | `internal/plugin/plugintest` | The fake cloud, `Plain`, `Build`, and `RunCloud`. |

The `Factory` has hooks for the parts that a test must control. They sit in `app.Deps`:

- the clock (`Now`),
- the waits of the reconnect loop (`Sleep`),
- the pick list (`Select`),
- the yes or no question (`Answer`),
- the check that a shell still runs (`Alive`),
- the OS that the paths follow (`GOOS`, which lets a test run a Windows path).

The update notice has its own wait, `cli.Deps.NoticeWait`. A test gives a long one to a server that answers, so a slow machine never drops the answer, and a short one to a server that hangs.

Each AWS SDK client sits behind a small interface in `internal/cloud/aws`, so `awstest` implements only the calls that the package makes.

## What the tests cover

Each area below has tests for the failure cases, not only for success.

| Area | Where | Cases |
|---|---|---|
| Reconnect loop | `internal/sshrun/loop_test.go` | A drop, then recovery. A stop after 5 failed tries in a row. A reset after a try of 60 seconds. The jitter stays inside its bounds. |
| `rsync` exit codes | `internal/sshrun` | 0 and 24 are success. 10, 12, 30, 35, and 255 start another try. Any other code stops the sync. |
| Locks | `internal/sshrun/lock_test.go` | A held lock blocks a second start. A lock of a process that ended does not block. |
| Time limits | `internal/run`, `internal/app` | The default time limit, and the value of `--timeout` when a command reads it. |
| Sessions | `internal/session`, `internal/shellinit` | The session file, the pending file, the prune of files of closed shells, and the hook in each shell. |
| Shell install | `internal/shellinit`, `internal/cli` | The target, the marked line, a second run, a link, and `uninstall`. |
| Doctor | `internal/cli/doctor_test.go` | Each system tool missing, `aws` at major version 1, and each field of a host entry missing. |
| Update | `internal/selfupdate`, `internal/cli` | The archive, the swap of the binary on each system, and the update notice with and without a cache. |
| Profiles | `internal/cloud/aws/profiles_test.go` | Each profile type, `[sso-session]`, a `source_profile` chain, a loop in a chain, and a file that does not exist. |
| Plugins | `internal/plugin` | The trust check, a changed or a missing program, another protocol, and the reserved names. |
| Output | `internal/ui` | `-o json` writes only JSON to stdout, also when there are warnings. |
| No terminal | the command tests | A command that needs a pick list or an answer fails with no terminal, and names the choices or the `--yes` flag. |
