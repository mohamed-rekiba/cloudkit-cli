package ui

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

type sessionData struct {
	Profile string `json:"profile"`
}

var sessionFields = []Field{
	{"Account", "1111-1111-1111"},
	{"Profile", "my-profile"},
	{"Region", "us-east-1"},
}

var sessionTable = Table{
	Header: []string{"INFO", "VALUE"},
	Rows:   [][]string{{"Account", "1111-1111-1111"}, {"Profile", "my-profile"}, {"Region", "us-east-1"}},
}

func boxLines(s string) []string {
	return strings.Split(strings.TrimSuffix(stripCodes(s), "\n"), "\n")
}

func TestResultBoxIsAtLeast40ColumnsWideAndHasTitleRowsAndBottom(t *testing.T) {
	t.Parallel()
	u, errOut := openRailUI(100)
	if err := u.Begin("aws", "session", ""); err != nil {
		t.Fatal(err)
	}
	errOut.Reset()
	if err := u.Result("Session", sessionFields, sessionTable, sessionData{"my-profile"}); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"│ ✔ Session ───────────────────────────╮",
		"│   Account  1111-1111-1111            │",
		"│   Profile  my-profile                │",
		"│   Region   us-east-1                 │",
		"├──────────────────────────────────────╯",
	}
	got := boxLines(errOut.String())
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("box =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !strings.Contains(errOut.String(), ansiGreen+"✔") || !strings.Contains(errOut.String(), ansiGray+"Account") {
		t.Errorf("the mark is not green or the label is not dim: %q", errOut.String())
	}
}

func TestResultBoxFitsItsLongestRowUpToTheTerminal(t *testing.T) {
	t.Parallel()
	arn := "arn:aws:sts::111111111111:assumed-role/my-role/me"
	fields := []Field{{"Account", "1111-1111-1111"}, {"Identity ARN", arn}}
	for _, c := range []struct{ cols, box int }{
		{120, len("Identity ARN") + 2 + len(arn) + 6}, // wide enough for the ARN on one line
		{60, 55}, // capped: the terminal width minus 1 and the gutter
	} {
		t.Run(strconv.Itoa(c.cols), func(t *testing.T) {
			t.Parallel()
			u, errOut := openRailUI(c.cols)
			if err := u.Begin("aws", "whoami", ""); err != nil {
				t.Fatal(err)
			}
			errOut.Reset()
			if err := u.Result("Identity", fields, Table{}, nil); err != nil {
				t.Fatal(err)
			}
			lines := boxLines(errOut.String())
			for i, l := range lines {
				if w := ansi.StringWidth(l); w != c.box {
					t.Errorf("line %d is %d columns, want %d: %q", i, w, c.box, l)
				}
			}
			text := strings.Join(lines, "")
			if c.cols == 120 && !strings.Contains(strings.Join(lines, "\n"), arn) {
				t.Errorf("the ARN is not on one line:\n%s", strings.Join(lines, "\n"))
			}
			if c.cols == 60 && !strings.Contains(strings.ReplaceAll(strings.ReplaceAll(text, " ", ""), "│", ""), arn) {
				t.Errorf("the wrapped ARN lost text:\n%s", strings.Join(lines, "\n"))
			}
		})
	}
}

func TestResultBoxHasAnEvenFrameAt60And100And120(t *testing.T) {
	t.Parallel()
	long := "Next run `ck ec2 ssh my-instance` and then copy the files that you need from the folder of the host " + strings.Repeat("x", 90)
	for _, cols := range []int{60, 100, 120} {
		t.Run(strconv.Itoa(cols), func(t *testing.T) {
			t.Parallel()
			u, errOut := openRailUI(cols)
			if err := u.Begin("aws", "session", ""); err != nil {
				t.Fatal(err)
			}
			errOut.Reset()
			fields := append([]Field{{"Note", long}, {"A very long label name", "short"}}, sessionFields...)
			if err := u.Result("Session of a very long name that may not fit "+strings.Repeat("y", 70), fields, Table{}, nil); err != nil {
				t.Fatal(err)
			}
			lines := boxLines(errOut.String())
			first := ansi.StringWidth(lines[0])
			if first > cols-1 {
				t.Errorf("the box is %d columns, want at most %d", first, cols-1)
			}
			for i, l := range lines {
				if w := ansi.StringWidth(l); w != first {
					t.Errorf("line %d is %d columns, want %d: %q", i, w, first, l)
				}
			}
			if !strings.HasSuffix(lines[0], "╮") || !strings.HasPrefix(lines[len(lines)-1], "├─") || !strings.HasSuffix(lines[len(lines)-1], "╯") {
				t.Errorf("the box has no top or no bottom: %q", lines)
			}
			if !strings.Contains(strings.Join(lines, "\n"), "ck ec2 ssh my-instance") {
				t.Errorf("the box broke a name:\n%s", strings.Join(lines, "\n"))
			}
		})
	}
}

func TestResultBoxKeepsTheIndentOfARowWithNoLabel(t *testing.T) {
	t.Parallel()
	u, errOut := openRailUI(80)
	if err := u.Begin("aws", "host add", ""); err != nil {
		t.Fatal(err)
	}
	errOut.Reset()
	fields := []Field{{"", "Host my-host"}, {"", "  HostName i-0123456789abcdef0"}}
	if err := u.Result("Host entry ready", fields, Table{}, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stripCodes(errOut.String()), "│     HostName i-0123456789abcdef0 ") {
		t.Errorf("the row lost its indent:\n%s", stripCodes(errOut.String()))
	}
}

func TestResultInATerminalShowsTheBoxOnceAndNothingOnStdout(t *testing.T) {
	t.Parallel()
	u, errOut := openRailUI(100)
	out := u.Out.(interface{ String() string })
	if err := u.Begin("aws", "session", ""); err != nil {
		t.Fatal(err)
	}
	if err := u.Result("Session", sessionFields, sessionTable, sessionData{"my-profile"}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "" {
		t.Errorf("stdout = %q, want nothing", out.String())
	}
	if !strings.Contains(errOut.String(), "Session") {
		t.Errorf("no box on stderr: %q", errOut.String())
	}
}

func TestResultWithStdoutAPipeShowsTheBoxAndTheTableOnStdout(t *testing.T) {
	t.Parallel()
	u, errOut := openRailUI(100)
	u.Color = false // stdout is a pipe, and stderr still has the rail
	out := u.Out.(interface{ String() string })
	if err := u.Begin("aws", "session", ""); err != nil {
		t.Fatal(err)
	}
	if err := u.Result("Session", sessionFields, sessionTable, sessionData{"my-profile"}); err != nil {
		t.Fatal(err)
	}
	want := "INFO     VALUE\nAccount  1111-1111-1111\nProfile  my-profile\nRegion   us-east-1\n"
	if out.String() != want {
		t.Errorf("stdout = %q, want %q", out.String(), want)
	}
	if !strings.Contains(errOut.String(), "✔") {
		t.Errorf("no box on stderr: %q", errOut.String())
	}
}

func TestResultWithNoRailWritesTheTableToStdout(t *testing.T) {
	t.Parallel()
	u, out, errOut := styledUI(false, false)
	if err := u.Result("Session", sessionFields, sessionTable, sessionData{"my-profile"}); err != nil {
		t.Fatal(err)
	}
	want := "INFO     VALUE\nAccount  1111-1111-1111\nProfile  my-profile\nRegion   us-east-1\n"
	if out.String() != want || errOut.Len() != 0 {
		t.Errorf("stdout = %q, stderr = %q", out.String(), errOut.String())
	}
}

func TestResultWithJSONWritesOnlyTheData(t *testing.T) {
	t.Parallel()
	u, out, errOut := styledUI(true, true)
	u.ErrColor = true
	if err := u.Begin("aws", "session", ""); err != nil {
		t.Fatal(err)
	}
	if err := u.Result("Session", sessionFields, sessionTable, sessionData{"my-profile"}); err != nil {
		t.Fatal(err)
	}
	var got sessionData
	if err := json.Unmarshal(out.Bytes(), &got); err != nil || got.Profile != "my-profile" {
		t.Errorf("stdout = %q, err = %v", out.String(), err)
	}
	if errOut.Len() != 0 {
		t.Errorf("stderr = %q, want nothing", errOut.String())
	}
}
