package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// defaultGraceDelay is 2 seconds, which is long enough for ssh or an SSM
// shell to see Ctrl+C and close its session.
const defaultGraceDelay = 2 * time.Second

// Cmd is one call of a system tool. The runner never passes it to a shell.
type Cmd struct {
	Name   string
	Args   []string
	Env    []string // KEY=value pairs. They add to the environment of ck and do not replace it.
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	// Foreground marks a tool that owns the terminal, such as an SSM shell.
	// The terminal sends Ctrl+C to the whole foreground group, so the tool
	// already got the signal when the context ends. It gets a grace time to
	// exit on its own before `ck` stops it.
	Foreground bool
}

// String returns the call as a shell line. The log of `--verbose` uses it, so
// a user can paste the line into a shell.
func (c Cmd) String() string {
	parts := make([]string, 0, len(c.Args)+1)
	parts = append(parts, Quote(c.Name))
	for _, a := range c.Args {
		parts = append(parts, Quote(a))
	}
	return strings.Join(parts, " ")
}

// Runner starts system tools. Exec is the real one. Fake stands in for it in
// tests.
type Runner interface {
	// Run runs the tool and waits for it. A non-zero exit gives an *ExitError,
	// so the exit code of the tool becomes the exit code of `ck`.
	Run(ctx context.Context, c Cmd) error
	// Output runs the tool and returns its stdout. The stderr of the tool goes
	// into the error when the tool fails, so the user sees why.
	Output(ctx context.Context, c Cmd) ([]byte, error)
	// LookPath finds the tool on PATH.
	LookPath(name string) (string, error)
}

// Exec runs system tools with os/exec. The zero value works.
type Exec struct {
	// StopDelay is how long a tool has to end after the clean stop before
	// the kill. It also bounds the wait for the output pipes. The default is
	// 5 seconds.
	StopDelay time.Duration
	// GraceDelay is how long a Foreground tool has to exit on its own after
	// the context ends, before the clean stop. The default is 2 seconds.
	GraceDelay time.Duration
}

// Run implements Runner.
func (e *Exec) Run(ctx context.Context, c Cmd) error {
	cmd, release := e.command(ctx, c)
	defer release()
	cmd.Stdin, cmd.Stdout, cmd.Stderr = c.Stdin, c.Stdout, c.Stderr
	return e.wait(ctx, c, cmd.Run())
}

// Output implements Runner.
func (e *Exec) Output(ctx context.Context, c Cmd) ([]byte, error) {
	cmd, release := e.command(ctx, c)
	defer release()
	var stdout, stderr bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = c.Stdin, &stdout, &stderr
	err := e.wait(ctx, c, cmd.Run())
	if exitErr, ok := errors.AsType[*ExitError](err); ok {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			exitErr.Err = fmt.Errorf("%w: %s", exitErr.Err, msg)
		}
	}
	return stdout.Bytes(), err
}

// LookPath implements Runner.
func (e *Exec) LookPath(name string) (string, error) { return exec.LookPath(name) }

// command builds the process. The caller calls release when the process has
// ended, so the grace timer of a Foreground tool does not leak.
func (e *Exec) command(ctx context.Context, c Cmd) (cmd *exec.Cmd, release func()) {
	release = func() {}
	if c.Foreground {
		ctx, release = e.afterGrace(ctx)
	}
	// The arguments go as a list and no shell sees them, so a value with a
	// space or a quote stays one argument.
	cmd = exec.CommandContext(ctx, c.Name, c.Args...) //nolint:gosec // G204: running a system tool with the arguments of the user is the job of this package
	if c.Env != nil {
		cmd.Env = append(os.Environ(), c.Env...)
	}
	// Ask for a clean stop first where the system has one (see stop). For a
	// Foreground tool, ctx ends only after the grace time.
	cmd.Cancel = func() error { return stop(cmd.Process) }
	cmd.WaitDelay = e.StopDelay
	if cmd.WaitDelay == 0 {
		cmd.WaitDelay = 5 * time.Second
	}
	return cmd, release
}

// afterGrace returns a context that ends GraceDelay after ctx ends. In that
// time the terminal has sent Ctrl+C to the tool, and the tool can exit on its
// own before `ck` sends a signal. WithoutCancel keeps the new context alive
// when ctx ends. The caller calls the returned function when the process has
// ended.
func (e *Exec) afterGrace(ctx context.Context) (context.Context, func()) {
	grace := e.GraceDelay
	if grace == 0 {
		grace = defaultGraceDelay
	}
	late, cancel := context.WithCancel(context.WithoutCancel(ctx))
	stopWatch := context.AfterFunc(ctx, func() {
		timer := time.NewTimer(grace)
		defer timer.Stop()
		select {
		case <-timer.C:
			cancel()
		case <-late.Done():
		}
	})
	return late, func() {
		stopWatch()
		cancel()
	}
}

// wait turns the error of os/exec into the error that Runner promises. A
// cancelled context wins over the exit code of the stopped tool, except for a
// Foreground tool: its exit code is the answer of the user, such as the
// `exit` of a remote shell.
func (e *Exec) wait(ctx context.Context, c Cmd, err error) error {
	if err == nil {
		return nil
	}
	if !c.Foreground && ctx.Err() != nil {
		return fmt.Errorf("%s: %w", c.Name, ctx.Err())
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		code := exitErr.ExitCode()
		return &ExitError{Code: code, Err: fmt.Errorf("%s exited with code %d", c.Name, code)}
	}
	if errors.Is(err, exec.ErrNotFound) {
		return fmt.Errorf("%s is not installed: %w", c.Name, err)
	}
	return fmt.Errorf("%s: %w", c.Name, err)
}

// Logged writes one line for each call to Log before the call runs. The
// `--verbose` flag wraps the runner with it.
type Logged struct {
	Runner
	Log io.Writer
}

// Run implements Runner.
func (l Logged) Run(ctx context.Context, c Cmd) error {
	_, _ = fmt.Fprintf(l.Log, "+ %s\n", c)
	return l.Runner.Run(ctx, c)
}

// Output implements Runner.
func (l Logged) Output(ctx context.Context, c Cmd) ([]byte, error) {
	_, _ = fmt.Fprintf(l.Log, "+ %s\n", c)
	return l.Runner.Output(ctx, c)
}

// Quote writes s as one POSIX shell word. A word of plain characters stays as
// it is. Any other word goes in single quotes. A single quote inside it ends
// the quotes, gets a backslash, and starts the quotes again. The result is
// for display and for POSIX shells. It is not safe for cmd.exe.
func Quote(s string) string {
	if s != "" && strings.IndexFunc(s, needsQuote) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// needsQuote reports whether r is outside the set that every POSIX shell
// treats as plain.
func needsQuote(r rune) bool {
	plain := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./=:@%+,", r)
	return !plain
}
