package ui

import (
	"bytes"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// openRailUI builds a UI whose stderr has color, so a rail can open. It writes
// to buffers.
func openRailUI(cols int) (*UI, *bytes.Buffer) {
	u, _, errOut := styledUI(true, false)
	u.ErrColor = true
	u.Width = func() int { return cols }
	return u, errOut
}

// plainRailUI builds a UI with no color on either stream, to test the plain
// forms.
func plainRailUI() (*UI, *bytes.Buffer) {
	u, _, errOut := styledUI(false, false)
	return u, errOut
}

func TestBeginOpensTheRailAndEndClosesIt(t *testing.T) {
	t.Parallel()
	u, errOut := openRailUI(100)
	if u.RailOpen() {
		t.Fatal("the rail is open before Begin")
	}
	if err := u.Begin("aws", "ec2 stop", "my-instance"); err != nil {
		t.Fatal(err)
	}
	if !u.RailOpen() {
		t.Error("Begin did not open the rail")
	}
	if err := u.End(MarkWarn, "2 warnings", "gcloud auth login"); err != nil {
		t.Fatal(err)
	}
	if u.RailOpen() {
		t.Error("End did not close the rail")
	}
	want := "╭  AWS  ec2 stop  my-instance\n╰ ▲ 2 warnings · next: gcloud auth login\n"
	if got := stripCodes(errOut.String()); got != want {
		t.Errorf("rail =\n%q\nwant\n%q", got, want)
	}
}

func TestBeginPaintsTheBadgeAndDimsTheRightText(t *testing.T) {
	t.Parallel()
	u, errOut := openRailUI(100)
	if err := u.Begin("gcp", "ec2 stop", "my-instance"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(errOut.String(), u.Badge("gcp")) {
		t.Errorf("no badge in %q", errOut.String())
	}
	if !strings.Contains(errOut.String(), ansiGray+"my-instance") {
		t.Errorf("the right text is not dim: %q", errOut.String())
	}
}

func TestBeginWithNoCloudAndNoRightWritesTheTitleAlone(t *testing.T) {
	t.Parallel()
	u, errOut := openRailUI(100)
	if err := u.Begin("", "doctor", ""); err != nil {
		t.Fatal(err)
	}
	if got := stripCodes(errOut.String()); got != "╭ doctor\n" {
		t.Errorf("title = %q", got)
	}
}

func TestEndWithNoMarkNoTextAndNoNextIsABareCorner(t *testing.T) {
	t.Parallel()
	u, errOut := openRailUI(100)
	if err := u.Begin("", "doctor", ""); err != nil {
		t.Fatal(err)
	}
	errOut.Reset()
	if err := u.End(MarkNone, "", ""); err != nil {
		t.Fatal(err)
	}
	if got := stripCodes(errOut.String()); got != "╰\n" {
		t.Errorf("end = %q", got)
	}
}

func TestEndShowsTheNextCommandInCyanAndTheLabelInDim(t *testing.T) {
	t.Parallel()
	u, errOut := openRailUI(100)
	if err := u.End(MarkNone, "", "ck aws ec2 ls"); err != nil {
		t.Fatal(err)
	}
	if got := stripCodes(errOut.String()); got != "╰ next: ck aws ec2 ls\n" {
		t.Errorf("end = %q", got)
	}
	if !strings.Contains(errOut.String(), ansiGray+"next:") || !strings.Contains(errOut.String(), ansiCyan+"ck aws ec2 ls") {
		t.Errorf("the colors are wrong: %q", errOut.String())
	}
}

func TestInfoAndWarnDrawOnAnOpenRail(t *testing.T) {
	t.Parallel()
	u, errOut := openRailUI(100)
	if err := u.Begin("", "doctor", ""); err != nil {
		t.Fatal(err)
	}
	errOut.Reset()
	u.Info("Found %s", "my-instance")
	u.Warn("The key has no passphrase")
	want := "│ ● Found my-instance\n│ ▲ The key has no passphrase\n"
	if got := stripCodes(errOut.String()); got != want {
		t.Errorf("lines =\n%q\nwant\n%q", got, want)
	}
}

func TestInfoAndWarnKeepTheirFormWithNoRailOpen(t *testing.T) {
	t.Parallel()
	u, errOut := plainRailUI()
	if err := u.Begin("aws", "ec2 stop", "my-instance"); err != nil {
		t.Fatal(err)
	}
	if u.RailOpen() {
		t.Error("a plain UI opened a rail")
	}
	u.Info("Found %s", "my-instance")
	u.Warn("slow")
	if got, want := errOut.String(), "Found my-instance\nWarning: slow\n"; got != want {
		t.Errorf("plain = %q, want %q", got, want)
	}
	if err := u.End(MarkWarn, "text", "next"); err != nil {
		t.Fatal(err)
	}
	if errOut.String() != "Found my-instance\nWarning: slow\n" {
		t.Errorf("End wrote in the plain form: %q", errOut.String())
	}
}

func TestJSONOpensNoRail(t *testing.T) {
	t.Parallel()
	u, errOut := openRailUI(100)
	u.JSON = true
	if err := u.Begin("aws", "ec2 stop", ""); err != nil {
		t.Fatal(err)
	}
	if u.RailOpen() || errOut.Len() != 0 {
		t.Errorf("JSON drew a rail: open=%v out=%q", u.RailOpen(), errOut.String())
	}
}

func TestRailFollowsStderrColorAndNotStdoutColor(t *testing.T) {
	t.Parallel()
	u, _, errOut := newTestUI(false)
	u.ErrColor = true // stderr is a terminal while stdout is a pipe
	if err := u.Begin("aws", "ec2 ls", ""); err != nil {
		t.Fatal(err)
	}
	if !u.RailOpen() || !strings.Contains(errOut.String(), "\x1b[") {
		t.Errorf("no colored rail with a stderr terminal: %q", errOut.String())
	}
	errOut.Reset()
	u.Info("Found it")
	if got := errOut.String(); !strings.Contains(got, "\x1b[") || stripCodes(got) != "│ ● Found it\n" {
		t.Errorf("the line is not on the colored rail: %q", got)
	}
}

func TestOpenRailLinesFitTheTerminalAt60And100And120(t *testing.T) {
	t.Parallel()
	long := "This is a long note with a name `ck aws ec2 port-forward my-instance` inside it, and it wraps on words so it never runs past the edge"
	for _, cols := range []int{60, 100, 120} {
		t.Run(strconv.Itoa(cols), func(t *testing.T) {
			t.Parallel()
			u, errOut := openRailUI(cols)
			for _, err := range []error{
				u.Begin("aws", "ec2 port-forward", "my-instance 8080:80 and a long tail of facts that is too long to fit"),
				u.Gap(),
			} {
				if err != nil {
					t.Fatal(err)
				}
			}
			u.Info("%s", long)
			u.Warn("%s", long)
			if err := u.End(MarkWarn, long, "ck aws ec2 ls --profile my-profile --region us-east-1 --verbose"); err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSuffix(stripCodes(errOut.String()), "\n"), "\n")
			for i, l := range lines {
				if w := ansi.StringWidth(l); w > cols-1 {
					t.Errorf("line %d is %d columns, want at most %d: %q", i, w, cols-1, l)
				}
			}
			if !strings.HasPrefix(lines[0], "╭") || !strings.HasPrefix(lines[len(lines)-1], "╰") {
				t.Errorf("the rail has no top or no bottom: %q", lines)
			}
		})
	}
}
