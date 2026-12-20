package shellinit

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// world is a fake home folder with a fake environment, so no test here reads
// or writes the real startup files of the user.
type world struct {
	t    *testing.T
	home string
	env  map[string]string
	goos string
	ps   string // the answer of pwsh for $PROFILE. Empty makes the call fail.
}

func newWorld(t *testing.T, goos string) *world {
	t.Helper()
	home := t.TempDir()
	w := &world{t: t, home: home, goos: goos, env: map[string]string{"HOME": home}}
	if goos == "windows" {
		w.env = map[string]string{"USERPROFILE": home}
	}
	return w
}

func (w *world) Env() Env {
	return Env{
		GOOS:   w.goos,
		Getenv: func(k string) string { return w.env[k] },
		PowerShellProfile: func() (string, error) {
			if w.ps == "" {
				return "", os.ErrNotExist
			}
			return w.ps, nil
		},
	}
}

func (w *world) path(elem ...string) string {
	return filepath.Join(append([]string{w.home}, elem...)...)
}

func (w *world) write(rel, text string) string {
	w.t.Helper()
	p := w.path(rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		w.t.Fatal(err)
	}
	return p
}

func (w *world) read(p string) string {
	w.t.Helper()
	b, err := os.ReadFile(p) //nolint:gosec // G304: the test reads a path in its own temp folder
	if err != nil {
		w.t.Fatal(err)
	}
	return string(b)
}

func (w *world) exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func (w *world) detect(shell, rc string) Plan {
	w.t.Helper()
	p, err := Detect(w.t.Context(), w.Env(), shell, rc)
	if err != nil {
		w.t.Fatalf("Detect: %v", err)
	}
	return p
}

func TestDetectTargets(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		goos  string
		shell string
		setup func(w *world)
		want  func(w *world) string // the expected target, built from the fake home
	}{
		{
			name: "zsh, nothing found: the end of .zshrc", goos: "linux", shell: Zsh,
			want: func(w *world) string { return w.path(".zshrc") },
		},
		{
			name: "zsh, ZDOTDIR set", goos: "linux", shell: Zsh,
			setup: func(w *world) { w.env["ZDOTDIR"] = w.path("zdot") },
			want:  func(w *world) string { return w.path("zdot", ".zshrc") },
		},
		{
			name: "zsh, Oh My Zsh with ZSH_CUSTOM", goos: "linux", shell: Zsh,
			setup: func(w *world) { w.env["ZSH_CUSTOM"] = w.path("omz-custom") },
			want:  func(w *world) string { return w.path("omz-custom", "ck.zsh") },
		},
		{
			name: "zsh, Oh My Zsh with ZSH and a custom folder", goos: "linux", shell: Zsh,
			setup: func(w *world) {
				w.env["ZSH"] = w.path(".oh-my-zsh")
				w.write(".oh-my-zsh/custom/example.zsh", "")
			},
			want: func(w *world) string { return w.path(".oh-my-zsh", "custom", "ck.zsh") },
		},
		{
			name: "zsh, ZSH set but no custom folder", goos: "linux", shell: Zsh,
			setup: func(w *world) { w.env["ZSH"] = w.path(".oh-my-zsh") },
			want:  func(w *world) string { return w.path(".zshrc") },
		},
		{
			name: "zsh, .zshrc loads ~/.zshrc.d", goos: "linux", shell: Zsh,
			setup: func(w *world) {
				w.write(".zshrc", "for f in ~/.zshrc.d/*; do source \"$f\"; done\n")
			},
			want: func(w *world) string { return w.path(".zshrc.d", "ck.zsh") },
		},
		{
			name: "zsh, .zshrc loads conf.d with a glob", goos: "linux", shell: Zsh,
			setup: func(w *world) {
				w.write(".zshrc", "source $HOME/.config/zsh/conf.d/*.zsh\n")
			},
			want: func(w *world) string { return w.path(".config", "zsh", "conf.d", "ck.zsh") },
		},
		{
			name: "zsh, a commented glob line does not count", goos: "linux", shell: Zsh,
			setup: func(w *world) {
				w.write(".zshrc", "# for f in ~/.zshrc.d/*; do source $f; done\n")
			},
			want: func(w *world) string { return w.path(".zshrc") },
		},
		{
			name: "zsh, a glob for another extension does not count", goos: "linux", shell: Zsh,
			setup: func(w *world) {
				w.write(".zshrc", "for f in ~/.zshrc.d/*.sh; do source $f; done\n")
			},
			want: func(w *world) string { return w.path(".zshrc") },
		},
		{
			name: "zsh, Oh My Zsh wins over a folder", goos: "linux", shell: Zsh,
			setup: func(w *world) {
				w.env["ZSH_CUSTOM"] = w.path("omz-custom")
				w.write(".zshrc", "for f in ~/.zshrc.d/*; do source $f; done\n")
			},
			want: func(w *world) string { return w.path("omz-custom", "ck.zsh") },
		},
		{
			name: "bash, .bashrc loads ~/.bashrc.d", goos: "linux", shell: Bash,
			setup: func(w *world) {
				w.write(".bashrc", "for f in \"$HOME\"/.bashrc.d/*; do . \"$f\"; done\n")
			},
			want: func(w *world) string { return w.path(".bashrc.d", "ck.bash") },
		},
		{
			name: "bash on Linux: .bashrc", goos: "linux", shell: Bash,
			want: func(w *world) string { return w.path(".bashrc") },
		},
		{
			name: "bash on macOS, no .bash_profile: .bash_profile", goos: "darwin", shell: Bash,
			want: func(w *world) string { return w.path(".bash_profile") },
		},
		{
			name: "bash on macOS, .bash_profile does not load .bashrc", goos: "darwin", shell: Bash,
			setup: func(w *world) { w.write(".bash_profile", "export A=1\n") },
			want:  func(w *world) string { return w.path(".bash_profile") },
		},
		{
			name: "bash on macOS, .bash_profile loads .bashrc", goos: "darwin", shell: Bash,
			setup: func(w *world) {
				w.write(".bash_profile", "[ -f ~/.bashrc ] && . ~/.bashrc\n")
			},
			want: func(w *world) string { return w.path(".bashrc") },
		},
		{
			name: "PowerShell: the profile that pwsh reports", goos: "linux", shell: PowerShell,
			setup: func(w *world) { w.ps = w.path("ps", "profile.ps1") },
			want:  func(w *world) string { return w.path("ps", "profile.ps1") },
		},
		{
			name: "PowerShell on Linux, no pwsh: the documented path", goos: "linux", shell: PowerShell,
			want: func(w *world) string {
				return w.path(".config", "powershell", "Microsoft.PowerShell_profile.ps1")
			},
		},
		{
			name: "PowerShell on macOS, no pwsh: the documented path", goos: "darwin", shell: PowerShell,
			want: func(w *world) string {
				return w.path(".config", "powershell", "Microsoft.PowerShell_profile.ps1")
			},
		},
		{
			name: "PowerShell on Windows, no pwsh: Documents\\PowerShell", goos: "windows", shell: PowerShell,
			want: func(w *world) string {
				return w.home + `\Documents\PowerShell\Microsoft.PowerShell_profile.ps1`
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, tt.goos)
			if tt.setup != nil {
				tt.setup(w)
			}
			p := w.detect(tt.shell, "")
			if want := tt.want(w); p.Target != want {
				t.Errorf("Target = %q, want %q (reason: %s)", p.Target, want, p.Reason)
			}
			if p.Reason == "" {
				t.Error("Reason is empty: the command must say why it chose the target")
			}
		})
	}
}

func TestDetectUsesTheRCFlag(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "linux")
	w.env["ZSH_CUSTOM"] = w.path("omz-custom")
	rc := w.path("custom-rc")

	p := w.detect(Zsh, rc)

	if p.Target != rc {
		t.Errorf("Target = %q, want %q", p.Target, rc)
	}
}

func TestDetectOnASymlinkedRCDoesNotWrite(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "linux")
	dotfile := w.write("dotfiles/zshrc", "export A=1\n")
	if err := os.Symlink(dotfile, w.path(".zshrc")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	p := w.detect(Zsh, "")
	if !p.Symlink {
		t.Fatalf("Symlink = false for %s", p.Target)
	}

	if err := p.Apply(t.Context(), Content(Zsh, ContentOptions{Version: "1.2.3"}), false); err != nil {
		t.Fatal(err)
	}

	if got := w.read(dotfile); got != "export A=1\n" {
		t.Errorf("the dotfiles source changed:\n%s", got)
	}
	if fi, _ := os.Lstat(w.path(".zshrc")); fi.Mode()&os.ModeSymlink == 0 {
		t.Error(".zshrc is no longer a symlink")
	}
	if !strings.Contains(p.Block, p.Line) || !strings.Contains(p.Summary(), p.Line) {
		t.Errorf("the summary does not show the line to add:\n%s", p.Summary())
	}
}

func TestLineAndShellFilePaths(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		goos     string
		shell    string
		setup    func(w *world)
		wantFile func(w *world) string
		wantLine func(w *world) string
		// unixPaths marks a case that needs a Unix temp folder.
		unixPaths bool
	}{
		{
			name: "zsh", goos: "linux", shell: Zsh,
			wantFile: func(w *world) string { return w.path(".config", "cloudkit", "shell", "ck.zsh") },
			wantLine: func(*world) string {
				return `[ -f "$HOME/.config/cloudkit/shell/ck.zsh" ] && source "$HOME/.config/cloudkit/shell/ck.zsh"`
			},
		},
		{
			name: "bash", goos: "linux", shell: Bash,
			wantFile: func(w *world) string { return w.path(".config", "cloudkit", "shell", "ck.bash") },
			wantLine: func(*world) string {
				return `[ -f "$HOME/.config/cloudkit/shell/ck.bash" ] && source "$HOME/.config/cloudkit/shell/ck.bash"`
			},
		},
		{
			name: "zsh with XDG_CONFIG_HOME outside the home", goos: "linux", shell: Zsh, unixPaths: true,
			setup:    func(w *world) { w.env["XDG_CONFIG_HOME"] = "/xdg/config" },
			wantFile: func(*world) string { return "/xdg/config/cloudkit/shell/ck.zsh" },
			wantLine: func(*world) string {
				return `[ -f "/xdg/config/cloudkit/shell/ck.zsh" ] && source "/xdg/config/cloudkit/shell/ck.zsh"`
			},
		},
		{
			name: "PowerShell on Windows with APPDATA", goos: "windows", shell: PowerShell,
			setup:    func(w *world) { w.env["APPDATA"] = `C:\Users\me\AppData\Roaming` },
			wantFile: func(*world) string { return `C:\Users\me\AppData\Roaming\cloudkit\shell\ck.ps1` },
			wantLine: func(*world) string {
				return `if (Test-Path "$env:APPDATA\cloudkit\shell\ck.ps1") { . "$env:APPDATA\cloudkit\shell\ck.ps1" }`
			},
		},
		{
			name: "PowerShell on Linux", goos: "linux", shell: PowerShell, unixPaths: true,
			wantFile: func(w *world) string { return w.path(".config", "cloudkit", "shell", "ck.ps1") },
			wantLine: func(*world) string {
				return `if (Test-Path "$HOME/.config/cloudkit/shell/ck.ps1") { . "$HOME/.config/cloudkit/shell/ck.ps1" }`
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if tt.unixPaths && runtime.GOOS == "windows" {
				t.Skip("PowerShell on Linux has a Unix home folder, and a Windows host has none") // an OS-design guard
			}
			w := newWorld(t, tt.goos)
			if tt.setup != nil {
				tt.setup(w)
			}
			p := w.detect(tt.shell, "")
			if want := tt.wantFile(w); p.ShellFile != want {
				t.Errorf("ShellFile = %q, want %q", p.ShellFile, want)
			}
			if want := tt.wantLine(w); p.Line != want {
				t.Errorf("Line = %q, want %q", p.Line, want)
			}
			wantBlock := "# >>> Cloud Kit >>>\n" + p.Line + "\n# <<< Cloud Kit <<<\n"
			if p.Block != wantBlock {
				t.Errorf("Block = %q, want %q", p.Block, wantBlock)
			}
		})
	}
}

// A bash or zsh line on Windows is for Git Bash. It holds forward slashes,
// and a path under the home folder uses $HOME.
func TestLineOnWindowsHoldsForwardSlashes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		env  map[string]string
		want string
		fail bool
	}{
		{
			name: "under the home folder through APPDATA",
			env:  map[string]string{"USERPROFILE": `C:\Users\me`, "APPDATA": `C:\Users\me\AppData\Roaming`},
			want: `[ -f "$HOME/AppData/Roaming/cloudkit/shell/ck.zsh" ] && source "$HOME/AppData/Roaming/cloudkit/shell/ck.zsh"`,
		},
		{
			name: "under the home folder without APPDATA",
			env:  map[string]string{"USERPROFILE": `C:\Users\me`},
			want: `[ -f "$HOME/AppData/Roaming/cloudkit/shell/ck.zsh" ] && source "$HOME/AppData/Roaming/cloudkit/shell/ck.zsh"`,
		},
		{
			name: "the home folder with a different case",
			env:  map[string]string{"USERPROFILE": `c:\users\me`, "APPDATA": `C:\Users\me\AppData\Roaming`},
			want: `[ -f "$HOME/AppData/Roaming/cloudkit/shell/ck.zsh" ] && source "$HOME/AppData/Roaming/cloudkit/shell/ck.zsh"`,
		},
		{
			name: "outside the home folder",
			env:  map[string]string{"USERPROFILE": `C:\Users\me`, "APPDATA": `D:\Data\Roaming`},
			want: `[ -f "D:/Data/Roaming/cloudkit/shell/ck.zsh" ] && source "D:/Data/Roaming/cloudkit/shell/ck.zsh"`,
		},
		{
			name: "a home folder that only starts with the same letters",
			env:  map[string]string{"USERPROFILE": `C:\Users\me`, "APPDATA": `C:\Users\me2\AppData`},
			want: `[ -f "C:/Users/me2/AppData/cloudkit/shell/ck.zsh" ] && source "C:/Users/me2/AppData/cloudkit/shell/ck.zsh"`,
		},
		{
			name: "a dollar sign in the path",
			env:  map[string]string{"USERPROFILE": `C:\Users\me`, "APPDATA": `D:\Data$1`},
			fail: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := Env{GOOS: "windows", Getenv: func(k string) string { return tt.env[k] }}
			for _, shell := range []string{Zsh, Bash} {
				f, err := newFinder(env, shell)
				if err != nil {
					t.Fatal(err)
				}
				got, err := f.line()
				if tt.fail {
					if err == nil {
						t.Errorf("%s: line = %q, want an error", shell, got)
					}
					continue
				}
				if err != nil {
					t.Fatalf("%s: %v", shell, err)
				}
				want := strings.ReplaceAll(tt.want, "ck.zsh", "ck."+shell)
				if got != want {
					t.Errorf("%s: line = %q, want %q", shell, got, want)
				}
			}
		})
	}
}

func apply(t *testing.T, w *world, shell, rc string, removeLegacy bool) Plan {
	t.Helper()
	p := w.detect(shell, rc)
	if err := p.Apply(t.Context(), Content(shell, ContentOptions{Version: "1.2.3"}), removeLegacy); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	return p
}

func TestInstallTwiceGivesOneBlock(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "linux")
	w.write(".zshrc", "export A=1\n")

	apply(t, w, Zsh, "", false)
	p := apply(t, w, Zsh, "", false)

	got := w.read(w.path(".zshrc"))
	if n := strings.Count(got, MarkerStart); n != 1 {
		t.Errorf("%d start markers, want 1:\n%s", n, got)
	}
	if !strings.HasPrefix(got, "export A=1\n") || !strings.Contains(got, p.Line) {
		t.Errorf(".zshrc = %q, want the old line kept and the new line added", got)
	}
	if !p.Present {
		t.Error("the second run did not see the first block (Present = false)")
	}
}

func TestInstallKeepsTheBlockWhereItIs(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "linux")
	apply(t, w, Zsh, "", false) // makes a block in .zshrc, which the test then moves
	w.env["ZSH_CUSTOM"] = w.path("omz-custom")

	p := apply(t, w, Zsh, "", false)

	if p.Target != w.path(".zshrc") {
		t.Errorf("Target = %q, want the block kept in .zshrc", p.Target)
	}
	if w.exists(w.path("omz-custom", "ck.zsh")) {
		t.Error("a second block went to the Oh My Zsh folder")
	}
}

func TestInstallWithRCMovesTheBlock(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "linux")
	apply(t, w, Zsh, "", false)
	rc := w.path("elsewhere", "rc")

	apply(t, w, Zsh, rc, false)

	if strings.Contains(w.read(w.path(".zshrc")), MarkerStart) {
		t.Error(".zshrc still has the block")
	}
	if !strings.Contains(w.read(rc), MarkerStart) {
		t.Error("the new rc file has no block")
	}
}

func TestInstallReplacesTheOldEvalLine(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		goos  string
		shell string
		rc    string
		line  string
	}{
		{"zsh", "linux", Zsh, ".zshrc", `eval "$(ck shell-init)"`},
		{"bash with a shell name and a flag", "linux", Bash, ".bashrc", `eval "$(ck shell-init bash --aliases)"`},
		{"PowerShell", "linux", PowerShell, "ps/profile.ps1", `ck shell-init powershell | Out-String | Invoke-Expression`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, tt.goos)
			if tt.shell == PowerShell {
				w.ps = w.path(tt.rc)
			}
			w.write(tt.rc, "export A=1\n"+tt.line+"\n# the old line was: ck shell-init\nexport B=2\n")
			p := w.detect(tt.shell, "")
			if len(p.Legacy) != 1 || p.Legacy[0].Text != tt.line {
				t.Fatalf("Legacy = %+v, want the old line found once", p.Legacy)
			}

			if err := p.Apply(t.Context(), Content(tt.shell, ContentOptions{Version: "1.2.3"}), true); err != nil {
				t.Fatal(err)
			}

			got := w.read(w.path(tt.rc))
			if strings.Contains(got, tt.line) {
				t.Errorf("the old line is still there:\n%s", got)
			}
			if !strings.Contains(got, "export A=1\n") || !strings.Contains(got, "export B=2\n") || !strings.Contains(got, "# the old line was") {
				t.Errorf("other lines changed:\n%s", got)
			}
			if !strings.Contains(got, MarkerStart) {
				t.Errorf("no block:\n%s", got)
			}
		})
	}
}

func TestInstallKeepsTheOldEvalLineWhenNotAsked(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "linux")
	w.write(".zshrc", "eval \"$(ck shell-init)\"\n")

	apply(t, w, Zsh, "", false)

	if !strings.Contains(w.read(w.path(".zshrc")), "ck shell-init") {
		t.Error("the old line went away without a yes")
	}
}

func TestInstallFindsTheOldLineInTheRCWhenTheTargetIsAFolder(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "linux")
	w.write(".zshrc", "for f in ~/.zshrc.d/*; do source $f; done\neval \"$(ck shell-init)\"\n")

	p := w.detect(Zsh, "")

	if len(p.Legacy) != 1 || p.Legacy[0].Path != w.path(".zshrc") {
		t.Errorf("Legacy = %+v, want the line in .zshrc", p.Legacy)
	}
}

func TestInstallInADropInFolderLeavesTheStartupFileAlone(t *testing.T) {
	t.Parallel()
	const glob = "for f in ~/.zshrc.d/*; do source $f; done\n"
	tests := []struct {
		name  string
		setup func(w *world)
		rc    string // expected text of .zshrc. Empty means the file must not exist.
	}{
		{"a folder that .zshrc loads with a glob", func(w *world) { w.write(".zshrc", glob) }, glob},
		{"the custom folder of Oh My Zsh", func(w *world) { w.env["ZSH_CUSTOM"] = w.path("omz-custom") }, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, "linux")
			tt.setup(w)

			p := apply(t, w, Zsh, "", false)

			switch {
			case tt.rc == "" && w.exists(w.path(".zshrc")):
				t.Error(".zshrc was written")
			case tt.rc != "" && w.read(w.path(".zshrc")) != tt.rc:
				t.Error(".zshrc changed")
			}
			if got := w.read(p.Target); got != p.Block {
				t.Errorf("drop-in file = %q, want only the block %q", got, p.Block)
			}
		})
	}
}

// oldFileWithTheFunction is a shell file of an earlier build. It defines a
// function named ck that ran the binary with --export and evaluated the
// output. A new file must remove that function.
const oldFileWithTheFunction = `# ck shell file, version 0.9.0.
export CK_SHELL=zsh
export CK_SHELL_VERSION='0.9.0'

ck() {
  case "${1:-} ${2:-}" in
    "aws session")
      _ck_out=$(command ck "$@" --export) || return $?
      eval "$_ck_out"
      ;;
    *) command ck "$@" ;;
  esac
}
alias ec2='ck aws ec2'
`

func TestInstallOverTheOldFunctionReplacesItAndKeepsTheLine(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "linux")
	w.write(".zshrc", "export A=1\n")
	p := apply(t, w, Zsh, "", false)
	w.write(".config/cloudkit/shell/ck.zsh", oldFileWithTheFunction)
	rcBefore := w.read(w.path(".zshrc"))

	p2, err := Install(t.Context(), w.Env(), Zsh, InstallOptions{Version: "1.2.3", Aliases: true, Completion: testCompletion})
	if err != nil {
		t.Fatal(err)
	}

	got := w.read(p.ShellFile)
	if strings.Contains(got, "\nck() {") || strings.Contains(got, "--export") {
		t.Errorf("the shell file still has the old function:\n%s", got)
	}
	for _, want := range []string{"export CK_SHELL_PID=$$", "_ck_hook", "add-zsh-hook precmd _ck_hook", "alias ec2="} {
		if !strings.Contains(got, want) {
			t.Errorf("the shell file lacks %q:\n%s", want, got)
		}
	}
	if w.read(w.path(".zshrc")) != rcBefore || !p2.Present {
		t.Errorf(".zshrc changed, or the second run did not see the block:\n%s", w.read(w.path(".zshrc")))
	}
}

func TestRefreshOverTheOldFunctionWritesTheHook(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "linux")
	w.env["SHELL"] = "/bin/zsh"
	file := w.write(".config/cloudkit/shell/ck.zsh", oldFileWithTheFunction)

	done, err := Refresh(t.Context(), w.Env(), "1.2.3", testCompletion)
	if err != nil {
		t.Fatal(err)
	}

	got := w.read(file)
	if len(done) != 1 || strings.Contains(got, "\nck() {") || !strings.Contains(got, "_ck_hook") || !strings.Contains(got, "alias ec2=") {
		t.Errorf("Refresh wrote %v:\n%s", done, got)
	}
}

func TestInstallWritesTheShellFile(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "linux")

	p := apply(t, w, Zsh, "", false)

	if got := w.read(p.ShellFile); !strings.Contains(got, "CK_SHELL_VERSION='1.2.3'") {
		t.Errorf("shell file lacks the version:\n%s", got)
	}
}

func TestInstallFailsOnAnUnclosedBlock(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "linux")
	w.write(".zshrc", MarkerStart+"\nsome text\n")
	p, err := Detect(t.Context(), w.Env(), Zsh, "")
	if err == nil {
		err = p.Apply(t.Context(), "x", false)
	}
	if err == nil || !strings.Contains(err.Error(), "no end marker") {
		t.Errorf("err = %v, want a message about the missing end marker", err)
	}
}

func TestUninstallLeavesNoMarker(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		setup func(w *world)
		rc    string
	}{
		{"zsh rc", func(w *world) { w.write(".zshrc", "export A=1\n") }, ".zshrc"},
		{"zsh rc, no file before", func(*world) {}, ".zshrc"},
		{"drop-in folder", func(w *world) { w.write(".zshrc", "for f in ~/.zshrc.d/*; do source $f; done\n") }, ".zshrc.d/ck.zsh"},
		{"Oh My Zsh", func(w *world) { w.env["ZSH_CUSTOM"] = w.path("omz") }, "omz/ck.zsh"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, "linux")
			tt.setup(w)
			orig := ""
			if w.exists(w.path(tt.rc)) {
				orig = w.read(w.path(tt.rc))
			}
			p := apply(t, w, Zsh, "", false)

			r, err := FindInstalled(t.Context(), w.Env(), Zsh, "")
			if err != nil {
				t.Fatal(err)
			}
			if len(r.Targets) != 1 || !r.HasFile {
				t.Fatalf("Removal = %+v, want one target and the file", r)
			}
			if err := r.Apply(t.Context()); err != nil {
				t.Fatal(err)
			}

			if w.exists(p.ShellFile) {
				t.Error("the shell file is still there")
			}
			if w.exists(w.path(tt.rc)) {
				got := w.read(w.path(tt.rc))
				if strings.Contains(got, "Cloud Kit >>>") || strings.Contains(got, "Cloud Kit <<<") {
					t.Errorf("a marker is left:\n%s", got)
				}
				if got != orig && strings.TrimSpace(got) != strings.TrimSpace(orig) {
					t.Errorf("rc = %q, want the original %q", got, orig)
				}
			}
			if strings.HasSuffix(tt.rc, "ck.zsh") && w.exists(w.path(tt.rc)) {
				t.Error("the empty drop-in file is still there")
			}
			if r2, _ := FindInstalled(t.Context(), w.Env(), Zsh, ""); len(r2.Targets) != 0 || r2.HasFile {
				t.Errorf("after uninstall, FindInstalled = %+v", r2)
			}
		})
	}
}

func TestUninstallDoesNotEditASymlink(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "linux")
	dotfile := w.write("dotfiles/zshrc", "export A=1\n")
	if err := os.Symlink(dotfile, w.path(".zshrc")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	// The user put the block in the source of the dotfiles by hand, so the
	// link leads to a file that already has it.
	p := w.detect(Zsh, "")
	w.write("dotfiles/zshrc", "export A=1\n"+p.Block)

	r, err := FindInstalled(t.Context(), w.Env(), Zsh, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(w.read(dotfile), MarkerStart) {
		t.Error("the dotfiles source was edited")
	}
	if len(r.Targets) != 1 || !r.Targets[0].Symlink {
		t.Errorf("Targets = %+v, want one symlink to report", r.Targets)
	}
}

func TestPrintChangesNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "linux")
	w.write(".zshrc", "eval \"$(ck shell-init)\"\n")
	before := w.read(w.path(".zshrc"))

	p := w.detect(Zsh, "")
	s := p.Summary()

	if w.read(w.path(".zshrc")) != before || w.exists(p.ShellFile) {
		t.Error("Detect or Summary wrote a file")
	}
	for _, want := range []string{p.Target, p.ShellFile, p.Line, "ck shell-init"} {
		if !strings.Contains(s, want) {
			t.Errorf("summary lacks %q:\n%s", want, s)
		}
	}
}

func TestContentHasTheFunctionsAndTheCompletion(t *testing.T) {
	t.Parallel()
	completion := map[string]string{
		Zsh:        "#compdef ck\ncompdef _ck ck\n",
		Bash:       "complete -o default -F __start_ck ck\n",
		PowerShell: "Register-ArgumentCompleter -CommandName 'ck'\n",
	}
	for _, shell := range []string{Zsh, Bash, PowerShell} {
		t.Run(shell, func(t *testing.T) {
			t.Parallel()
			got := Content(shell, ContentOptions{Version: "1.2.3", Completion: completion[shell]})

			for _, want := range []string{
				"1.2.3", "generated by ck shell install", completion[shell],
			} {
				if !strings.Contains(got, want) {
					t.Errorf("content lacks %q", want)
				}
			}
			if strings.Contains(got, "shell-init") {
				t.Error("content names the removed shell-init command")
			}
			if first := strings.SplitN(got, "\n", 2)[0]; !strings.HasPrefix(first, "# ") || !strings.Contains(first, "1.2.3") {
				t.Errorf("first line = %q, want a comment with the version", first)
			}
			switch shell {
			case PowerShell:
				if !strings.Contains(got, "$env:CK_SHELL = 'powershell'") || !strings.Contains(got, "$env:CK_SHELL_VERSION = '1.2.3'") || !strings.Contains(got, "function global:prompt") || strings.Contains(got, "function global:ck") {
					t.Error("PowerShell content lacks the variables or the hook, or has a function named ck")
				}
			default:
				if !strings.Contains(got, "export CK_SHELL="+shell+"\n") || !strings.Contains(got, "export CK_SHELL_VERSION='1.2.3'\n") || !strings.Contains(got, "\n_ck_hook() {") || strings.Contains(got, "\nck() {") {
					t.Error("content lacks the variables or the hook, or has a function named ck")
				}
			}
		})
	}
}

func TestZshContentRunsCompinitOnlyWhenCompdefIsMissing(t *testing.T) {
	t.Parallel()
	got := Content(Zsh, ContentOptions{Version: "1.2.3", Completion: "compdef _ck ck\n"})

	guard := "autoload -Uz compinit && compinit"
	i := strings.Index(got, guard)
	if i < 0 {
		t.Fatalf("no compinit call:\n%s", got)
	}
	line := got[strings.LastIndex(got[:i], "\n")+1 : i+len(guard)]
	if !strings.Contains(line, "functions[compdef]") || !strings.Contains(line, "||") {
		t.Errorf("compinit line = %q, want it guarded by a check for compdef", line)
	}
	if i > strings.Index(got, "compdef _ck ck") {
		t.Error("compinit comes after the completion code")
	}
	if strings.Contains(Content(Bash, ContentOptions{Version: "1"}), "compinit") {
		t.Error("the bash file runs compinit")
	}
}

func TestContentQuotesTheVersion(t *testing.T) {
	t.Parallel()
	got := Content(Bash, ContentOptions{Version: "1'; rm -rf x; '"})
	if strings.Contains(got, "CK_SHELL_VERSION='1'; rm") {
		t.Errorf("the version is not quoted:\n%s", got)
	}
}

func TestRealZshLoadsTheFile(t *testing.T) {
	t.Parallel()
	zsh, err := exec.LookPath("zsh")
	if err != nil || runtime.GOOS == "windows" {
		t.Skip("zsh is not installed")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "ck.zsh")
	// This completion line needs compdef, so the file must load compinit
	// first.
	if err := os.WriteFile(file, []byte(Content(Zsh, ContentOptions{Version: "1.2.3", Completion: "compdef _ck_test ck\n"})), 0o600); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(zsh, "-f", "-c", `source "$1" && print -r -- "$CK_SHELL $CK_SHELL_VERSION $CK_SHELL_COMPLETION ${+functions[compdef]}"`, "zsh", file) //nolint:gosec // G204: the test starts the dotfile shell on a temp file
	cmd.Env = []string{"HOME=" + dir, "PATH=" + os.Getenv("PATH")}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("zsh: %v\n%s", err, out)
	}
	if got := strings.TrimSpace(string(out)); !strings.HasSuffix(got, "zsh 1.2.3 1 1") {
		t.Errorf("zsh printed %q, want the variables and compdef defined", got)
	}
}

func TestShellName(t *testing.T) {
	t.Parallel()
	tests := []struct {
		goos, shellVar, want string
		wantErr              bool
	}{
		{"darwin", "/bin/zsh", Zsh, false},
		{"linux", "/usr/bin/bash", Bash, false},
		{"linux", "/usr/bin/fish", "", true},
		{"linux", "", "", true},
		{"windows", "", PowerShell, false},
		{"windows", "C:/Git/bin/bash.exe", PowerShell, false},
	}
	for _, tt := range tests {
		t.Run(tt.goos+" "+tt.shellVar, func(t *testing.T) {
			t.Parallel()
			got, err := ShellName(tt.goos, func(string) string { return tt.shellVar })
			if (err != nil) != tt.wantErr || got != tt.want {
				t.Errorf("ShellName = %q, %v; want %q, error %v", got, err, tt.want, tt.wantErr)
			}
		})
	}
}

func TestNeedsAHome(t *testing.T) {
	t.Parallel()
	_, err := Detect(t.Context(), Env{GOOS: "linux", Getenv: func(string) string { return "" }}, Zsh, "")
	if err == nil {
		t.Error("Detect with no home folder succeeded")
	}
}

func TestRefreshWritesOnlyExistingFiles(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "linux")
	completion := func(shell string) (string, error) { return "# completion for " + shell + "\n", nil }

	if got, err := Refresh(t.Context(), w.Env(), "2.0.0", completion); err != nil || len(got) != 0 {
		t.Fatalf("Refresh with no file = %v, %v; want nothing", got, err)
	}
	if Installed(w.Env()) {
		t.Error("Installed is true with no file")
	}

	p := w.detect(Zsh, "")
	if err := os.MkdirAll(filepath.Dir(p.ShellFile), 0o750); err != nil {
		t.Fatal(err)
	}
	old := Content(Zsh, ContentOptions{Version: "1.0.0", Aliases: true, Completion: "old\n"})
	if err := os.WriteFile(p.ShellFile, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	if !Installed(w.Env()) {
		t.Error("Installed is false with a file")
	}

	got, err := Refresh(t.Context(), w.Env(), "2.0.0", completion)
	if err != nil {
		t.Fatal(err)
	}

	if len(got) != 1 || got[0] != p.ShellFile {
		t.Errorf("Refresh = %v, want %v", got, p.ShellFile)
	}
	text := w.read(p.ShellFile)
	if !strings.Contains(text, "CK_SHELL_VERSION='2.0.0'") || !strings.Contains(text, "# completion for zsh") || !strings.Contains(text, "alias ec2=") {
		t.Errorf("the file is not refreshed, or lost its aliases:\n%s", text)
	}
	if w.exists(w.path(".zshrc")) || w.exists(w.path(".bashrc")) {
		t.Error("Refresh wrote an rc file")
	}
	if w.exists(w.path(".config", "cloudkit", "shell", "ck.bash")) {
		t.Error("Refresh wrote a file for a shell that had none")
	}
}

func testCompletion(shell string) (string, error) { return "# completion for " + shell + "\n", nil }

func TestCheckFixOfALineMissingRowMatchesInstall(t *testing.T) {
	t.Parallel()
	fixed := newWorld(t, "linux")
	fixed.env["SHELL"] = "/bin/zsh"
	fixed.write(".zshrc", "export A=1\n")
	direct := newWorld(t, "linux")
	direct.env["SHELL"] = "/bin/zsh"
	direct.write(".zshrc", "export A=1\n")

	var row *CheckResult
	rows := Check(t.Context(), fixed.Env(), "1.2.3", testCompletion)
	for i := range rows {
		if rows[i].Name == "line" {
			row = &rows[i]
		}
	}
	if row == nil || row.Result != ui.ResultWarn || row.Fix == nil || row.FixDesc == "" {
		t.Fatalf("line row = %+v, want a warning with a fix and its description", row)
	}
	if !strings.Contains(row.FixDesc, ".zshrc") {
		t.Errorf("FixDesc = %q, want the target named", row.FixDesc)
	}
	if err := row.Fix(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(t.Context(), direct.Env(), Zsh, InstallOptions{Version: "1.2.3", Completion: testCompletion}); err != nil {
		t.Fatal(err)
	}

	for _, rel := range []string{".zshrc", ".config/cloudkit/shell/ck.zsh"} {
		if a, b := fixed.read(fixed.path(rel)), direct.read(direct.path(rel)); a != b {
			t.Errorf("%s differs after the fix and after install:\n%s\n---\n%s", rel, a, b)
		}
	}
	for _, r := range Check(t.Context(), fixed.Env(), "1.2.3", testCompletion) {
		if r.Name == "line" && r.Result != ui.ResultOK {
			t.Errorf("line row after the fix = %+v", r)
		}
	}
}

func TestCheckFixOfAnOldFileWritesTheFileAgain(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "linux")
	w.env["SHELL"] = "/bin/zsh"
	p, err := Install(t.Context(), w.Env(), Zsh, InstallOptions{Version: "1.0.0", Aliases: true, Completion: testCompletion})
	if err != nil {
		t.Fatal(err)
	}
	w.env["CK_SHELL"], w.env["CK_SHELL_VERSION"] = "zsh", "1.0.0"

	var row CheckResult
	for _, r := range Check(t.Context(), w.Env(), "1.2.3", testCompletion) {
		if r.Name == "version" {
			row = r
		}
	}
	if row.Fix == nil || !strings.Contains(row.FixDesc, "1.2.3") {
		t.Fatalf("version row = %+v, want a fix that names 1.2.3", row)
	}
	if err := row.Fix(t.Context()); err != nil {
		t.Fatal(err)
	}

	got := w.read(p.ShellFile)
	if !strings.Contains(got, "CK_SHELL_VERSION='1.2.3'") || !strings.Contains(got, "alias ec2=") {
		t.Errorf("shell file after the fix:\n%s", got)
	}
	if n := strings.Count(w.read(w.path(".zshrc")), MarkerStart); n != 1 {
		t.Errorf("%d blocks after the fix, want 1", n)
	}
}

func TestCheckRowsThatNeedNoFixHaveNone(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "linux")
	w.env["SHELL"] = "/bin/zsh"
	if _, err := Install(t.Context(), w.Env(), Zsh, InstallOptions{Version: "1.2.3", Completion: testCompletion}); err != nil {
		t.Fatal(err)
	}
	w.env["CK_SHELL"], w.env["CK_SHELL_VERSION"], w.env["CK_SHELL_COMPLETION"] = "zsh", "1.2.3", "1"
	for _, r := range Check(t.Context(), w.Env(), "1.2.3", testCompletion) {
		if r.Result == ui.ResultOK && (r.Fix != nil || r.FixDesc != "") {
			t.Errorf("row %q is ok but has a fix", r.Name)
		}
	}
}

func TestCheckRows(t *testing.T) {
	t.Parallel()
	loaded := map[string]string{"CK_SHELL": "zsh", "CK_SHELL_VERSION": "1.2.3", "CK_SHELL_COMPLETION": "1", "CK_SHELL_PID": "4242"}
	tests := []struct {
		name  string
		vars  map[string]string
		block bool
		want  map[string]ui.Result // result of each row, by row name
		text  map[string]string    // row name -> text the detail holds
	}{
		{
			name: "all good", vars: loaded, block: true,
			want: map[string]ui.Result{"shell file": ui.ResultOK, "version": ui.ResultOK, "hook": ui.ResultOK, "completion": ui.ResultOK, "line": ui.ResultOK},
			text: map[string]string{"line": ".zshrc", "hook": "4242"},
		},
		{
			name: "nothing loaded", vars: map[string]string{"SHELL": "/bin/zsh"}, block: false,
			want: map[string]ui.Result{"shell file": ui.ResultWarn, "version": ui.ResultWarn, "hook": ui.ResultWarn, "completion": ui.ResultWarn, "line": ui.ResultWarn},
			text: map[string]string{"shell file": "ck shell install", "line": "ck shell install"},
		},
		{
			name: "old file", vars: map[string]string{"CK_SHELL": "zsh", "CK_SHELL_VERSION": "1.0.0", "CK_SHELL_COMPLETION": "1", "CK_SHELL_PID": "4242"}, block: true,
			want: map[string]ui.Result{"shell file": ui.ResultOK, "version": ui.ResultWarn, "hook": ui.ResultOK, "completion": ui.ResultOK, "line": ui.ResultOK},
			text: map[string]string{"version": "1.0.0"},
		},
		{
			name: "file with the old function, no hook", vars: map[string]string{"CK_SHELL": "zsh", "CK_SHELL_VERSION": "1.2.3", "CK_SHELL_COMPLETION": "1"}, block: true,
			want: map[string]ui.Result{"shell file": ui.ResultOK, "version": ui.ResultOK, "hook": ui.ResultWarn, "completion": ui.ResultOK, "line": ui.ResultOK},
			text: map[string]string{"hook": "ck shell install"},
		},
		{
			name: "no completion", vars: map[string]string{"CK_SHELL": "zsh", "CK_SHELL_VERSION": "1.2.3", "CK_SHELL_PID": "4242"}, block: true,
			want: map[string]ui.Result{"shell file": ui.ResultOK, "version": ui.ResultOK, "hook": ui.ResultOK, "completion": ui.ResultWarn, "line": ui.ResultOK},
		},
		{
			name: "loaded by hand, no line", vars: loaded, block: false,
			want: map[string]ui.Result{"shell file": ui.ResultOK, "version": ui.ResultOK, "hook": ui.ResultOK, "completion": ui.ResultOK, "line": ui.ResultWarn},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, "linux")
			for k, v := range tt.vars {
				w.env[k] = v
			}
			if tt.block {
				apply(t, w, Zsh, "", false)
			}

			rows := Check(t.Context(), w.Env(), "1.2.3", testCompletion)

			if len(rows) != len(tt.want) {
				t.Fatalf("%d rows, want %d: %+v", len(rows), len(tt.want), rows)
			}
			for _, r := range rows {
				if want := tt.want[r.Name]; r.Result != want {
					t.Errorf("row %q = %q (%s), want %q", r.Name, r.Result, r.Detail, want)
				}
				if s := tt.text[r.Name]; s != "" && !strings.Contains(r.Detail, s) {
					t.Errorf("row %q detail = %q, want %q in it", r.Name, r.Detail, s)
				}
			}
		})
	}
}
