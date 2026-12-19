package ui

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

type row struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

func newTestUI(jsonOut bool) (*UI, *bytes.Buffer, *bytes.Buffer) {
	var out, errOut bytes.Buffer
	return &UI{Out: &out, Err: &errOut, In: strings.NewReader(""), JSON: jsonOut}, &out, &errOut
}

func TestPrintWritesAnAlignedTable(t *testing.T) {
	t.Parallel()
	u, out, _ := newTestUI(false)

	err := u.Print(Table{
		Header: []string{"NAME", "STATE"},
		Rows:   [][]string{{"web-1", "running"}, {"database", "stopped"}},
	}, nil)

	if err != nil {
		t.Fatal(err)
	}
	want := "NAME      STATE\nweb-1     running\ndatabase  stopped\n"
	if out.String() != want {
		t.Errorf("table =\n%s\nwant\n%s", out.String(), want)
	}
}

func TestPrintJSONWritesOnlyJSONToStdoutAlsoWithWarnings(t *testing.T) {
	t.Parallel()
	u, out, errOut := newTestUI(true)

	u.Warn("the credentials expire in %d minutes", 9)
	u.Info("looking up instances")
	err := u.Print(Table{Header: []string{"NAME"}, Rows: [][]string{{"web-1"}}}, []row{{"web-1", "running"}})

	if err != nil {
		t.Fatal(err)
	}
	var got []row
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out.String())
	}
	if len(got) != 1 || got[0].Name != "web-1" {
		t.Errorf("JSON = %+v", got)
	}
	if !strings.Contains(errOut.String(), "expire in 9 minutes") || !strings.Contains(errOut.String(), "looking up instances") {
		t.Errorf("stderr = %q, want the warning and the progress line", errOut.String())
	}
}

func TestPrintJSONOfAnEmptyListIsAnEmptyArray(t *testing.T) {
	t.Parallel()
	u, out, _ := newTestUI(true)

	if err := u.Print(Table{}, []row(nil)); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out.String()) != "[]" {
		t.Errorf("stdout = %q, want []", out.String())
	}
}

func TestChooseRowWithNoRowsFails(t *testing.T) {
	t.Parallel()
	u, _, _ := newTestUI(false)
	u.Terminal = true

	if _, err := u.ChooseRow(context.Background(), Choices{Title: "Pick a cluster", Current: -1}); err == nil {
		t.Error("ChooseRow returned no error for an empty list")
	}
}

func TestConfirm(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		yes     bool
		wantErr string
	}{
		{"--yes skips the question", true, ""},
		{"no terminal and no --yes fails", false, "--yes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			u, _, _ := newTestUI(false)

			err := u.Confirm(context.Background(), "Stop web-1?", tt.yes)

			if tt.wantErr == "" && err != nil {
				t.Errorf("Confirm = %v, want nil", err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Errorf("Confirm = %v, want an error that names %s", err, tt.wantErr)
			}
		})
	}
}

func TestAsk(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		yes     bool
		want    bool
		wantErr string
	}{
		{"--yes answers yes", true, true, ""},
		{"no terminal and no --yes fails, and names --yes", false, false, "--yes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			u, _, _ := newTestUI(false)

			got, err := u.Ask(context.Background(), "Add the line?", tt.yes)

			if got != tt.want {
				t.Errorf("Ask = %v, want %v", got, tt.want)
			}
			if tt.wantErr == "" && err != nil {
				t.Errorf("Ask error = %v, want nil", err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Errorf("Ask error = %v, want one that names %s", err, tt.wantErr)
			}
		})
	}
}

func TestWarnHasColourOnlyWhenColourIsOn(t *testing.T) {
	t.Parallel()
	u, _, errOut := newTestUI(false)
	u.Warn("plain")
	if strings.Contains(errOut.String(), "\x1b[") {
		t.Errorf("stderr = %q, want no colour codes", errOut.String())
	}

	u.Color = true
	errOut.Reset()
	u.Warn("coloured")
	if !strings.Contains(errOut.String(), "\x1b[") {
		t.Errorf("stderr = %q, want colour codes", errOut.String())
	}
}

func TestIsTerminal(t *testing.T) {
	t.Parallel()
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = null.Close() })
	file, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })

	tests := []struct {
		name string
		in   any
	}{
		{"null device", null},
		{"plain file or folder", file},
		{"not a file", strings.NewReader("")},
		{"nil", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if IsTerminal(tt.in) {
				t.Errorf("IsTerminal(%s) = true, want false", tt.name)
			}
		})
	}
}
