package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app/apptest"
)

func TestHostRmExplainNamesTheChangesAndDeletesNothing(t *testing.T) {
	t.Parallel()
	e := newPickEnv(t, "running", "running")
	file := apptest.HostDirs(t, e.home).HostFile()
	before, err := os.ReadFile(file) //nolint:gosec // G304: a path in the temp HOME
	if err != nil {
		t.Fatal(err)
	}

	// No --yes and no terminal: explaining asks nothing.
	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "host", "rm", "ec2-tunnel", "--explain")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	after, err := os.ReadFile(file) //nolint:gosec // G304: a path in the temp HOME
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Errorf("file =\n%s\nwant it unchanged", after)
	}
	if !strings.Contains(errOut, "Delete the host entry ec2-tunnel") {
		t.Errorf("stderr = %q, want the change", errOut)
	}
}
