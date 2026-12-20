package ui

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestErrorClosesAnOpenRailBeforeTheErrorBlock(t *testing.T) {
	t.Parallel()
	u, errOut := openRailUI(100)
	if err := u.Begin("aws", "ec2 stop", "my-instance"); err != nil {
		t.Fatal(err)
	}
	u.Info("Found my-instance")
	errOut.Reset()
	u.Error(Hint(errors.New("the instance is already stopped"), "ck aws ec2 start my-instance"))
	want := "╰\n\n ✘ ERROR  the instance is already stopped\n     try  ck aws ec2 start my-instance\n"
	if got := stripCodes(errOut.String()); got != want {
		t.Errorf("error =\n%q\nwant\n%q", got, want)
	}
	if u.RailOpen() {
		t.Error("the rail is still open")
	}
	got := errOut.String()
	if !strings.Contains(got, "\x1b[1;7;31m ✘ ERROR ") || !strings.Contains(got, ansiGray+"try") || !strings.Contains(got, ansiCyan+"ck aws ec2 start my-instance") {
		t.Errorf("the badge, the label, or the command has the wrong style: %q", got)
	}
}

func TestErrorBeforeAnyRailIsTheBlockAlone(t *testing.T) {
	t.Parallel()
	u, errOut := openRailUI(100)
	u.Error(Hint(errors.New("unknown flag: --bad"), "ck aws ec2 ls --help"))
	want := " ✗ ERROR  unknown flag: --bad\n     try  ck aws ec2 ls --help\n"
	if got := stripCodes(errOut.String()); got != want {
		t.Errorf("error = %q, want %q", got, want)
	}
}

func TestErrorWithPlainOutputKeepsItsFormAndLeavesNoRail(t *testing.T) {
	t.Parallel()
	u, errOut := plainRailUI()
	_ = u.Begin("aws", "ec2 stop", "")
	u.Error(Hint(errors.New("boom"), "ck doctor"))
	if got, want := errOut.String(), "✗ boom\n  try: ck doctor\n"; got != want {
		t.Errorf("error = %q, want %q", got, want)
	}
}

func TestErrorOnARailKeepsTheLinesOfALongCauseUnderTheFirst(t *testing.T) {
	t.Parallel()
	u, errOut := openRailUI(100)
	if err := u.Begin("", "doctor", ""); err != nil {
		t.Fatal(err)
	}
	errOut.Reset()
	u.Error(errors.New("first\nsecond"))
	if got, want := stripCodes(errOut.String()), "╰\n\n ✘ ERROR  first\n          second\n"; got != want {
		t.Errorf("error = %q, want %q", got, want)
	}
}

func TestErrorOnARailFitsTheTerminalAt60And100And120(t *testing.T) {
	t.Parallel()
	cause := "the call to `aws ec2 describe-instances` failed with a long message that goes on and on " + strings.Repeat("and on ", 20)
	hint := "ck aws ec2 ls --profile my-profile --region us-east-1 " + strings.Repeat("--flag ", 20)
	for _, cols := range []int{60, 100, 120} {
		t.Run(strconv.Itoa(cols), func(t *testing.T) {
			t.Parallel()
			u, errOut := openRailUI(cols)
			if err := u.Begin("aws", "ec2 ls", ""); err != nil {
				t.Fatal(err)
			}
			errOut.Reset()
			u.Error(Hint(errors.New(cause), hint))
			lines := strings.Split(strings.TrimSuffix(stripCodes(errOut.String()), "\n"), "\n")
			for i, l := range lines {
				if w := ansi.StringWidth(l); w > cols-1 {
					t.Errorf("line %d is %d columns, want at most %d: %q", i, w, cols-1, l)
				}
			}
			if !strings.Contains(strings.Join(lines, "\n"), "aws ec2 describe-instances") {
				t.Errorf("the name was broken:\n%s", strings.Join(lines, "\n"))
			}
		})
	}
}

func TestUsageHintPointsAnUnknownCommandAtTheHelpOfItsParent(t *testing.T) {
	t.Parallel()
	err := errors.New(`unknown command "bogus" for "ck"`)
	if got := HintOf(UsageHint(err, "ck")); got != "ck --help" {
		t.Errorf("hint = %q", got)
	}
	err = errors.New(`unknown command "bogus" for "ck aws"`)
	if got := HintOf(UsageHint(err, "ck aws")); got != "ck aws --help" {
		t.Errorf("hint = %q", got)
	}
}

func TestUsageHintPointsAnUnknownFlagAtTheHelpOfTheCommand(t *testing.T) {
	t.Parallel()
	for _, msg := range []string{"unknown flag: --bad", "unknown shorthand flag: 'x' in -x"} {
		t.Run(msg, func(t *testing.T) {
			got := UsageHint(errors.New(msg), "ck aws ec2 ls")
			if h := HintOf(got); h != "ck aws ec2 ls --help" {
				t.Errorf("hint = %q", h)
			}
			if got.Error() != msg {
				t.Errorf("the cause changed: %q", got.Error())
			}
		})
	}
}

func TestUsageHintLeavesOtherErrorsAndHintedErrorsAlone(t *testing.T) {
	t.Parallel()
	other := errors.New("boom")
	tests := []struct {
		name  string
		err   error
		check func(t *testing.T, got error)
	}{
		{"a plain error", other, func(t *testing.T, got error) {
			if got != other {
				t.Errorf("a plain error changed: %v", got)
			}
		}},
		{"an error with a hint", Hint(errors.New("unknown flag: --bad"), "ck doctor"), func(t *testing.T, got error) {
			if h := HintOf(got); h != "ck doctor" {
				t.Errorf("an error with a hint changed: %q", h)
			}
		}},
		{"a nil error", nil, func(t *testing.T, got error) {
			if got != nil {
				t.Error("a nil error changed")
			}
		}},
		{"a wrapped message", fmt.Errorf("run: %w", errors.New("unknown flag: --bad")), func(t *testing.T, got error) {
			if h := HintOf(got); h != "" {
				t.Errorf("a wrapped message got a hint: %q", h)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.check(t, UsageHint(tt.err, "ck aws"))
		})
	}
}
