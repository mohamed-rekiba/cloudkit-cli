package ui

import (
	"bytes"
	"context"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// golden compares got with testdata/name. With the -update flag it writes
// the file instead.
func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.MkdirAll("testdata", 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path) //nolint:gosec // G304: a fixed path in testdata
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s differs. Run go test ./internal/ui -update to see the change.\ngot:\n%q\nwant:\n%q", name, got, want)
	}
}

func styledUI(color, jsonOut bool) (*UI, *bytes.Buffer, *bytes.Buffer) {
	u, out, errOut := newTestUI(jsonOut)
	u.Color = color
	return u, out, errOut
}

var stateTable = Table{
	Header: []string{"NAME", "STATE", "NOTE"},
	Rows: [][]string{
		{"web-1", "running", "front"},
		{"batch", "pending", ""},
		{"database", "stopped", "kept"},
		{"cache", "unknown", "none"},
	},
}

var checkRows = []check{
	{"aws", "ok", "/usr/local/bin/aws"},
	{"ck on PATH", "warn", "two copies"},
	{"gcloud", "fail", "not installed"},
}

type check struct{ name, result, detail string }

func doctorTable() Table {
	t := Table{Header: []string{"CHECK", "RESULT", "DETAIL"}}
	for _, c := range checkRows {
		t.Rows = append(t.Rows, []string{c.name, c.result, c.detail})
	}
	return t
}

func TestGoldenOutput(t *testing.T) {
	t.Parallel()
	for _, mode := range []struct {
		name  string
		color bool
	}{{"plain", false}, {"styled", true}} {
		t.Run(mode.name, func(t *testing.T) {
			t.Parallel()
			u, out, _ := styledUI(mode.color, false)
			if err := u.Print(stateTable, nil); err != nil {
				t.Fatal(err)
			}
			golden(t, "table_"+mode.name+".golden", out.String())

			u, out, _ = styledUI(mode.color, false)
			if err := u.Print(doctorTable(), nil); err != nil {
				t.Fatal(err)
			}
			golden(t, "doctor_"+mode.name+".golden", out.String())
		})
	}
}

func TestStyledColumnsAlignByVisibleWidth(t *testing.T) {
	t.Parallel()
	u, out, _ := styledUI(true, false)
	if err := u.Print(stateTable, nil); err != nil {
		t.Fatal(err)
	}
	plain, pout, _ := styledUI(false, false)
	if err := plain.Print(stateTable, nil); err != nil {
		t.Fatal(err)
	}
	if got := stripCodes(out.String()); got != pout.String() {
		t.Errorf("styled text without codes =\n%s\nwant\n%s", got, pout.String())
	}
}

// stripCodes removes the escape sequences that this package writes: ESC and a
// bracket, up to a letter. It lets a test match the text alone.
func stripCodes(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			i += 2
			for i < len(s) && (s[i] < '@' || s[i] > '~') {
				i++
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func TestNoEscapeCodesInPlainModeAndJSON(t *testing.T) {
	t.Parallel()
	cases := map[string]*UI{}
	plain, _, _ := styledUI(false, false)
	cases["plain"] = plain
	asJSON, _, _ := styledUI(true, true) // -o json turns the color off
	cases["json"] = asJSON

	for name, u := range cases {
		t.Run(name, func(t *testing.T) {
			out := u.Out.(*bytes.Buffer)
			errOut := u.Err.(*bytes.Buffer)
			u.Progress = true
			_ = u.Print(doctorTable(), checkRows2())
			u.Warn("careful")
			u.Error(context.Canceled)
			if strings.Contains(out.String(), "\x1b[") {
				t.Errorf("stdout has escape codes: %q", out.String())
			}
			if strings.Contains(errOut.String(), "\x1b[") {
				t.Errorf("stderr has escape codes: %q", errOut.String())
			}
		})
	}
}

func checkRows2() []row { return []row{{"aws", "ok"}} }

func TestWarnAndErrorStyle(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		color bool
		want  string
	}{
		{"styled", true, "! slow call\n"},
		{"plain", false, "Warning: slow call\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			u, _, errOut := styledUI(tt.color, false)

			u.Warn("slow %s", "call")

			if got := stripCodes(errOut.String()); got != tt.want {
				t.Errorf("warning = %q, want %q", got, tt.want)
			}
			if got := strings.Contains(errOut.String(), "\x1b["); got != tt.color {
				t.Errorf("the warning has codes = %v, want %v", got, tt.color)
			}
		})
	}
}

func TestTableKeepsALongCellAndTrimsTheLineEnds(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", 300)
	u, out, _ := styledUI(false, false)
	tb := Table{Header: []string{"A", "B"}, Rows: [][]string{{"one", long}, {"two", ""}}}
	if err := u.Print(tb, nil); err != nil {
		t.Fatal(err)
	}
	want := "A    B\none  " + long + "\ntwo\n"
	if out.String() != want {
		t.Errorf("table = %q, want %q", out.String(), want)
	}
}
