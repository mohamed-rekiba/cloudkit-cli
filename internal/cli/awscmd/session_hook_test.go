package awscmd

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/session"
)

// inTerminal makes the world a shell that loaded the prompt hook, with a temp
// state folder. It returns the folder that holds the session files.
func (w *world) inTerminal(pid string) string {
	w.t.Helper()
	home := w.t.TempDir()
	w.env["HOME"], w.env["CK_SHELL_PID"], w.env["CK_SHELL"] = home, pid, "zsh"
	return w.sessionDir()
}

// sessionDir asks the session store for the folder of the session files, as
// the product does. The folder differs by OS.
func (w *world) sessionDir() string {
	w.t.Helper()
	dir, err := session.New(session.Env{GOOS: runtime.GOOS, Getenv: func(k string) string { return w.env[k] }}).Dir()
	if err != nil {
		w.t.Fatal(err)
	}
	return dir
}

func readFileOf(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // G304: the path is in a temp folder of the test
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSessionInATerminalWithTheHookWritesThePendingFileAndShowsTheTable(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)
	dir := w.inTerminal("4242")

	code, out, errOut := w.run("aws", "session")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if tableValue(out, "Profile") != "dev-sso" {
		t.Errorf("the table is not on stdout:\n%s", out)
	}
	if strings.Contains(out, "export ") || strings.Contains(errOut, "The shell is unchanged") {
		t.Errorf("stdout = %q, stderr = %q; want no shell code and no hint", out, errOut)
	}
	want := "export AWS_PROFILE='dev-sso'\n" +
		"export AWS_DEFAULT_PROFILE='dev-sso'\n" +
		"export AWS_REGION='us-east-1'\n" +
		"export AWS_DEFAULT_REGION='us-east-1'\n" +
		"export AWS_ACCOUNT_ID='111111111111'\n"
	if got := readFileOf(t, filepath.Join(dir, "4242.pending.zsh")); got != want {
		t.Errorf("pending file =\n%s\nwant\n%s", got, want)
	}
}

func TestSessionSavesTheSessionOfTheTerminal(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)
	w.inTerminal("4242")

	if code, _, errOut := w.run("aws", "session"); code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}

	f := app.New(w.deps.Deps)
	got, err := f.Sessions.Store().Load(t.Context(), session.AWS)
	if err != nil {
		t.Fatal(err)
	}
	want := session.Session{Cloud: session.AWS, Name: "dev-sso", Region: "us-east-1", Account: "111111111111"}
	if got != want {
		t.Errorf("session = %+v, want %+v", got, want)
	}
}

func TestTwoTerminalsKeepTwoAWSSessions(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO, cfgKeys)
	dir := w.inTerminal("100")
	if code, _, errOut := w.run("aws", "session", "dev-sso"); code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	w.env["CK_SHELL_PID"] = "200"
	if code, _, errOut := w.run("aws", "switch", "static-keys"); code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}

	first := readFileOf(t, filepath.Join(dir, "100.pending.zsh"))
	second := readFileOf(t, filepath.Join(dir, "200.pending.zsh"))

	if !strings.Contains(first, "AWS_PROFILE='dev-sso'") || !strings.Contains(second, "AWS_PROFILE='static-keys'") {
		t.Errorf("terminal 100:\n%s\nterminal 200:\n%s", first, second)
	}
}

func TestExportInATerminalWithTheHookWritesNoFile(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)
	dir := w.inTerminal("4242")

	code, out, errOut := w.run("aws", "session", "--export")

	if code != 0 || !strings.HasPrefix(out, "export AWS_PROFILE='dev-sso'\n") {
		t.Fatalf("code = %d, stdout = %q\n%s", code, out, errOut)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("--export wrote a session folder: %v", err)
	}
}

func TestLogoutInATerminalWithTheHookClearsTheSession(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)
	dir := w.inTerminal("4242")
	if code, _, errOut := w.run("aws", "session"); code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}

	code, out, errOut := w.run("aws", "logout")

	if code != 0 || out != "" {
		t.Fatalf("code = %d, stdout = %q\n%s", code, out, errOut)
	}
	if !strings.Contains(errOut, "Logged out. The AWS variables are cleared.") {
		t.Errorf("stderr = %q", errOut)
	}
	if got := readFileOf(t, filepath.Join(dir, "4242.pending.zsh")); !strings.HasSuffix(got, "unset AWS_ACCOUNT_ID\n") {
		t.Errorf("pending file lacks the unset lines:\n%s", got)
	}
	if got, _ := app.New(w.deps.Deps).Sessions.Store().Load(t.Context(), session.AWS); got.Name != "" {
		t.Errorf("session after logout = %+v", got)
	}
}

func TestRegionInATerminalWithTheHookKeepsTheProfile(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)
	dir := w.inTerminal("4242")
	if code, _, errOut := w.run("aws", "session"); code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}

	code, out, errOut := w.run("aws", "region", "eu-west-1")

	if code != 0 || out != "" {
		t.Fatalf("code = %d, stdout = %q\n%s", code, out, errOut)
	}
	if !strings.Contains(errOut, "The region is now eu-west-1.") {
		t.Errorf("stderr = %q", errOut)
	}
	if got := readFileOf(t, filepath.Join(dir, "4242.pending.zsh")); !strings.HasSuffix(got, "export AWS_REGION='eu-west-1'\nexport AWS_DEFAULT_REGION='eu-west-1'\n") {
		t.Errorf("pending file:\n%s", got)
	}
	got, _ := app.New(w.deps.Deps).Sessions.Store().Load(t.Context(), session.AWS)
	want := session.Session{Cloud: session.AWS, Name: "dev-sso", Region: "eu-west-1", Account: "111111111111"}
	if got != want {
		t.Errorf("session = %+v, want %+v", got, want)
	}
}

func TestSessionWithNoShellPIDWritesNoFileAndSaysTheShellIsUnchanged(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)
	home := t.TempDir()
	w.env["HOME"], w.env["CK_SHELL"] = home, "zsh"

	code, _, errOut := w.run("aws", "session")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if !strings.Contains(errOut, "The shell is unchanged") {
		t.Errorf("stderr = %q, want the note", errOut)
	}
	if _, err := os.Stat(w.sessionDir()); !os.IsNotExist(err) {
		t.Errorf("a run with no CK_SHELL_PID wrote a state folder: %v", err)
	}
}
