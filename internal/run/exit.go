// Package run starts the system tools and checks that they are installed.
// Only this package starts a process, so a test swaps in Fake and runs no
// real tool. Lint enforces the rule.
package run

import (
	"context"
	"errors"
	"fmt"
)

// ExitError carries the exit code that `ck` ends with. Code is the code of the
// tool, so a script that calls `ck` sees the same code. A plain error ends
// with code 1.
type ExitError struct {
	Code int
	Err  error
}

// Error returns the text of Err, or the bare code when Err is nil.
func (e *ExitError) Error() string {
	if e.Err == nil {
		return fmt.Sprintf("exit code %d", e.Code)
	}
	return e.Err.Error()
}

// Unwrap returns Err, so errors.Is and errors.As see through the wrapper.
func (e *ExitError) Unwrap() error { return e.Err }

// ExitCode returns the code that `ck` ends with for err: 0 for nil, the code
// of an ExitError in the chain, 130 for a cancelled context, and 1 for any
// other error. 130 is 128 plus SIGINT, the code that a shell reports for
// Ctrl+C. The cancel check comes first, so it wins over an ExitError.
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	if errors.Is(err, context.Canceled) {
		return 130
	}
	if exitErr, ok := errors.AsType[*ExitError](err); ok {
		return exitErr.Code
	}
	return 1
}
