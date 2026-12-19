package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

// When a tool fails, it has already printed its error. ck must exit with the code
// of the tool and print nothing more, as exec does.
func TestPassThroughAddsNoErrorLineWhenTheToolFails(t *testing.T) {
	t.Parallel()
	failing := &run.Fake{Handle: func(_ context.Context, c run.Cmd) run.Result {
		return run.Result{Stderr: c.Name + ": the tool's own error\n", Code: 3}
	}}
	tests := []struct {
		name string
		args []string
	}{
		{"ck aws", []string{"aws", "s3", "ls"}},
		{"ck gcp", []string{"gcp", "projects", "list"}},
		{"ck aws exec", []string{"aws", "exec", "--", "terraform", "plan"}},
		{"ck gcp exec", []string{"gcp", "exec", "--", "terraform", "plan"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var out, errOut bytes.Buffer
			code := Execute(t.Context(), Deps{Deps: app.Deps{
				Runner: failing, Stdout: &out, Stderr: &errOut,
				Getenv: func(k string) string { return map[string]string{"XDG_STATE_HOME": t.TempDir()}[k] },
			}}, tt.args)

			if code != 3 {
				t.Errorf("code = %d, want 3, the code of the tool", code)
			}
			if got := errOut.String(); strings.Contains(got, "exited with code") || strings.Contains(got, "✗") {
				t.Errorf("stderr = %q, want only the output of the tool", got)
			}
			if !strings.Contains(errOut.String(), "the tool's own error") {
				t.Errorf("stderr = %q, want the error of the tool", errOut.String())
			}
		})
	}
}

// The same check with a real process: a script prints one line on stderr and
// exits with 3. It stands in for a cloud tool.
func TestPassThroughOfARealProgramPrintsTheLineOfTheProgramOnce(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the script needs sh, which Windows does not have")
	}
	script := filepath.Join(t.TempDir(), "failing-tool")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho 'the tool: bad input' >&2\nexit 3\n"), 0o700); err != nil { //nolint:gosec // G306: the script must run
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := Execute(t.Context(), Deps{Deps: app.Deps{
		Runner: &run.Exec{}, Stdout: &out, Stderr: &errOut,
		Getenv: func(k string) string { return map[string]string{"XDG_STATE_HOME": t.TempDir()}[k] },
	}}, []string{"aws", "exec", "--", script})

	if code != 3 || errOut.String() != "the tool: bad input\n" {
		t.Errorf("code = %d, stderr = %q; want 3 and the one line of the tool", code, errOut.String())
	}
}
