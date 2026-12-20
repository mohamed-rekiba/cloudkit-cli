package ui

import (
	"errors"
	"strings"
)

// hinted is an error with the next command to run.
type hinted struct {
	err  error
	hint string
}

// Error returns the cause alone. The hint is a separate line.
func (h *hinted) Error() string { return h.err.Error() }
func (h *hinted) Unwrap() error { return h.err }

// Hint returns err with a hint: the next command to run. The text of the
// error stays the cause alone, and errors.Is and errors.As still see the
// whole chain. A nil error stays nil.
func Hint(err error, hint string) error {
	if err == nil {
		return nil
	}
	return &hinted{err: err, hint: hint}
}

// HintOf returns the hint of the outermost hinted error in the chain, or an
// empty string.
func HintOf(err error) string {
	if h, ok := errors.AsType[*hinted](err); ok {
		return h.hint
	}
	return ""
}

// shown is an error that the rail already shows, such as the end of the rail
// after an answer of no. Error writes nothing for it. The command still fails,
// so the exit code does not change.
type shown struct{ err error }

func (s *shown) Error() string { return s.err.Error() }
func (s *shown) Unwrap() error { return s.err }

// Shown marks err as shown already. Use it for a failure that the person has
// seen, such as the error line of a tool that ran in the foreground. A nil
// error stays nil.
func Shown(err error) error {
	if err == nil {
		return nil
	}
	return &shown{err: err}
}

// IsShown reports whether the rail already shows err.
func IsShown(err error) bool {
	_, ok := errors.AsType[*shown](err)
	return ok
}

// UsageHint adds the hint for a wrong command or flag to err. path is the
// path of the command that was running, such as "ck aws ec2 ls". An unknown
// command gets "<path> --help" for the command that did not know it ("ck", or
// "ck aws"). An unknown flag gets the help of the command that got the flag.
// Any other error, and an error that has a hint already, stays as it is.
// cobra gives these errors as plain text, so the prefix is the only way to
// find them.
func UsageHint(err error, path string) error {
	if err == nil || HintOf(err) != "" {
		return err
	}
	msg := err.Error()
	for _, prefix := range []string{"unknown command ", "unknown flag: ", "unknown shorthand flag: "} {
		if strings.HasPrefix(msg, prefix) {
			return Hint(err, path+" --help")
		}
	}
	return err
}
