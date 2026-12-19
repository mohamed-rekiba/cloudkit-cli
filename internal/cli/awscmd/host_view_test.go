package awscmd

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app/apptest"
)

func TestSetupSyncOnTheRailShowsChangesChecksAndTheNextCommand(t *testing.T) {
	t.Parallel()
	for _, cols := range []int{60, 100, 120} {
		t.Run(fmt.Sprintf("%d columns", cols), func(t *testing.T) {
			t.Parallel()
			e := newSetupEnv(t)

			code, out, errOut := runCLI(t, railDeps(e.deps, cols), "aws", "ec2", "host", "add", "i-0123456789abcdef0", "--yes", "--profile", "my-profile", "--region", "us-east-1")

			if code != 0 || out != "" {
				t.Fatalf("code = %d\nstdout: %s\nstderr: %s", code, out, errOut)
			}
			plain := escapeCodes.ReplaceAllString(errOut, "")
			for _, w := range []string{"╭  AWS  ec2 host add  ec2-sync", "│ CHANGES\n", "│ CHECKS\n", "✔ key pair", "✔ host entry", "│     Host ec2-sync", "✔ Include line", "╰ ✔ ready · next: ck aws ec2"} {
				if !strings.Contains(plain, w) {
					t.Errorf("width %d: lacks %q:\n%s", cols, w, plain)
				}
			}
			if strings.Contains(plain, "ec2-sync: ProxyCommand") || strings.Contains(plain, "[dry-run]") || strings.Contains(plain, "✓") {
				t.Errorf("width %d: the host name repeats in a check row, or the old marks show:\n%s", cols, plain)
			}
			// ck never cuts the lines of a host entry, so the width check skips them.
			var kept []string
			for _, l := range strings.Split(plain, "\n") {
				if !strings.Contains(l, "ProxyCommand ck aws") {
					kept = append(kept, l)
				}
			}
			apptest.CheckRailWidth(t, cols, strings.Join(kept, "\n"))
		})
	}
}

func TestSetupSyncDryRunSaysDryRunAndThatNothingChanged(t *testing.T) {
	t.Parallel()
	e := newSetupEnv(t)

	code, _, errOut := runCLI(t, railDeps(e.deps, 100), "aws", "ec2", "host", "add", "--tunnel", "i-0123456789abcdef0", "--dry-run", "--profile", "my-profile", "--region", "us-east-1")

	plain := escapeCodes.ReplaceAllString(errOut, "")
	if code != 0 || !strings.Contains(plain, "ec2-tunnel  dry run") || !strings.HasSuffix(plain, "╰ ✔ dry run: nothing changed, and doctor did not run\n") || strings.Contains(plain, "CHECKS") {
		t.Errorf("code = %d\n%s", code, plain)
	}
	if e.exists(".ssh", "cloudkit", "ec2-tunnel") {
		t.Error("a dry run made a key")
	}
}

func TestSetupRemoveOnTheRailShowsTheChanges(t *testing.T) {
	t.Parallel()
	e := newSetupEnv(t)
	if code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "host", "add", "i-0123456789abcdef0", "--yes"); code != 0 {
		t.Fatal(errOut)
	}

	code, _, errOut := runCLI(t, railDeps(e.deps, 100), "aws", "ec2", "host", "rm", "ec2-sync", "--yes")

	plain := escapeCodes.ReplaceAllString(errOut, "")
	if code != 0 || !strings.Contains(plain, "╭  AWS  ec2 host rm") || !strings.Contains(plain, "│ CHANGES\n") || !strings.HasSuffix(plain, "╰ ✔ removed ec2-sync\n") {
		t.Errorf("code = %d\n%s", code, plain)
	}
}

func TestSetupInColorWithJSONStaysPlain(t *testing.T) {
	t.Parallel()
	e := newSetupEnv(t)

	code, out, errOut := runCLI(t, railDeps(e.deps, 100), "aws", "ec2", "host", "add", "i-0123456789abcdef0", "--yes", "-o", "json")

	if code != 0 || strings.Contains(errOut, "\x1b[") || strings.Contains(errOut, "╭") || strings.Contains(out, "\x1b[") || !strings.HasPrefix(out, "[") {
		t.Errorf("code = %d\nstdout: %q\nstderr: %q", code, out, errOut)
	}
}
