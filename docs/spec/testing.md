# Testing

cloudkit uses the standard `testing` package. `make test` runs every test with no cloud credentials and no network.

## How tests are written

- Table tests with `t.Run`, and `t.Parallel` where tests share no state.
- Fakes are plain structs that implement the runner or an SDK interface.
- A test checks what our code does with the result of a fake: the next call, the output, or the exit code. A test that only checks what the fake returned proves nothing, so it does not exist.
- Golden files hold the expected table and JSON output. `go test ./... -update` rewrites them, and the diff shows in review.
- A test builds its own command tree with `newRootCmd(deps)` and runs it with arguments, as a user does.

## Tests from the Bash version

Each command of the Bash version keeps its Bash tests until its Go version passes the same cases. The 113 cases in `test/test_ec2.sh` are the spec for `ec2 tunnel` and `ec2 sync`. Step 24 removes the Bash tests with the Bash version.

## Failure tests

These tests must exist. A step that builds the area adds them.

| Area | Cases |
|---|---|
| Reconnect loop | A drop, then recovery. 5 failed tries in a row, then a stop with the code of the last try. A reset after a try of 60 seconds. The jitter stays inside its bounds. |
| `rsync` exit codes | 0 and 24 are success. 10, 12, 30, 35, and 255 start another try. Any other code stops the sync. |
| Locks | A held lock blocks a second start. A lock from a process that died does not block. The lock is released on success, on an error, and on Ctrl+C. |
| Cancellation | Ctrl+C stops `ssh` and `rsync`, releases the lock, and exits. |
| Credentials | Valid. SSO expired, then the login works. SSO expired, then the login fails. Not SSO, and not valid. |
| Lookup | No match. One match. Two matches with a terminal. Two matches without a terminal. |
| Timeouts | A call that hangs ends at the timeout with a clear error. |
| Output | `-o json` writes only JSON to stdout, also when there are warnings. |
| Destructive commands | No terminal and no `--yes`: the command fails and changes nothing. |
| ECS Exec | Exec is off. The agent is not running. The plugin is missing. |
| `doctor` | Each system tool missing. `aws` at major version 1. Each field of the SSH host entry missing. |
| Profiles reader | Each profile type, `[sso-session]`, a `source_profile` chain, a loop in a chain, and a file that does not exist. |

## What tests do not cover

The tests prove the logic of cloudkit, not the behaviour of the system tools. A step that depends on a system tool behaviour, such as a reverse forward through IAP, also runs once against a real instance. The step says so in its done line.
