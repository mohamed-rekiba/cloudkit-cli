package gcpcmd

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/session"
)

// inTerminal makes the world a shell that loaded the prompt hook, with a
// temp state folder. It returns the folder of the session files.
func (w *gcpWorld) inTerminal(pid string) string {
	w.t.Helper()
	home := w.t.TempDir()
	env := map[string]string{"HOME": home, "CK_SHELL_PID": pid, "CK_SHELL": "zsh"}
	w.deps.Getenv = func(k string) string { return env[k] }
	// Ask the session store for the folder, as the product does. It differs
	// by OS.
	dir, err := session.New(session.Env{GOOS: runtime.GOOS, Getenv: w.deps.Getenv}).Dir()
	if err != nil {
		w.t.Fatal(err)
	}
	return dir
}

func readFileOf(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // G304: the path is inside a temp folder of the test
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestGCPSessionInATerminalWithTheHookWritesThePendingFileAndShowsTheTable(t *testing.T) {
	t.Parallel()
	w := newGCPWorld(t, gcpConfig("dev", true, "me@example.com", "my-project", "", ""))
	dir := w.inTerminal("4242")

	code, out, errOut := w.run("gcp", "session")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if tableValue(out, "Account") != "me@example.com" {
		t.Errorf("the table is not on stdout:\n%s", out)
	}
	if strings.Contains(out, "export ") || strings.Contains(errOut, "The shell is unchanged") {
		t.Errorf("stdout = %q, stderr = %q; want no shell code and no hint", out, errOut)
	}
	want := "export CLOUDSDK_ACTIVE_CONFIG_NAME='dev'\n" +
		"export GCLOUD_ACTIVE_CONFIG='dev'\n" +
		"export GCLOUD_ACCOUNT='me@example.com'\n" +
		"export GCLOUD_PROJECT='my-project'\n"
	if got := readFileOf(t, filepath.Join(dir, "4242.pending.zsh")); got != want {
		t.Errorf("pending file =\n%s\nwant\n%s", got, want)
	}
	got, err := app.New(w.deps).Sessions.Store().Load(t.Context(), session.GCP)
	if err != nil {
		t.Fatal(err)
	}
	if wantSession := (session.Session{Cloud: session.GCP, Name: "dev", Account: "me@example.com", Project: "my-project"}); got != wantSession {
		t.Errorf("session = %+v, want %+v", got, wantSession)
	}
}

func TestGCPSwitchAndLogoutInATerminalWithTheHook(t *testing.T) {
	t.Parallel()
	w := newGCPWorld(t, gcpConfig("dev", true, "me@example.com", "my-project", "", ""))
	dir := w.inTerminal("4242")
	if code, _, errOut := w.run("gcp", "switch", "dev"); code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}

	code, out, errOut := w.run("gcp", "logout")

	if code != 0 || out != "" {
		t.Fatalf("code = %d, stdout = %q\n%s", code, out, errOut)
	}
	if !strings.Contains(errOut, "Logged out. The gcloud variables are cleared.") {
		t.Errorf("stderr = %q", errOut)
	}
	if got := readFileOf(t, filepath.Join(dir, "4242.pending.zsh")); !strings.HasSuffix(got, "unset GCLOUD_PROJECT\n") {
		t.Errorf("pending file lacks the unset lines:\n%s", got)
	}
	if got, _ := app.New(w.deps).Sessions.Store().Load(t.Context(), session.GCP); got.Name != "" {
		t.Errorf("session after logout = %+v", got)
	}
}

// TestGCPSessionCommandsInAShellWithNoHookWriteNothing is ADR 0008: with no
// prompt hook, session, switch, and logout save no file, say that the shell is
// unchanged, give the hint, and exit 0.
func TestGCPSessionCommandsInAShellWithNoHookWriteNothing(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"gcp", "session"}, {"gcp", "switch"}, {"gcp", "logout"}} {
		t.Run(args[1], func(t *testing.T) {
			t.Parallel()
			w := newGCPWorld(t, gcpConfig("dev", true, "me@example.com", "my-project", "", ""))
			home := t.TempDir()
			env := map[string]string{"HOME": home}
			w.deps.Getenv = func(k string) string { return env[k] }

			code, _, errOut := w.run(args...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			if !strings.Contains(errOut, "The shell is unchanged") || !strings.Contains(errOut, app.ShellInstallHint) {
				t.Errorf("stderr = %q, want the note that the shell is unchanged and the hint", errOut)
			}
			if strings.Contains(errOut, "cleared") {
				t.Errorf("stderr = %q, want no claim that the variables are cleared", errOut)
			}
			var files []string
			_ = filepath.WalkDir(home, func(p string, d os.DirEntry, _ error) error {
				if d != nil && !d.IsDir() {
					files = append(files, p)
				}
				return nil
			})
			if len(files) != 0 {
				t.Errorf("files written = %v, want none", files)
			}
		})
	}
}
