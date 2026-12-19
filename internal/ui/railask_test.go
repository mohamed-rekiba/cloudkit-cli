package ui

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"charm.land/huh/v2"
	"github.com/charmbracelet/x/ansi"
)

func askRail(cols int, answer func(context.Context, string) (bool, error)) (*UI, *strings.Builder) {
	u, errOut := openRailUI(cols)
	u.Terminal = true
	u.Answer = answer
	var sb strings.Builder
	u.Err = &sb
	_ = errOut
	return u, &sb
}

func answers(v bool) func(context.Context, string) (bool, error) {
	return func(context.Context, string) (bool, error) { return v, nil }
}

func TestAskOnTheRailLeavesAnAnswerLine(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		yes  bool
		want string
		mark string
	}{
		{true, "│ ✔ Stop my-instance? Yes\n", ansiGreen + "✔"},
		{false, "│ ● Stop my-instance? No\n", ansiCyan + "●"},
	} {
		t.Run(strconv.FormatBool(c.yes), func(t *testing.T) {
			t.Parallel()
			u, errOut := askRail(100, answers(c.yes))
			if err := u.Begin("aws", "ec2 stop", ""); err != nil {
				t.Fatal(err)
			}
			errOut.Reset()
			got, err := u.Ask(context.Background(), "Stop my-instance?", false)
			if err != nil || got != c.yes {
				t.Fatalf("Ask = %v, %v", got, err)
			}
			if text := stripCodes(errOut.String()); text != c.want {
				t.Errorf("answer line = %q, want %q", text, c.want)
			}
			if !strings.Contains(errOut.String(), c.mark) {
				t.Errorf("the mark has no color %q: %q", c.mark, errOut.String())
			}
		})
	}
}

func TestAskWithYesShowsTheFlagInTheAnswerLine(t *testing.T) {
	t.Parallel()
	u, errOut := askRail(100, func(context.Context, string) (bool, error) {
		t.Error("the question was asked with --yes")
		return false, nil
	})
	if err := u.Begin("aws", "ec2 stop", ""); err != nil {
		t.Fatal(err)
	}
	errOut.Reset()
	got, err := u.Ask(context.Background(), "Stop my-instance?", true)
	if err != nil || !got {
		t.Fatalf("Ask = %v, %v", got, err)
	}
	if text := stripCodes(errOut.String()); text != "│ ✔ Stop my-instance? Yes (--yes)\n" {
		t.Errorf("answer line = %q", text)
	}
}

func TestAskWithNoRailLeavesNoAnswerLine(t *testing.T) {
	t.Parallel()
	u, errOut := askRail(100, answers(true))
	got, err := u.Ask(context.Background(), "Stop my-instance?", false)
	if err != nil || !got || errOut.Len() != 0 {
		t.Errorf("Ask = %v, %v, wrote %q", got, err, errOut.String())
	}
	got, err = u.Ask(context.Background(), "Stop my-instance?", true)
	if err != nil || !got || errOut.Len() != 0 {
		t.Errorf("Ask with --yes = %v, %v, wrote %q", got, err, errOut.String())
	}
}

func TestConfirmNoOnTheRailEndsItWithAWarningAndStillFails(t *testing.T) {
	t.Parallel()
	u, errOut := askRail(100, answers(false))
	if err := u.Begin("aws", "ec2 stop", ""); err != nil {
		t.Fatal(err)
	}
	errOut.Reset()
	err := u.Confirm(context.Background(), "Stop my-instance?", false)
	if err == nil || err.Error() != "stopped: you answered no" {
		t.Fatalf("Confirm = %v, want the error of an answer of no", err)
	}
	want := "│ ● Stop my-instance? No\n╰ ▲ stopped: you answered no\n"
	if text := stripCodes(errOut.String()); text != want {
		t.Errorf("rail =\n%q\nwant\n%q", text, want)
	}
	if u.RailOpen() {
		t.Error("the rail is still open")
	}
	if !IsShown(err) {
		t.Error("the error is not marked as shown")
	}
	errOut.Reset()
	u.Error(err)
	if errOut.Len() != 0 {
		t.Errorf("Error wrote %q for an answer of no that the rail shows", errOut.String())
	}
}

func TestConfirmNoWithNoRailKeepsTheErrorForPrinting(t *testing.T) {
	t.Parallel()
	u, errOut := askRail(100, answers(false))
	err := u.Confirm(context.Background(), "Stop my-instance?", false)
	if err == nil || IsShown(err) || errOut.Len() != 0 {
		t.Fatalf("Confirm = %v, shown = %v, wrote %q", err, IsShown(err), errOut.String())
	}
	u.Error(err)
	if !strings.Contains(errOut.String(), "stopped: you answered no") {
		t.Errorf("Error wrote %q", errOut.String())
	}
}

func TestConfirmYesOnTheRailLeavesTheDoneLine(t *testing.T) {
	t.Parallel()
	u, errOut := askRail(100, answers(true))
	if err := u.Begin("aws", "ec2 stop", ""); err != nil {
		t.Fatal(err)
	}
	errOut.Reset()
	if err := u.Confirm(context.Background(), "Stop my-instance?", false); err != nil {
		t.Fatal(err)
	}
	if text := stripCodes(errOut.String()); text != "│ ✔ Stop my-instance? Yes\n" {
		t.Errorf("answer line = %q", text)
	}
}

func TestAskErrorFromThePromptStaysAnError(t *testing.T) {
	t.Parallel()
	want := errors.New("aborted")
	u, _ := askRail(100, func(context.Context, string) (bool, error) { return false, want })
	if err := u.Begin("", "x", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := u.Ask(context.Background(), "Go on?", false); !errors.Is(err, want) {
		t.Errorf("Ask error = %v", err)
	}
}

func TestQuestionPromptHasTheDefaultAnswerLitAndTheButtonsOnTheRail(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		def  bool
		want string
	}{
		{true, "│   ● Yes   ○ No"},
		{false, "│   ○ Yes   ● No"},
	} {
		t.Run(strconv.FormatBool(c.def), func(t *testing.T) {
			t.Parallel()
			var ok bool
			f := askConfirm("Stop my-instance (i-0123456789abcdef0) in us-east-1?", c.def, &ok)
			plain := stripCodes(view(huh.NewGroup(f)))
			if !strings.Contains(plain, "│ ◆ Stop my-instance (i-0123456789abcdef0) in us-east-1?") ||
				!strings.Contains(plain, c.want) {
				t.Errorf("the prompt has no %q:\n%s", c.want, plain)
			}
			lines := strings.Split(plain, "\n")
			if strings.TrimRight(lines[1], " ") != "│" {
				t.Errorf("no blank rail line under the question: %q", lines[1])
			}
			if ok != c.def {
				t.Errorf("the value starts as %v, want the default %v", ok, c.def)
			}
		})
	}
}

func TestAnswerLinesFitTheTerminalAt60And100And120(t *testing.T) {
	t.Parallel()
	q := "Stop my-instance (i-0123456789abcdef0) in us-east-1 and wait for the state `stopped` before the next step runs?"
	for _, cols := range []int{60, 100, 120} {
		t.Run(strconv.Itoa(cols), func(t *testing.T) {
			t.Parallel()
			u, errOut := askRail(cols, answers(true))
			if err := u.Begin("aws", "ec2 stop", ""); err != nil {
				t.Fatal(err)
			}
			errOut.Reset()
			if _, err := u.Ask(context.Background(), q, true); err != nil {
				t.Fatal(err)
			}
			if err := u.Confirm(context.Background(), q, true); err != nil {
				t.Fatal(err)
			}
			for i, l := range strings.Split(strings.TrimSuffix(stripCodes(errOut.String()), "\n"), "\n") {
				if w := ansi.StringWidth(l); w > cols-1 {
					t.Errorf("line %d is %d columns, want at most %d: %q", i, w, cols-1, l)
				}
			}
		})
	}
}

func TestEndDrawsWithColorOnStderrOnly(t *testing.T) {
	t.Parallel()
	var out, errOut bytes.Buffer
	u := &UI{Out: &out, Err: &errOut, ErrColor: true, Clock: Clock{}}
	if err := u.Begin("AWS", "ec2 ls", ""); err != nil {
		t.Fatal(err)
	}

	if err := u.End(MarkDone, "done", ""); err != nil {
		t.Fatal(err)
	}

	if got := ansi.Strip(errOut.String()); !strings.HasSuffix(got, "╰ ✔ done\n") || out.Len() != 0 || u.RailOpen() {
		t.Errorf("stderr = %q, rail open = %v; want the closing line and a closed rail", got, u.RailOpen())
	}
}

func TestConfirmDefaultAnswerNoEndsTheRailAndIsShown(t *testing.T) {
	t.Parallel()
	var out, errOut bytes.Buffer
	u := &UI{Out: &out, Err: &errOut, ErrColor: true, Terminal: true,
		Answer: func(context.Context, string) (bool, error) { return false, nil }}
	_ = u.Begin("", "shell install", "")

	err := u.ConfirmDefault(context.Background(), "Write the file?", false, true)

	if err == nil || !IsShown(err) || !strings.Contains(ansi.Strip(errOut.String()), "╰ ▲ stopped: you answered no") {
		t.Errorf("err = %v, stderr = %q; want a shown error and the closing line", err, errOut.String())
	}
}
