package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/session"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/shellinit"
)

func TestExportUIWritesToStderrWithTheColorOfStderr(t *testing.T) {
	t.Parallel()
	var out, errOut bytes.Buffer
	f := New(Deps{Runner: &run.Fake{}, Stdout: &out, Stderr: &errOut, Color: false, ErrColor: true, Progress: true})

	u := f.ExportUI()
	if u.Out != &errOut || u.Err != &errOut {
		t.Fatal("ExportUI does not write every message to stderr")
	}
	if !u.Color {
		t.Fatal("ExportUI has no color, but stderr is a terminal")
	}
}

func TestScreenUIPicksThePrinterByTheExportFlag(t *testing.T) {
	t.Parallel()
	var out, errOut bytes.Buffer
	f := New(Deps{Runner: &run.Fake{}, Stdout: &out, Stderr: &errOut})
	f.UI() // Build the printer now: the parallel cases below only read it.

	for _, tc := range []struct {
		name     string
		export   bool
		wantOut  *bytes.Buffer
		sameAsUI bool
	}{
		{"without --export it prints to stdout", false, &out, true},
		{"with --export it prints to stderr", true, &errOut, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			u := f.ScreenUI(tc.export)
			if u.Out != tc.wantOut {
				t.Errorf("ScreenUI(%v) prints to the wrong stream", tc.export)
			}
			if (u == f.UI()) != tc.sameAsUI {
				t.Errorf("ScreenUI(%v) is the UI of the run: %v, want %v", tc.export, u == f.UI(), tc.sameAsUI)
			}
		})
	}
}

func TestExportUIAndTheUIShareTheRailOfTheRunOfTheRun(t *testing.T) {
	t.Parallel()
	var out, errOut bytes.Buffer
	f := New(Deps{Runner: &run.Fake{}, Stdout: &out, Stderr: &errOut, ErrColor: true, Progress: true})

	if err := f.ExportUI().Begin("AWS", "session", ""); err != nil {
		t.Fatal(err)
	}
	if !f.UI().RailOpen() {
		t.Error("the rail that ExportUI opened is not open for the UI of the run")
	}
	if err := f.UI().End(0, "", ""); err != nil {
		t.Fatal(err)
	}
	if f.ExportUI().RailOpen() {
		t.Error("a copy still has the rail open after the UI of the run closed it")
	}
}

func sessionFactory(t *testing.T, env map[string]string) (f *Factory, stdout *bytes.Buffer, pendingDir string) {
	t.Helper()
	home := t.TempDir()
	all := map[string]string{"HOME": home}
	for k, v := range env {
		all[k] = v
	}
	stdout = &bytes.Buffer{}
	f = New(Deps{Runner: &run.Fake{}, Stdout: stdout, Stderr: &bytes.Buffer{}, Getenv: func(k string) string { return all[k] }})
	// Ask the store: the folder differs by OS (%LOCALAPPDATA% on Windows).
	dir, err := f.Sessions.Store().Dir()
	if err != nil {
		t.Fatal(err)
	}
	return f, stdout, dir
}

var testVars = []shellinit.Var{{Name: "AWS_PROFILE", Value: "my-profile"}}

// finishCase describes one call of FinishSession or FinishLogout and what the
// call must leave behind.
type finishCase struct {
	name       string
	env        map[string]string
	export     bool
	wantStdout string
	// wantStderr holds the texts that stderr must contain.
	wantStderr []string
	// wantFile is a file that must exist in the session folder. With "", the
	// folder itself must not exist.
	wantFile string
}

func (tt finishCase) check(t *testing.T, stdout, stderr *bytes.Buffer, dir string) {
	t.Helper()
	if stdout.String() != tt.wantStdout {
		t.Errorf("stdout = %q, want %q", stdout.String(), tt.wantStdout)
	}
	for _, want := range tt.wantStderr {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("stderr = %q, want %q in it", stderr.String(), want)
		}
	}
	if tt.wantFile == "" {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("a session folder exists: %v", err)
		}
		return
	}
	if _, err := os.Stat(filepath.Join(dir, tt.wantFile)); err != nil {
		t.Errorf("no %s: %v", tt.wantFile, err)
	}
}

func TestFinishSession(t *testing.T) {
	t.Parallel()
	tests := []finishCase{
		{
			name: "with --export it prints the code and writes no file", env: map[string]string{"CK_SHELL_PID": "5", "CK_SHELL": "zsh"},
			export: true, wantStdout: "export AWS_PROFILE='my-profile'\n",
		},
		{
			name: "in a tracked shell it writes the pending file and prints no code", env: map[string]string{"CK_SHELL_PID": "5", "CK_SHELL": "zsh"},
			wantFile: "5.pending.zsh",
		},
		{
			name:       "with no shell PID it says the shell is unchanged",
			wantStderr: []string{"The shell is unchanged", ShellInstallHint},
		},
		{
			name: "in a shell with no prompt hook it says to install again", env: map[string]string{"CK_SHELL": "zsh"},
			wantStderr: []string{"without its prompt hook", ShellInstallHint},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f, stdout, dir := sessionFactory(t, tt.env)
			var errOut bytes.Buffer
			f.Deps.Stderr = &errOut

			err := f.Sessions.Finish(t.Context(), f.UI(), tt.export, session.Session{Cloud: session.AWS, Name: "my-profile"}, testVars)

			if err != nil {
				t.Fatal(err)
			}
			tt.check(t, stdout, &errOut, dir)
		})
	}
}

func TestFinishLogout(t *testing.T) {
	t.Parallel()
	tests := []struct {
		finishCase
		wantChanged bool
	}{
		{
			finishCase: finishCase{
				name:   "with --export it prints the code and writes no file",
				env:    map[string]string{"CK_SHELL_PID": "5", "CK_SHELL": "bash"},
				export: true, wantStdout: "unset AWS_PROFILE\n",
			},
			wantChanged: true,
		},
		{
			finishCase: finishCase{
				name: "in a tracked shell it clears the session", env: map[string]string{"CK_SHELL_PID": "5", "CK_SHELL": "bash"},
				wantFile: "5.pending.bash",
			},
			wantChanged: true,
		},
		{
			finishCase: finishCase{
				name:       "with no shell PID it writes nothing and says the shell is unchanged",
				wantStderr: []string{"The shell is unchanged", ShellInstallHint},
			},
		},
		{
			finishCase: finishCase{
				name: "in a shell with no prompt hook it says to install again", env: map[string]string{"CK_SHELL": "bash"},
				wantStderr: []string{"without its prompt hook", ShellInstallHint},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f, stdout, dir := sessionFactory(t, tt.env)
			var errOut bytes.Buffer
			f.Deps.Stderr = &errOut

			changed, err := f.Sessions.FinishLogout(t.Context(), f.UI(), session.AWS, tt.export, []shellinit.Var{{Name: "AWS_PROFILE"}})

			if err != nil {
				t.Fatal(err)
			}
			if changed != tt.wantChanged {
				t.Errorf("changed = %v, want %v", changed, tt.wantChanged)
			}
			tt.check(t, stdout, &errOut, dir)
		})
	}
}

func TestFinishLogoutInATrackedShellRemovesTheSessionAndQueuesTheClearingCode(t *testing.T) {
	t.Parallel()
	f, _, dir := sessionFactory(t, map[string]string{"CK_SHELL_PID": "5", "CK_SHELL": "bash"})
	if _, err := f.Sessions.Store().Save(t.Context(), session.Session{Cloud: session.AWS, Name: "my-profile"}, testVars); err != nil {
		t.Fatal(err)
	}

	if _, err := f.Sessions.FinishLogout(t.Context(), f.UI(), session.AWS, false, []shellinit.Var{{Name: "AWS_PROFILE"}}); err != nil {
		t.Fatal(err)
	}

	got, _ := f.Sessions.Store().Load(t.Context(), session.AWS)
	if got.Name != "" {
		t.Errorf("session after logout = %+v", got)
	}
	code, err := os.ReadFile(filepath.Join(dir, "5.pending.bash")) //nolint:gosec // G304: the path is in a temp folder of the test
	if err != nil || !strings.HasSuffix(string(code), "unset AWS_PROFILE\n") {
		t.Errorf("pending file = %q, %v", code, err)
	}
}
