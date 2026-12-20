package shellinit

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// linkTo makes link a symlink to dest. It skips the test where the user may
// not make symlinks, such as Windows with no developer mode.
func linkTo(t *testing.T, dest, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dest, link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
}

func isLink(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && fi.Mode()&os.ModeSymlink != 0
}

func TestInstallFindsALineWrittenByHandInEachForm(t *testing.T) {
	t.Parallel()
	const shellFile = ".config/cloudkit/shell/ck.zsh"
	tests := []struct {
		name string
		line func(home string) string
	}{
		{"guard, source, $HOME", func(string) string {
			return `[ -f "$HOME/` + shellFile + `" ] && source "$HOME/` + shellFile + `"`
		}},
		{"guard, dot, $HOME", func(string) string {
			return `[ -f "$HOME/` + shellFile + `" ] && . "$HOME/` + shellFile + `"`
		}},
		{"no guard, source, tilde", func(string) string { return `source ~/` + shellFile }},
		{"no guard, dot, tilde", func(string) string { return `. ~/` + shellFile }},
		{"no guard, source, full path", func(home string) string { return `source "` + filepath.Join(home, shellFile) + `"` }},
		{"guard, dot, full path, no quotes", func(home string) string {
			return `test -f ` + filepath.Join(home, shellFile) + ` && . ` + filepath.Join(home, shellFile)
		}},
		{"braces around HOME", func(string) string { return `source "${HOME}/` + shellFile + `"` }},
		{"if form", func(string) string {
			return `if [ -f "$HOME/` + shellFile + `" ]; then . "$HOME/` + shellFile + `"; fi`
		}},
		{"a comment after the line", func(string) string { return `source ~/` + shellFile + ` # cloud kit` }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, "linux")
			orig := "export A=1\n" + tt.line(w.home) + "\n"
			w.write(".zshrc", orig)

			p := w.detect(Zsh, "")
			if !p.Loaded || p.Changes {
				t.Fatalf("Loaded = %v, Changes = %v, want a found line and no change", p.Loaded, p.Changes)
			}
			apply(t, w, Zsh, "", false)

			if got := w.read(w.path(".zshrc")); got != orig {
				t.Errorf(".zshrc changed:\n%s", got)
			}
			if !w.exists(p.ShellFile) {
				t.Error("the shell file was not written")
			}
		})
	}
}

func TestInstallFindsALineInAnotherStartupFileAndSaysWhere(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, shell, file, line string
	}{
		{"zsh .zshenv", Zsh, ".zshenv", `source ~/.config/cloudkit/shell/ck.zsh`},
		{"zsh .zprofile", Zsh, ".zprofile", `. "$HOME/.config/cloudkit/shell/ck.zsh"`},
		{"bash .bash_profile", Bash, ".bash_profile", `[ -f ~/.config/cloudkit/shell/ck.bash ] && source ~/.config/cloudkit/shell/ck.bash`},
		{"bash .profile", Bash, ".profile", `. ~/.config/cloudkit/shell/ck.bash`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, "linux")
			w.write(tt.file, tt.line+"\n")
			w.write(".zshrc", "export A=1\n")

			p := apply(t, w, tt.shell, "", false)

			if p.Target != w.path(tt.file) || !p.Loaded {
				t.Errorf("Target = %q, Loaded = %v, want the file %s that has the line", p.Target, p.Loaded, tt.file)
			}
			if got := w.read(w.path(".zshrc")); got != "export A=1\n" {
				t.Errorf(".zshrc = %q, want it untouched", got)
			}
			if got := w.read(w.path(tt.file)); got != tt.line+"\n" {
				t.Errorf("%s = %q, want it untouched", tt.file, got)
			}
			if !strings.Contains(p.Summary(), tt.file) {
				t.Errorf("the summary does not say where the line is:\n%s", p.Summary())
			}
		})
	}
}

func TestInstallFindsAHandWrittenLineInPowerShell(t *testing.T) {
	t.Parallel()
	forms := []string{
		`if (Test-Path "$HOME/.config/cloudkit/shell/ck.ps1") { . "$HOME/.config/cloudkit/shell/ck.ps1" }`,
		`. ~/.config/cloudkit/shell/ck.ps1`,
		`. '{HOME}/.config/cloudkit/shell/ck.ps1'`,
	}
	for _, form := range forms {
		w := newWorld(t, "linux")
		profile := w.path("ps", "profile.ps1")
		w.ps = profile
		form = strings.ReplaceAll(form, "{HOME}", w.home)
		w.write("ps/profile.ps1", form+"\n")

		p := apply(t, w, PowerShell, "", false)

		if !p.Loaded || w.read(profile) != form+"\n" {
			t.Errorf("form %q: Loaded = %v, profile = %q", form, p.Loaded, w.read(profile))
		}
	}
}

func TestInstallDoesNotCountALineThatDoesNotLoadTheFile(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, rc string }{
		{"a line in a comment", "# source ~/.config/cloudkit/shell/ck.zsh\n#. \"$HOME/.config/cloudkit/shell/ck.zsh\"\n"},
		{"a line for another file", "source ~/.config/cloudkit/shell/ck.zsh.bak\nsource ~/.config/cloudkit/shell/ck.bash\nsource ~/.config/other/shell/ck.zsh\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, "linux")
			w.write(".zshrc", tt.rc)

			p := apply(t, w, Zsh, "", false)

			got := w.read(w.path(".zshrc"))
			if p.Loaded || strings.Count(got, MarkerStart) != 1 {
				t.Errorf("Loaded = %v; .zshrc:\n%s\nwant the block added once", p.Loaded, got)
			}
		})
	}
}

func TestInstallTurnsAnOldBlockIntoTheNewBlock(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "linux")
	line := `[ -f "$HOME/.config/cloudkit/shell/ck.zsh" ] && source "$HOME/.config/cloudkit/shell/ck.zsh"`
	w.write(".zshrc", "export A=1\n\n# >>> ck >>>\n"+line+"\n# <<< ck <<<\nexport B=2\n")

	p := apply(t, w, Zsh, "", false)

	got := w.read(w.path(".zshrc"))
	want := "export A=1\n\n" + p.Block + "export B=2\n"
	if got != want {
		t.Errorf(".zshrc = %q, want %q", got, want)
	}
	if !p.OldBlock {
		t.Error("OldBlock = false")
	}
	if strings.Contains(got, "# >>> ck >>>") {
		t.Error("the old marker is left")
	}
}

func TestInstallAddsTheBlockOnceWhenALoadingLineIsInAnotherFileAndAnOldBlockIsHere(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "linux")
	w.write(".zshenv", "source ~/.config/cloudkit/shell/ck.zsh\n")
	w.write(".zshrc", "# >>> ck >>>\nsource ~/.config/cloudkit/shell/ck.zsh\n# <<< ck <<<\n")

	apply(t, w, Zsh, "", false)

	if got := w.read(w.path(".zshrc")); strings.Count(got, MarkerStart) != 1 || strings.Contains(got, "# >>> ck >>>") {
		t.Errorf(".zshrc = %q, want the old block turned into the new one", got)
	}
}

func TestInstallThroughALinkAddsTheLineToTheRealFile(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "linux")
	dest := w.write("dotfiles/zsh/.zshrc", "export A=1\n")
	linkTo(t, dest, w.path(".zshrc"))

	p := w.detect(Zsh, "")
	if !p.Symlink || !p.Editable || p.Real == "" || !p.Changes {
		t.Fatalf("Symlink = %v, Editable = %v, Real = %q, Changes = %v", p.Symlink, p.Editable, p.Real, p.Changes)
	}
	p.ThroughLink = true
	if err := p.Apply(t.Context(), Content(Zsh, ContentOptions{Version: "1.2.3"}), false); err != nil {
		t.Fatal(err)
	}

	if !isLink(w.path(".zshrc")) {
		t.Error(".zshrc is no longer a link")
	}
	if got := w.read(dest); got != "export A=1\n\n"+p.Block {
		t.Errorf("real file = %q", got)
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(dest), ".ck-*"))
	if len(left) > 0 {
		t.Errorf("temp files are left: %v", left)
	}
	// Windows has no Unix modes: Stat always reports 0666 for a file there.
	if fi, err := os.Stat(dest); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Errorf("mode of the real file = %v, %v; want 0600 kept", fi.Mode().Perm(), err)
	}
	// A second run must find the block and add nothing, so install is safe to
	// repeat.
	p2 := w.detect(Zsh, "")
	if p2.Changes {
		t.Error("a second run wants to change the real file again")
	}
}

func TestInstallThroughALinkWithNoYesChangesNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "linux")
	dest := w.write("dotfiles/zshrc", "export A=1\n")
	linkTo(t, dest, w.path(".zshrc"))

	p := apply(t, w, Zsh, "", false) // no yes, so ThroughLink is false

	if got := w.read(dest); got != "export A=1\n" {
		t.Errorf("real file = %q, want it untouched", got)
	}
	if !isLink(w.path(".zshrc")) || !w.exists(p.ShellFile) {
		t.Error("the link changed, or the shell file is missing")
	}
	if !strings.Contains(p.Summary(), "a link to "+p.Real) {
		t.Errorf("the summary does not name the real file:\n%s", p.Summary())
	}
}

func TestInstallFollowsAChainOfLinks(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "linux")
	dest := w.write("dotfiles/dest-zshrc", "export A=1\n")
	linkTo(t, dest, w.path("dotfiles", "middle"))
	linkTo(t, w.path("dotfiles", "middle"), w.path(".zshrc"))

	p := w.detect(Zsh, "")
	if !p.Editable {
		t.Fatalf("Editable = false (%s)", p.NoEdit)
	}
	wantReal, _ := filepath.EvalSymlinks(dest)
	if p.Real != wantReal {
		t.Errorf("Real = %q, want the end of the chain %q", p.Real, wantReal)
	}
	p.ThroughLink = true
	if err := p.Apply(t.Context(), Content(Zsh, ContentOptions{}), false); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(w.read(dest), MarkerStart) {
		t.Error("the end of the chain has no block")
	}
	if !isLink(w.path(".zshrc")) || !isLink(w.path("dotfiles", "middle")) {
		t.Error("a link of the chain is now a plain file")
	}
}

// A yes does not make a link editable when the real file is not one that
// `ck` may edit.
func TestInstallThroughALinkThatCkMayNotEditChangesNothing(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// setup makes the link. It returns the file that must stay as it is
		// (empty when no file may exist) and the Env for the detection.
		setup  func(t *testing.T, w *world) (realFile string, env Env)
		reason string // text that NoEdit must hold
	}{
		{"a link that points nowhere", func(t *testing.T, w *world) (string, Env) {
			linkTo(t, w.path("dotfiles", "missing"), w.path(".zshrc"))
			return "", w.Env()
		}, "does not exist"},
		{"a file that cannot be written", func(t *testing.T, w *world) (string, Env) {
			if os.Geteuid() == 0 {
				t.Skip("root can write any file")
			}
			dest := w.write("dotfiles/zshrc", "export A=1\n")
			if err := os.Chmod(dest, 0o400); err != nil {
				t.Fatal(err)
			}
			linkTo(t, dest, w.path(".zshrc"))
			return dest, w.Env()
		}, "cannot write"},
		{"a file in the Nix store", func(t *testing.T, w *world) (string, Env) {
			store := w.path("nix", "store")
			dest := w.write("nix/store/abc-home-files/.zshrc", "export A=1\n")
			linkTo(t, dest, w.path(".zshrc"))
			env := w.Env()
			env.NixStore, _ = filepath.EvalSymlinks(store)
			return dest, env
		}, "Nix"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, "linux")
			realFile, env := tt.setup(t, w)

			p, err := Detect(t.Context(), env, Zsh, "")
			if err != nil {
				t.Fatal(err)
			}
			p.ThroughLink = true // a yes must not matter for this file
			if p.Editable || !strings.Contains(p.NoEdit, tt.reason) {
				t.Fatalf("Editable = %v, NoEdit = %q, want a reason with %q", p.Editable, p.NoEdit, tt.reason)
			}
			if err := p.Apply(t.Context(), Content(Zsh, ContentOptions{}), false); err != nil {
				t.Fatal(err)
			}

			if realFile == "" {
				if w.exists(w.path("dotfiles", "missing")) {
					t.Error("ck made the missing file")
				}
			} else if got := w.read(realFile); got != "export A=1\n" {
				t.Errorf("real file = %q", got)
			}
			if !isLink(w.path(".zshrc")) {
				t.Error("the link changed")
			}
		})
	}
}

func TestInstallOnALinkThatHasTheBlockNeedsNoQuestion(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "linux")
	probe := w.detect(Zsh, "")
	dest := w.write("dotfiles/zshrc", "export A=1\n"+probe.Block)
	linkTo(t, dest, w.path(".zshrc"))

	p := w.detect(Zsh, "")

	if !p.Symlink || p.Changes {
		t.Errorf("Symlink = %v, Changes = %v, want a link with nothing to change", p.Symlink, p.Changes)
	}
}

func TestUninstallRemovesTheBlockALineWithNoMarkersAndAnOldBlock(t *testing.T) {
	t.Parallel()
	const line = `[ -f "$HOME/.config/cloudkit/shell/ck.zsh" ] && source "$HOME/.config/cloudkit/shell/ck.zsh"`
	tests := []struct {
		name, rc string
	}{
		{"block", "export A=1\n" + MarkerStart + "\n" + line + "\n" + MarkerEnd + "\nexport B=2\n"},
		{"line with no markers", "export A=1\n" + line + "\nexport B=2\n"},
		{"tilde and dot", "export A=1\n. ~/.config/cloudkit/shell/ck.zsh\nexport B=2\n"},
		{"old block", "export A=1\n# >>> ck >>>\n" + line + "\n# <<< ck <<<\nexport B=2\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, "linux")
			w.write(".zshrc", tt.rc)
			w.write(".config/cloudkit/shell/ck.zsh", "# file\n")

			r, err := FindInstalled(t.Context(), w.Env(), Zsh, "")
			if err != nil {
				t.Fatal(err)
			}
			if len(r.Targets) != 1 || !r.HasFile {
				t.Fatalf("Removal = %+v", r)
			}
			if err := r.Apply(t.Context()); err != nil {
				t.Fatal(err)
			}

			if got := w.read(w.path(".zshrc")); got != "export A=1\nexport B=2\n" {
				t.Errorf(".zshrc = %q", got)
			}
			if w.exists(w.path(".config/cloudkit/shell/ck.zsh")) {
				t.Error("the shell file is left")
			}
		})
	}
}

func TestUninstallThroughALinkEditsTheRealFileOnlyAfterAYes(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "linux")
	probe := w.detect(Zsh, "")
	dest := w.write("dotfiles/zshrc", "export A=1\n"+probe.Block)
	linkTo(t, dest, w.path(".zshrc"))

	r, err := FindInstalled(t.Context(), w.Env(), Zsh, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Targets) != 1 || !r.Targets[0].Symlink || !r.Targets[0].Editable {
		t.Fatalf("Targets = %+v, want one link that ck may edit", r.Targets)
	}
	if err := r.Apply(t.Context()); err != nil { // Through is not set, so no link is edited
		t.Fatal(err)
	}
	if !strings.Contains(w.read(dest), MarkerStart) {
		t.Fatal("uninstall edited the real file with no yes")
	}

	r.Targets[0].Through = true
	if err := r.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}

	if got := w.read(dest); got != "export A=1\n" {
		t.Errorf("real file = %q", got)
	}
	if !isLink(w.path(".zshrc")) {
		t.Error("the link is gone")
	}
}

func TestUninstallThroughALineWithNoMarkersInALink(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "linux")
	dest := w.write("dotfiles/zshrc", "export A=1\nsource ~/.config/cloudkit/shell/ck.zsh\n")
	linkTo(t, dest, w.path(".zshrc"))

	r, err := FindInstalled(t.Context(), w.Env(), Zsh, "")
	if err != nil {
		t.Fatal(err)
	}
	r.Targets[0].Through = true
	if err := r.Apply(t.Context()); err != nil {
		t.Fatal(err)
	}

	if got := w.read(dest); got != "export A=1\n" {
		t.Errorf("real file = %q", got)
	}
}

func TestUninstallFindsNoLineToRemove(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		setup func(t *testing.T, w *world)
	}{
		{"a line in a comment", func(_ *testing.T, w *world) {
			w.write(".zshrc", "# source ~/.config/cloudkit/shell/ck.zsh\n")
		}},
		// A link that points nowhere holds no line, so uninstall has nothing to
		// remove.
		{"a link that points nowhere", func(t *testing.T, w *world) {
			linkTo(t, w.path("dotfiles", "missing"), w.path(".zshrc"))
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, "linux")
			tt.setup(t, w)

			r, err := FindInstalled(t.Context(), w.Env(), Zsh, "")
			if err != nil {
				t.Fatal(err)
			}
			if len(r.Targets) != 0 {
				t.Errorf("Targets = %+v, want none", r.Targets)
			}
		})
	}
}

func TestCheckLineRowAcceptsALineWithNoMarkers(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "linux")
	w.write(".zshrc", "source ~/.config/cloudkit/shell/ck.zsh\n")
	w.env["SHELL"] = "/bin/zsh"

	var line CheckResult
	for _, r := range Check(t.Context(), w.Env(), "1.2.3", testCompletion) {
		if r.Name == "line" {
			line = r
		}
	}

	if line.Result != ui.ResultOK || line.Detail != w.path(".zshrc") {
		t.Errorf("line row = %+v", line)
	}
}

// A drop-in target that is a link, or that sits in a folder that is a link,
// needs the same yes as a linked startup file.
func TestInstallInALinkedDropInAsksBeforeItWritesThroughTheLink(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		shell string
		// setup makes the link. It returns the folder of the drop-in file as
		// `ck` sees it, and the real folder behind it.
		setup func(w *world) (dropIn, realDir string)
	}{
		{"zshrc.d folder is a link", Zsh, func(w *world) (string, string) {
			w.write(".zshrc", "for f in ~/.zshrc.d/*; do source $f; done\n")
			realDir := w.path("dotfiles", "zshrc.d")
			if err := os.MkdirAll(realDir, 0o750); err != nil {
				t.Fatal(err)
			}
			linkTo(t, realDir, w.path(".zshrc.d"))
			return w.path(".zshrc.d", "ck.zsh"), realDir
		}},
		{"zshrc.d file is a link", Zsh, func(w *world) (string, string) {
			w.write(".zshrc", "for f in ~/.zshrc.d/*; do source $f; done\n")
			dest := w.write("dotfiles/ck.zsh", "# mine\n")
			linkTo(t, dest, w.path(".zshrc.d", "ck.zsh"))
			return w.path(".zshrc.d", "ck.zsh"), filepath.Dir(dest)
		}},
		{"Oh My Zsh custom folder is a link", Zsh, func(w *world) (string, string) {
			realDir := w.path("dotfiles", "omz-custom")
			if err := os.MkdirAll(realDir, 0o750); err != nil {
				t.Fatal(err)
			}
			linkTo(t, realDir, w.path("omz-custom"))
			w.env["ZSH_CUSTOM"] = w.path("omz-custom")
			return w.path("omz-custom", "ck.zsh"), realDir
		}},
		{"bashrc.d folder is a link", Bash, func(w *world) (string, string) {
			w.write(".bashrc", "for f in ~/.bashrc.d/*; do . \"$f\"; done\n")
			realDir := w.path("dotfiles", "bashrc.d")
			if err := os.MkdirAll(realDir, 0o750); err != nil {
				t.Fatal(err)
			}
			linkTo(t, realDir, w.path(".bashrc.d"))
			return w.path(".bashrc.d", "ck.bash"), realDir
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, "linux")
			dropIn, realDir := tt.setup(w)
			realFile := filepath.Join(realDir, filepath.Base(dropIn))
			before := ""
			if w.exists(realFile) {
				before = w.read(realFile)
			}

			p := w.detect(tt.shell, "")
			if p.Target != dropIn || !p.Symlink || !p.Editable || !p.Changes {
				t.Fatalf("Target = %q, Symlink = %v, Editable = %v (%s), Changes = %v; want the drop-in %q as an editable link",
					p.Target, p.Symlink, p.Editable, p.NoEdit, p.Changes, dropIn)
			}
			content := Content(tt.shell, ContentOptions{Version: "1.2.3"})

			// Without a yes, the real file must stay as it is.
			if err := p.Apply(t.Context(), content, false); err != nil {
				t.Fatal(err)
			}
			after := ""
			if w.exists(realFile) {
				after = w.read(realFile)
			}
			if after != before {
				t.Errorf("without a yes the real file changed: %q, was %q", after, before)
			}

			// With a yes, the block goes in the real file and the link stays a
			// link.
			p.ThroughLink = true
			if err := p.Apply(t.Context(), content, false); err != nil {
				t.Fatal(err)
			}
			if got := w.read(realFile); !strings.Contains(got, p.Block) || !strings.HasPrefix(got, before) {
				t.Errorf("real file = %q, want %q and the block", got, before)
			}
			linkPath := dropIn
			if isLink(filepath.Dir(dropIn)) {
				linkPath = filepath.Dir(dropIn)
			}
			if !isLink(linkPath) {
				t.Errorf("%s is no longer a link", linkPath)
			}
		})
	}
}

// Each function that does file work must stop at a cancelled context before
// it writes.
func TestFunctionsStopWhenTheContextIsDone(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "linux")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	plan := w.detect(Zsh, "")
	tests := []struct {
		name string
		run  func() error
	}{
		{"Detect", func() error { _, err := Detect(ctx, w.Env(), Zsh, ""); return err }},
		{"Install", func() error { _, err := Install(ctx, w.Env(), Zsh, InstallOptions{}); return err }},
		{"Apply", func() error { return plan.Apply(ctx, "x", false) }},
		{"FindInstalled", func() error { _, err := FindInstalled(ctx, w.Env(), Zsh, ""); return err }},
		{"Removal.Apply", func() error { return Removal{ShellFile: plan.ShellFile}.Apply(ctx) }},
		{"Refresh", func() error { _, err := Refresh(ctx, w.Env(), "1.2.3", nil); return err }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.run(); !errors.Is(err, context.Canceled) {
				t.Errorf("err = %v, want context.Canceled", err)
			}
		})
	}
	if w.exists(plan.ShellFile) || w.exists(plan.Target) {
		t.Error("a function wrote a file after its context was done")
	}
}
