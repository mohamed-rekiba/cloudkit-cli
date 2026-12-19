package app

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// railRig makes a UI that writes to buffers. The rail opens only when stderr
// has color, so railColor controls the rail. outColor makes stdout look like a
// terminal.
func railRig(railColor, outColor bool) (*ui.UI, *bytes.Buffer, *bytes.Buffer) {
	var out, errOut bytes.Buffer
	u := &ui.UI{Out: &out, Err: &errOut, In: strings.NewReader(""), ErrColor: railColor, Color: outColor}
	return u, &out, &errOut
}

var rigTable = ui.Table{Header: []string{"NAME"}, Rows: [][]string{{"alpha"}}}

func TestOpenRailAndEndRail(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		railColor bool
		wantOpen  bool
	}{
		{"color on stderr", true, true},
		{"no color on stderr", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			u, _, errOut := railRig(tt.railColor, false)

			OpenRail(u, "AWS", "ec2 ls", "my-host")
			if u.RailOpen() != tt.wantOpen {
				t.Errorf("RailOpen = %v, want %v", u.RailOpen(), tt.wantOpen)
			}
			if err := EndRail(u); err != nil {
				t.Fatal(err)
			}
			if u.RailOpen() {
				t.Error("the rail is still open after EndRail")
			}
			got := ansi.Strip(errOut.String())
			if tt.wantOpen != strings.Contains(got, "╭") || tt.wantOpen != strings.Contains(got, "╰") {
				t.Errorf("stderr = %q", got)
			}
		})
	}
}

func TestWithRailClosesTheRailOnlyOnSuccess(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	tests := []struct {
		name     string
		err      error
		wantOpen bool
	}{
		{"fn worked", nil, false},
		{"fn failed", boom, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			u, _, _ := railRig(true, false)

			err := WithRail(u, "GCP", "mig ls", "", func() error { return tt.err })

			if !errors.Is(err, tt.err) {
				t.Errorf("err = %v, want %v", err, tt.err)
			}
			if u.RailOpen() != tt.wantOpen {
				t.Errorf("RailOpen = %v, want %v", u.RailOpen(), tt.wantOpen)
			}
		})
	}
}

func TestNotePlainOnlyAndRailOnly(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		railColor bool
		call      func(u *ui.UI)
		want      string
	}{
		{"note on a rail", true, func(u *ui.UI) { Note(u, "on the rail", "plain") }, "on the rail"},
		{"note without a rail", false, func(u *ui.UI) { Note(u, "on the rail", "plain") }, "plain\n"},
		{"plain only on a rail", true, func(u *ui.UI) { PlainOnly(u, "plain %s", "text") }, ""},
		{"plain only without a rail", false, func(u *ui.UI) { PlainOnly(u, "plain %s", "text") }, "plain text\n"},
		{"rail only on a rail", true, func(u *ui.UI) { RailOnly(u, "rail %s", "text") }, "rail text"},
		{"rail only without a rail", false, func(u *ui.UI) { RailOnly(u, "rail %s", "text") }, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			u, _, errOut := railRig(tt.railColor, false)
			OpenRail(u, "AWS", "x", "")
			errOut.Reset()

			tt.call(u)

			got := ansi.Strip(errOut.String())
			if tt.want == "" && got != "" || !strings.Contains(got, tt.want) {
				t.Errorf("stderr = %q, want it to hold %q", got, tt.want)
			}
		})
	}
}

func TestEndResultWritesTheDataOnlyWhenNoOneSawIt(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		railColor bool
		outColor  bool
		wantData  bool
	}{
		{"terminal on both", true, true, false},
		{"stdout is a pipe", true, false, true},
		{"no rail, stdout is a terminal", false, true, true},
		{"no rail, stdout is a pipe", false, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			u, out, _ := railRig(tt.railColor, tt.outColor)
			OpenRail(u, "GCP", "mig resize", "")

			if err := EndResult(u, rigTable, []string{"alpha"}); err != nil {
				t.Fatal(err)
			}

			if got := strings.Contains(out.String(), "alpha"); got != tt.wantData {
				t.Errorf("stdout = %q, want data = %v", out.String(), tt.wantData)
			}
			if u.RailOpen() {
				t.Error("the rail is still open")
			}
		})
	}
}

func TestEndList(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		railColor bool
		outColor  bool
		n         int
		wantOut   bool
		wantErr   string
	}{
		{"rows, terminal", true, true, 1, true, ""},
		{"rows, pipe", true, false, 1, true, ""},
		{"rows, no rail", false, false, 1, true, ""},
		{"no row, terminal", true, true, 0, false, "No things in my-place"},
		{"no row, pipe", true, false, 0, true, "No things in my-place"},
		{"no row, no rail", false, false, 0, true, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			u, out, errOut := railRig(tt.railColor, tt.outColor)
			OpenRail(u, "AWS", "ecs clusters", "")

			if err := EndList(u, tt.n, "No things in my-place", rigTable, []string{"alpha"}, "See all with ck x ls"); err != nil {
				t.Fatal(err)
			}

			if got := out.Len() > 0; got != tt.wantOut {
				t.Errorf("stdout = %q, want output = %v", out.String(), tt.wantOut)
			}
			got := ansi.Strip(errOut.String())
			if tt.wantErr != "" && (!strings.Contains(got, tt.wantErr) || !strings.Contains(got, "See all with ck x ls")) {
				t.Errorf("stderr = %q, want the empty line and its note", got)
			}
			if tt.wantErr == "" && strings.Contains(got, "No things") {
				t.Errorf("stderr = %q, want no empty line", got)
			}
		})
	}
}
