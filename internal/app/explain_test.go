package app

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

// explainRig builds a Factory with a fake runner and buffers. railColor opens
// the rail on stderr, and outColor makes stdout look like a terminal.
func explainRig(explain, railColor, outColor bool) (*Factory, *run.Fake, *bytes.Buffer, *bytes.Buffer) {
	var out, errOut bytes.Buffer
	r := &run.Fake{}
	f := New(Deps{Stdout: &out, Stderr: &errOut, Stdin: strings.NewReader(""), Runner: r, ErrColor: railColor, Color: outColor})
	f.G.Explain = explain
	return f, r, &out, &errOut
}

var loginCmd = run.Cmd{Name: "aws", Args: []string{"sso", "login", "--profile", "my profile"}, Env: []string{"AWS_SECRET_ACCESS_KEY=secret"}}

func TestActRunsTheCommandWithoutExplain(t *testing.T) {
	t.Parallel()
	f, r, out, _ := explainRig(false, false, false)

	if err := Act(context.Background(), f, f.UI(), loginCmd); err != nil {
		t.Fatal(err)
	}
	if got := r.Names(); len(got) != 1 || got[0] != "aws" {
		t.Errorf("calls = %v, want one aws call", got)
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q, want nothing", out.String())
	}
}

func TestActWithExplainPrintsTheCommandAndStartsNothing(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		outColor bool
		want     string
	}{
		{"a pipe gets one line", false, "aws sso login --profile 'my profile'\n"},
		{"a terminal gets a line for each flag", true, "aws sso login \\\n  --profile 'my profile'\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f, r, out, errOut := explainRig(true, false, tt.outColor)

			if err := Act(context.Background(), f, f.UI(), loginCmd); err != nil {
				t.Fatal(err)
			}
			if len(r.Calls()) != 0 {
				t.Errorf("calls = %v, want none", r.Names())
			}
			if out.String() != tt.want {
				t.Errorf("stdout =\n%q\nwant\n%q", out.String(), tt.want)
			}
			if strings.Contains(out.String()+errOut.String(), "secret") {
				t.Errorf("the environment of the command leaked:\n%s%s", out, errOut)
			}
		})
	}
}

func TestExplainWritesTheNotesOnTheRailAndClosesIt(t *testing.T) {
	t.Parallel()
	f, _, out, errOut := explainRig(true, true, false)
	u := f.UI()
	OpenRail(u, "AWS", "ec2 stop", "web-1")

	err := Explain(u, Step{Note: "would stop web-1 (i-0123456789abcdef0) with ec2 StopInstances"})

	if err != nil {
		t.Fatal(err)
	}
	plain := ansi.Strip(errOut.String())
	for _, want := range []string{"● would stop web-1 (i-0123456789abcdef0) with ec2 StopInstances", "╰ ■ explained · nothing ran"} {
		if !strings.Contains(plain, want) {
			t.Errorf("stderr has no %q:\n%s", want, plain)
		}
	}
	if u.RailOpen() {
		t.Error("the rail is still open")
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q, want nothing: a note is not a command", out.String())
	}
}

func TestExplainWithoutARailWritesTheNotesAsPlainLines(t *testing.T) {
	t.Parallel()
	f, _, out, errOut := explainRig(true, false, false)

	err := Explain(f.UI(), Step{Note: "calls ec2 DescribeInstances through the AWS SDK"}, CmdStep(run.Cmd{Name: "gcloud", Args: []string{"auth", "login"}}))

	if err != nil {
		t.Fatal(err)
	}
	if errOut.String() != "calls ec2 DescribeInstances through the AWS SDK\n" {
		t.Errorf("stderr = %q", errOut.String())
	}
	if out.String() != "gcloud auth login\n" {
		t.Errorf("stdout = %q", out.String())
	}
}

func TestExplainWithJSONWritesOnlyTheStepsToStdout(t *testing.T) {
	t.Parallel()
	f, _, out, errOut := explainRig(true, true, true)
	f.G.Output = FormatJSON
	u := f.UI()
	OpenRail(u, "AWS", "ec2 ssh", "web-1")

	err := Explain(u, Step{Note: "a note"}, CmdStep(loginCmd))

	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Steps []Step `json:"steps"`
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	want := []Step{{Note: "a note"}, {Tool: "aws", Args: []string{"sso", "login", "--profile", "my profile"}}}
	if len(got.Steps) != 2 || got.Steps[0].Note != want[0].Note || got.Steps[1].Tool != "aws" || strings.Join(got.Steps[1].Args, " ") != strings.Join(want[1].Args, " ") {
		t.Errorf("steps = %+v, want %+v", got.Steps, want)
	}
	if errOut.Len() != 0 {
		t.Errorf("stderr = %q, want nothing with -o json", errOut.String())
	}
}
