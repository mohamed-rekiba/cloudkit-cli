package shellinit

import (
	"os"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// A startup file that is a folder, or a link to a folder, cannot hold a line.
// `ck` must say so and leave the folder as it is.
func TestAStartupFileThatIsAFolder(t *testing.T) {
	t.Parallel()
	shells := []struct {
		name, shell, goos, rel string
	}{
		{"zshrc", Zsh, "linux", ".zshrc"},
		{"bashrc", Bash, "linux", ".bashrc"},
		{"bash_profile on macOS", Bash, "darwin", ".bash_profile"},
		{"PowerShell profile", PowerShell, "linux", ".config/powershell/Microsoft.PowerShell_profile.ps1"},
	}
	kinds := []struct {
		name string
		make func(t *testing.T, w *world, path string)
	}{
		{"a plain folder", func(t *testing.T, _ *world, path string) {
			t.Helper()
			if err := os.MkdirAll(path, 0o750); err != nil {
				t.Fatal(err)
			}
		}},
		{"a link to a folder", func(t *testing.T, w *world, path string) {
			t.Helper()
			dest := w.path("dotfiles", "rc")
			if err := os.MkdirAll(dest, 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(w.path(".config", "powershell"), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(dest, path); err != nil {
				t.Skipf("no symlinks here: %v", err)
			}
		}},
	}
	for _, sh := range shells {
		for _, k := range kinds {
			t.Run(sh.name+" is "+k.name, func(t *testing.T) {
				t.Parallel()
				w := newWorld(t, sh.goos)
				w.env["CK_SHELL"] = sh.shell
				path := w.path(sh.rel)
				if sh.shell == PowerShell {
					w.ps = path
				}
				k.make(t, w, path)
				mode := func() os.FileMode { fi, _ := os.Lstat(path); return fi.Mode().Type() }
				before := mode()

				checkErr := func(op string, err error) {
					t.Helper()
					if err == nil {
						t.Errorf("%s: no error, want one that names the folder", op)
						return
					}
					for _, want := range []string{path, "a folder", "--rc"} {
						if !strings.Contains(err.Error(), want) {
							t.Errorf("%s: error %q lacks %q", op, err, want)
						}
					}
					if ui.HintOf(err) == "" {
						t.Errorf("%s: error %q has no hint", op, err)
					}
				}
				_, err := Detect(t.Context(), w.Env(), sh.shell, "")
				checkErr("Detect", err)
				_, err = Detect(t.Context(), w.Env(), sh.shell, path)
				checkErr("Detect --rc", err)
				_, err = Install(t.Context(), w.Env(), sh.shell, InstallOptions{Version: "1.2.3", ThroughLink: true})
				checkErr("Install", err)
				_, err = FindInstalled(t.Context(), w.Env(), sh.shell, "")
				checkErr("FindInstalled", err)

				if got := mode(); got != before {
					t.Errorf("the type of %s changed from %v to %v", path, before, got)
				}
				entries, _ := os.ReadDir(path)
				if len(entries) != 0 {
					t.Errorf("ck wrote %d entries into the folder %s", len(entries), path)
				}
				fd, err := newFinder(w.Env(), sh.shell)
				if err != nil {
					t.Fatal(err)
				}
				if w.exists(fd.shellFile()) {
					t.Errorf("ck wrote the shell file although the startup file is a folder")
				}

				var line *CheckResult
				rows := Check(t.Context(), w.Env(), "1.2.3", testCompletion)
				for i := range rows {
					if rows[i].Name == "line" {
						line = &rows[i]
					}
				}
				switch {
				case line == nil:
					t.Fatal("no line row")
				case line.Result != ui.ResultFail:
					t.Errorf("line row = %q (%s), want fail", line.Result, line.Detail)
				case !strings.Contains(line.Detail, path) || !strings.Contains(line.Detail, "--rc"):
					t.Errorf("line row detail = %q, want the path and the fix", line.Detail)
				case line.Fix != nil:
					t.Error("line row has a fix, but ck cannot fix a folder")
				}
			})
		}
	}
}
