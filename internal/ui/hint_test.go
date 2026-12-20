package ui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestHintKeepsTheCauseAndTheChain(t *testing.T) {
	t.Parallel()
	base := errors.New("no instance named \"web-1\"")

	err := Hint(base, "ck aws ec2 ls")

	if err.Error() != base.Error() {
		t.Errorf("Error() = %q, want the cause alone: %q", err.Error(), base.Error())
	}
	if !errors.Is(err, base) {
		t.Error("errors.Is does not find the cause")
	}
	hintCases := []struct {
		name string
		err  error
		want string
	}{
		{"a hinted error", err, "ck aws ec2 ls"},
		{"a wrapper that adds context keeps the hint", fmt.Errorf("start: %w", err), "ck aws ec2 ls"},
		{"the outer hint wins over an inner one", Hint(err, "ck doctor"), "ck doctor"},
		{"no hint", base, ""},
	}
	for _, tt := range hintCases {
		t.Run(tt.name, func(t *testing.T) {
			if got := HintOf(tt.err); got != tt.want {
				t.Errorf("HintOf = %q, want %q", got, tt.want)
			}
		})
	}
	if Hint(nil, "ck doctor") != nil {
		t.Error("Hint(nil) must be nil")
	}
}

func TestErrorPrintsTheCauseAndTheHint(t *testing.T) {
	t.Parallel()
	hinted := Hint(errors.New("no instance named \"web-1\""), "ck aws ec2 ls")
	plain := errors.New("the call failed")
	tests := []struct {
		name  string
		color bool
		json  bool
		err   error
		want  string // expected text after the escape codes go
		codes bool   // the raw output has escape codes
	}{
		{"hint, color", true, false, hinted, " ✗ ERROR  no instance named \"web-1\"\n     try  ck aws ec2 ls\n", true},
		{"hint, plain", false, false, hinted, "✗ no instance named \"web-1\"\n  try: ck aws ec2 ls\n", false},
		{"hint, json", true, true, hinted, "✗ no instance named \"web-1\"\n  try: ck aws ec2 ls\n", false},
		{"no hint, color", true, false, plain, " ✗ ERROR  the call failed\n", true},
		{"no hint, plain", false, false, plain, "✗ the call failed\n", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			u, _, errOut := styledUI(tt.color, tt.json)

			u.Error(tt.err)

			if got := stripCodes(errOut.String()); got != tt.want {
				t.Errorf("stderr = %q, want %q", got, tt.want)
			}
			if has := strings.Contains(errOut.String(), "\x1b["); has != tt.codes {
				t.Errorf("escape codes = %v, want %v: %q", has, tt.codes, errOut.String())
			}
		})
	}
}

func TestColoredErrorHasARedBadgeADimTryAndACyanCommand(t *testing.T) {
	t.Parallel()
	u, _, errOut := styledUI(true, false)

	u.Error(Hint(errors.New("boom"), "ck doctor"))

	// Bold, reverse, and red make the badge a red block. The cause keeps the
	// color of the terminal. "try" is bright black, and the command is cyan.
	want := "\x1b[1;7;31m ✗ ERROR \x1b[m boom\n" +
		"     \x1b[90mtry\x1b[m  \x1b[36mck doctor\x1b[m\n"
	if got := errOut.String(); got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}
}

func TestColoredErrorWithNoHintHasOneLine(t *testing.T) {
	t.Parallel()
	u, _, errOut := styledUI(true, false)

	u.Error(errors.New("boom"))

	if got, want := errOut.String(), "\x1b[1;7;31m ✗ ERROR \x1b[m boom\n"; got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}
}

func TestColoredErrorKeepsTheLinesOfALongCauseUnderTheFirst(t *testing.T) {
	t.Parallel()
	u, _, errOut := styledUI(true, false)

	u.Error(errors.New("first\nsecond"))

	if got, want := stripCodes(errOut.String()), " ✗ ERROR  first\n          second\n"; got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}
}
