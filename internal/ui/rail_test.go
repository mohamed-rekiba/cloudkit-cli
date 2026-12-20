package ui

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestFormatTookShowsMillisecondsUnderASecondAndSecondsAbove(t *testing.T) {
	t.Parallel()
	cases := []struct {
		d    time.Duration
		want string
	}{
		{12300 * time.Microsecond, "12.3ms"},
		{400 * time.Microsecond, "0.4ms"},
		{999 * time.Millisecond, "999.0ms"},
		{1250 * time.Millisecond, "1.25s"},
		{time.Second, "1.00s"},
		{59990 * time.Millisecond, "59.99s"},
		{125 * time.Second, "2m05s"},
	}
	for _, c := range cases {
		t.Run(c.want, func(t *testing.T) {
			t.Parallel()
			if got := formatTook(c.d); got != c.want {
				t.Errorf("formatTook(%v) = %q, want %q", c.d, got, c.want)
			}
		})
	}
}

const (
	ansiCyan   = "\x1b[36m"
	ansiGreen  = "\x1b[32m"
	ansiYellow = "\x1b[33m"
	ansiRed    = "\x1b[31m"
	ansiGray   = "\x1b[90m"
)

func TestACopySharesTheRailOfItsSource(t *testing.T) {
	t.Parallel()
	u, _, _ := styledUI(true, false)
	u.ErrColor = true
	u.Err = &bytes.Buffer{}
	c := u.Copy()

	if err := c.Begin("", "ck ec2 sync", ""); err != nil {
		t.Fatal(err)
	}
	if !u.RailOpen() {
		t.Error("the source does not see the rail that the copy opened")
	}
	if err := u.End(MarkNone, "", ""); err != nil {
		t.Fatal(err)
	}
	if c.RailOpen() {
		t.Error("the copy does not see the rail that the source closed")
	}
}

func TestRailOpensHangsLinesOffTheRailAndCloses(t *testing.T) {
	t.Parallel()
	u, _, _ := styledUI(true, false)
	u.ErrColor = true
	var b bytes.Buffer
	u.Err = &b
	for _, err := range []error{
		u.Begin("", "ck ec2 sync", ""),
		u.Line(MarkDone, "Found my-instance"),
		u.Gap(),
		u.End(MarkNone, "Done", ""),
		u.End(MarkNone, "", ""),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	want := "╭ ck ec2 sync\n│ ✔ Found my-instance\n│\n╰ Done\n╰\n"
	if got := stripCodes(b.String()); got != want {
		t.Errorf("rail =\n%s\nwant\n%s", got, want)
	}
	if !strings.Contains(b.String(), ansiGray+"│") || !strings.Contains(b.String(), ansiGray+"╭") || !strings.Contains(b.String(), ansiGray+"╰") {
		t.Errorf("the rail is not gray: %q", b.String())
	}
}

func TestEachMarkHasItsGlyphAndItsColor(t *testing.T) {
	t.Parallel()
	cases := []struct {
		mark  Mark
		glyph string
		color string
	}{
		{MarkAsk, "◆", ansiCyan},
		{MarkDone, "✔", ansiGreen},
		{MarkWarn, "▲", ansiYellow},
		{MarkFail, "✘", ansiRed},
		{MarkNote, "●", ansiCyan},
	}
	for _, c := range cases {
		t.Run(c.glyph, func(t *testing.T) {
			t.Parallel()
			u, _, _ := styledUI(true, false)
			var b bytes.Buffer
			u.Err = &b
			if err := u.Line(c.mark, "text"); err != nil {
				t.Fatal(err)
			}
			if got := stripCodes(b.String()); got != "│ "+c.glyph+" text\n" {
				t.Errorf("line = %q", got)
			}
			if !strings.Contains(b.String(), c.color+c.glyph) {
				t.Errorf("the mark %s has no color %q in %q", c.glyph, c.color, b.String())
			}
		})
	}
}

func TestNamesInBackticksShowInCyanWithoutTheBackticks(t *testing.T) {
	t.Parallel()
	u, _, _ := styledUI(true, false)
	var b bytes.Buffer
	u.Err = &b
	if err := u.Line(MarkNote, "Run `ck ec2 ssh` next"); err != nil {
		t.Fatal(err)
	}
	if got := stripCodes(b.String()); got != "│ ● Run ck ec2 ssh next\n" {
		t.Errorf("line = %q", got)
	}
	if !strings.Contains(b.String(), ansiCyan+"ck ec2 ssh") {
		t.Errorf("the name is not cyan: %q", b.String())
	}
}

func TestDoneLineShowsTheTimeOfTheStepInDim(t *testing.T) {
	t.Parallel()
	u, _, _ := styledUI(true, false)
	var b bytes.Buffer
	u.Err = &b
	if err := u.Done("Found my-instance", 1250*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if got := stripCodes(b.String()); got != "│ ✔ Found my-instance 1.25s\n" {
		t.Errorf("line = %q", got)
	}
	if !strings.Contains(b.String(), ansiGray+"1.25s") {
		t.Errorf("the time is not dim: %q", b.String())
	}
}

func TestRailCallsWritePlainLinesWithoutColorAndWithJSON(t *testing.T) {
	t.Parallel()
	for name, u := range map[string]*UI{
		"no color": func() *UI { u, _, _ := styledUI(false, false); return u }(),
		"json":     func() *UI { u, _, _ := styledUI(true, true); return u }(),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var b bytes.Buffer
			u.Err = &b
			for _, err := range []error{
				u.Begin("", "ck ec2 sync", ""),
				u.Line(MarkAsk, "Which one?"),
				u.Done("Found `my-instance`", 12300*time.Microsecond),
				u.Line(MarkWarn, "slow"),
				u.Line(MarkFail, "broken"),
				u.Line(MarkNote, "FYI"),
				u.Gap(),
				u.End(MarkNone, "Done", ""),
			} {
				if err != nil {
					t.Fatal(err)
				}
			}
			want := "ask Which one?\nok Found `my-instance` 12.3ms\nwarn slow\nfail broken\nnote FYI\n"
			if b.String() != want {
				t.Errorf("plain =\n%q\nwant\n%q", b.String(), want)
			}
		})
	}
}

func railUI(cols int) *UI {
	u, _, _ := styledUI(true, false)
	u.ErrColor = true
	u.Width = func() int { return cols }
	return u
}

func TestLineWrapsOnWordsAndNeverInsideAName(t *testing.T) {
	t.Parallel()
	u := railUI(40)
	var b bytes.Buffer
	u.Err = &b
	text := "Run `ck ec2 port-forward my-instance` to open the tunnel and then wait for it"
	if err := u.Line(MarkNote, text); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(stripCodes(b.String()), "\n"), "\n")
	if len(lines) < 2 {
		t.Fatalf("the text did not wrap: %q", lines)
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w > 39 {
			t.Errorf("line %d is %d columns, want at most 39: %q", i, w, l)
		}
		if i > 0 && !strings.HasPrefix(l, "│   ") {
			t.Errorf("line %d does not hang off the rail: %q", i, l)
		}
	}
	if !strings.Contains(stripCodes(b.String()), "ck ec2 port-forward my-instance") {
		t.Errorf("the name was broken:\n%s", stripCodes(b.String()))
	}
}

func TestLineKeepsADoubleSpaceBetweenTwoPartsAndDropsItAtAWrap(t *testing.T) {
	t.Parallel()
	u, errOut := openRailUI(100)
	if err := u.Line(MarkDone, "Found my-instance  i-0123456789abcdef0 · us-east-1"); err != nil {
		t.Fatal(err)
	}
	if got := stripCodes(errOut.String()); got != "│ ✔ Found my-instance  i-0123456789abcdef0 · us-east-1\n" {
		t.Errorf("line = %q", got)
	}
	errOut.Reset()
	u.Width = func() int { return 30 }
	if err := u.Line(MarkDone, "Found my-instance  i-0123456789abcdef0 · us-east-1"); err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(strings.TrimSuffix(stripCodes(errOut.String()), "\n"), "\n")[1:] {
		if strings.HasPrefix(l, "│    ") {
			t.Errorf("a wrapped line starts with extra spaces: %q", l)
		}
	}
}
