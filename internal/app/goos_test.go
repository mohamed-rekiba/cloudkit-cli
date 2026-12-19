package app

import (
	"path/filepath"
	"runtime"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

func envOf(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

func TestGOOSDefaultsToTheRunningOS(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		goos string
		want string
	}{
		{"empty", "", runtime.GOOS},
		{"set", "windows", "windows"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := New(Deps{Runner: &run.Fake{}, GOOS: tt.goos})
			if got := f.GOOS(); got != tt.want {
				t.Errorf("GOOS() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSSHSetupFollowsDepsGOOS(t *testing.T) {
	t.Parallel()
	f := New(Deps{Runner: &run.Fake{}, GOOS: "windows", Getenv: envOf(map[string]string{"USERPROFILE": `C:\Users\me`, "APPDATA": `C:\Users\me\AppData\Roaming`})})

	setup, err := f.SSH.Setup(true)
	if err != nil {
		t.Fatal(err)
	}

	if !setup.Dirs.Windows || setup.Dirs.Config != `C:\Users\me\AppData\Roaming` {
		t.Errorf("Dirs = %+v, want the Windows form with APPDATA", setup.Dirs)
	}
}

func TestSessionsFollowDepsGOOS(t *testing.T) {
	t.Parallel()
	f := New(Deps{Runner: &run.Fake{}, GOOS: "windows", Getenv: envOf(map[string]string{"LOCALAPPDATA": `C:\Users\me\AppData\Local`, "XDG_STATE_HOME": "/ignored"})})

	dir, err := f.Sessions.Store().Dir()
	if err != nil {
		t.Fatal(err)
	}

	if want := filepath.Join(`C:\Users\me\AppData\Local`, "cloudkit", "state", "sessions"); dir != want {
		t.Errorf("Dir() = %q, want %q", dir, want)
	}
}
