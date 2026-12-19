package run

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"sync"
)

// Result is the answer of a fake tool: its output and its exit code.
type Result struct {
	Stdout string
	Stderr string
	Code   int
	Err    error // wins over Code. Use it for a failure that is not an exit code.
}

// Fake is a Runner for tests. It records each call, and Handle decides the
// result. A nil Handle gives success with no output. It is safe for use by
// many goroutines.
type Fake struct {
	Handle  func(ctx context.Context, c Cmd) Result
	Missing []string // names that LookPath reports as not installed

	mu    sync.Mutex
	calls []Cmd
}

// Run implements Runner.
func (f *Fake) Run(ctx context.Context, c Cmd) error {
	r := f.call(ctx, c)
	if c.Stdout != nil && r.Stdout != "" {
		_, _ = io.WriteString(c.Stdout, r.Stdout)
	}
	if c.Stderr != nil && r.Stderr != "" {
		_, _ = io.WriteString(c.Stderr, r.Stderr)
	}
	return r.err(c)
}

// Output implements Runner.
func (f *Fake) Output(ctx context.Context, c Cmd) ([]byte, error) {
	r := f.call(ctx, c)
	err := r.err(c)
	if exitErr, ok := errors.AsType[*ExitError](err); ok && r.Stderr != "" {
		exitErr.Err = fmt.Errorf("%w: %s", exitErr.Err, r.Stderr)
	}
	return []byte(r.Stdout), err
}

// LookPath implements Runner.
func (f *Fake) LookPath(name string) (string, error) {
	if slices.Contains(f.Missing, name) {
		return "", &exec.Error{Name: name, Err: exec.ErrNotFound}
	}
	return "/usr/bin/" + name, nil
}

// Calls returns a copy of the calls so far, in the order they started.
func (f *Fake) Calls() []Cmd {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

// Names returns the tool name of each call so far. A test uses it to check
// the order of the tools without the arguments.
func (f *Fake) Names() []string {
	var names []string
	for _, c := range f.Calls() {
		names = append(names, c.Name)
	}
	return names
}

// call records c before Handle runs, so a test sees a call that blocks.
func (f *Fake) call(ctx context.Context, c Cmd) Result {
	f.mu.Lock()
	f.calls = append(f.calls, c)
	f.mu.Unlock()
	if f.Handle == nil {
		return Result{}
	}
	return f.Handle(ctx, c)
}

// err builds the error like Exec does, so code under test sees the same
// types.
func (r Result) err(c Cmd) error {
	if r.Err != nil {
		return r.Err
	}
	if r.Code != 0 {
		return &ExitError{Code: r.Code, Err: fmt.Errorf("%s exited with code %d", c.Name, r.Code)}
	}
	return nil
}
