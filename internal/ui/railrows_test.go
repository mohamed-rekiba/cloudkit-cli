package ui

import (
	"bytes"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

var railRowsSample = []Row{
	{Badge: "aws", Result: ResultOK, Name: "signed in", Detail: "my-profile · us-east-1"},
	{Badge: "gcp", Result: ResultWarn, Name: "not signed in", Detail: "no account", Hint: "gcloud auth login"},
	{Result: ResultFail, Name: "ssh", Detail: "not installed"},
}

func TestRailRowsPutTheMarkBeforeTheBadge(t *testing.T) {
	t.Parallel()
	u, errOut := openRailUI(100)
	if err := u.Begin("", "doctor", ""); err != nil {
		t.Fatal(err)
	}
	errOut.Reset()
	if err := u.Rows(u.Err, railRowsSample); err != nil {
		t.Fatal(err)
	}
	want := "│ ✔  AWS  signed in      my-profile · us-east-1\n" +
		"│ ▲  GCP  not signed in  no account\n" +
		"│   → gcloud auth login\n" +
		"│ ✘       ssh            not installed\n"
	if got := stripCodes(errOut.String()); got != want {
		t.Errorf("rows =\n%s\nwant\n%s", got, want)
	}
}

func TestRailRowsUseTheRailMarksInColorAndACyanCommandInTheHint(t *testing.T) {
	t.Parallel()
	u, errOut := openRailUI(100)
	if err := u.Begin("", "doctor", ""); err != nil {
		t.Fatal(err)
	}
	errOut.Reset()
	if err := u.Rows(u.Err, railRowsSample); err != nil {
		t.Fatal(err)
	}
	got := errOut.String()
	for _, c := range []string{ansiGreen + "✔", ansiYellow + "▲", ansiRed + "✘", ansiGray + "→", ansiCyan + "gcloud auth login"} {
		if !strings.Contains(got, c) {
			t.Errorf("no %q in %q", c, got)
		}
	}
	for _, old := range []string{"✓", "✗"} {
		if strings.Contains(got, old) {
			t.Errorf("the old mark %s is on the rail: %q", old, got)
		}
	}
}

func TestRailRowsKeepABlockInFullUnderTheirRow(t *testing.T) {
	t.Parallel()
	u, errOut := openRailUI(60)
	if err := u.Begin("", "host add", ""); err != nil {
		t.Fatal(err)
	}
	errOut.Reset()
	block := "Host my-host\n    HostName i-0123456789abcdef0 and a very long tail that is wider than sixty columns of the terminal"
	if err := u.Rows(u.Err, []Row{{Result: ResultOK, Name: "host entry", Block: block}}); err != nil {
		t.Fatal(err)
	}
	got := stripCodes(errOut.String())
	if !strings.Contains(got, "HostName i-0123456789abcdef0 and a very long tail that is wider than sixty columns of the terminal\n") {
		t.Errorf("the block was cut:\n%s", got)
	}
	if !strings.HasPrefix(got, "│ ✔ host entry\n│     Host my-host\n") {
		t.Errorf("the block is not under the row:\n%s", got)
	}
}

func TestRailRowsFitTheTerminalAt60And100And120(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("/long/path ", 20)
	for _, cols := range []int{60, 100, 120} {
		t.Run(strconv.Itoa(cols), func(t *testing.T) {
			t.Parallel()
			u, errOut := openRailUI(cols)
			if err := u.Begin("", "doctor", ""); err != nil {
				t.Fatal(err)
			}
			errOut.Reset()
			rows := append([]Row{{Badge: "aws", Result: ResultWarn, Name: "tool", Detail: long, Hint: "gcloud auth login --no-launch-browser --update-adc " + long}}, railRowsSample...)
			if err := u.Rows(u.Err, rows); err != nil {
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

func TestPlainRowsAreTheOldStepListWithAFixLine(t *testing.T) {
	t.Parallel()
	u, out, _ := styledUI(false, false)
	if err := u.Rows(u.Out, railRowsSample); err != nil {
		t.Fatal(err)
	}
	want := "ok    AWS  signed in      my-profile · us-east-1\n" +
		"warn  GCP  not signed in  no account\n" +
		"                          try: gcloud auth login\n" +
		"fail       ssh            not installed\n"
	if out.String() != want {
		t.Errorf("plain rows =\n%q\nwant\n%q", out.String(), want)
	}
}

func TestPlainRowsUsePlainInPlaceOfDetailAndBlock(t *testing.T) {
	t.Parallel()
	u, out, _ := styledUI(false, false)
	rows := []Row{{Result: ResultOK, Name: "host entry", Detail: "added", Block: "Host my-host", Plain: "added Host my-host", Hint: "ck doctor"}}
	if err := u.Rows(u.Out, rows); err != nil {
		t.Fatal(err)
	}
	if want := "ok  host entry  added Host my-host\n"; out.String() != want {
		t.Errorf("plain rows = %q, want %q", out.String(), want)
	}
}

func TestSectionAndListDrawOnAnOpenRail(t *testing.T) {
	t.Parallel()
	u, errOut := openRailUI(60)
	if err := u.Begin("aws", "ec2 prepare", ""); err != nil {
		t.Fatal(err)
	}
	errOut.Reset()
	if err := u.Section(u.Err, "Plan"); err != nil {
		t.Fatal(err)
	}
	items := []string{"install the agent", "write the file `/etc/ssh/sshd_config.d/60-cloudkit-tunnel.conf` and nothing else, then reload the service"}
	if err := u.List(u.Err, items); err != nil {
		t.Fatal(err)
	}
	got := stripCodes(errOut.String())
	if !strings.HasPrefix(got, "│\n│ Plan\n│   · install the agent\n│   · write the file") {
		t.Errorf("section and list =\n%s", got)
	}
	for i, l := range strings.Split(strings.TrimSuffix(got, "\n"), "\n") {
		if ansi.StringWidth(l) > 59 {
			t.Errorf("line %d is too wide: %q", i, l)
		}
		if i > 3 && !strings.HasPrefix(l, "│     ") {
			t.Errorf("line %d does not hang under its item: %q", i, l)
		}
	}
}

func TestSayHasTheMarkOnlyWithColorOnStderr(t *testing.T) {
	t.Parallel()
	var errOut bytes.Buffer
	u := &UI{Out: &bytes.Buffer{}, Err: &errOut, ErrColor: true}
	_ = u.Say(MarkWarn, "No host entry")
	if got := ansi.Strip(errOut.String()); got != "▲ No host entry\n" {
		t.Errorf("color: %q", got)
	}

	errOut.Reset()
	plain := &UI{Out: &bytes.Buffer{}, Err: &errOut}
	_ = plain.Say(MarkWarn, "No host entry")
	if got := errOut.String(); got != "No host entry\n" {
		t.Errorf("plain: %q", got)
	}
}
