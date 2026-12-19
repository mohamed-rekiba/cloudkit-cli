package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// railDeps builds a color terminal where every question gets the same answer.
func railDeps(t *testing.T, width int, answer bool, questions *[]string) (Deps, string) {
	t.Helper()
	deps, home := shellDeps(t, nil)
	deps.Terminal = true
	deps.Color = true
	deps.ErrColor = true
	deps.Width = func() int { return width }
	deps.Answer = func(_ context.Context, q string) (bool, error) {
		if questions != nil {
			*questions = append(*questions, q)
		}
		return answer, nil
	}
	return deps, home
}

func TestShellInstallScreenOnTheRail(t *testing.T) {
	t.Parallel()
	deps, _ := railDeps(t, 100, true, nil)

	code, out, errOut := runCLI(t, deps, "shell", "install")

	if code != 0 || out != "" {
		t.Fatalf("code = %d, stdout = %q, stderr = %q", code, out, errOut)
	}
	want := `╭ shell install  zsh
│
│ ● ck will do this
│     write   ~/.config/cloudkit/shell/ck.zsh
│     add     the line that loads it, to ~/.zshrc
│ ✔ Write the shell file and the line? Yes
│ ✔ Wrote ~/.config/cloudkit/shell/ck.zsh
│ ✔ Added the line to ~/.zshrc
╰ ✔ done · next: source ~/.config/cloudkit/shell/ck.zsh
`
	if got := ansiCode.ReplaceAllString(errOut, ""); got != want {
		t.Errorf("screen =\n%s\nwant\n%s", got, want)
	}
}

func TestShellInstallScreenFitsTheWidth(t *testing.T) {
	t.Parallel()
	for _, width := range []int{60, 100, 120} {
		t.Run(fmt.Sprintf("width %d", width), func(t *testing.T) {
			t.Parallel()
			deps, _ := railDeps(t, width, true, nil)

			code, _, errOut := runCLI(t, deps, "shell", "install")

			if code != 0 {
				t.Fatalf("code = %d, stderr = %q", code, errOut)
			}
			for _, line := range strings.Split(ansiCode.ReplaceAllString(errOut, ""), "\n") {
				if w := ansi.StringWidth(line); w > width-1 {
					t.Errorf("a line is %d columns wide: %q", w, line)
				}
			}
		})
	}
}

func TestShellInstallScreenWhenALineLoadsTheFileAlready(t *testing.T) {
	t.Parallel()
	deps, home := railDeps(t, 100, true, nil)
	if err := os.WriteFile(filepath.Join(home, ".zshrc"), []byte(". ~/.config/cloudkit/shell/ck.zsh\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	code, _, errOut := runCLI(t, deps, "shell", "install")

	text := ansiCode.ReplaceAllString(errOut, "")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	for _, want := range []string{"keep    the line in ~/.zshrc that loads it", "│ ✔ Write the shell file? Yes", "A line in ~/.zshrc loads it already"} {
		if !strings.Contains(text, want) {
			t.Errorf("screen lacks %q:\n%s", want, text)
		}
	}
	if got := readFile(t, filepath.Join(home, ".zshrc")); got != ". ~/.config/cloudkit/shell/ck.zsh\n" {
		t.Errorf(".zshrc = %q, want it untouched", got)
	}
}

func TestShellInstallAnswerNoStopsTheRail(t *testing.T) {
	t.Parallel()
	deps, home := railDeps(t, 100, false, nil)

	code, _, errOut := runCLI(t, deps, "shell", "install")

	if code != 1 || fileExists(filepath.Join(home, ".zshrc")) {
		t.Errorf("code = %d, wrote = %v", code, fileExists(filepath.Join(home, ".zshrc")))
	}
	if text := ansiCode.ReplaceAllString(errOut, ""); !strings.Contains(text, "stopped: you answered no") || !strings.HasPrefix(text, "╭ shell install") {
		t.Errorf("stderr = %q", text)
	}
}

func linkedRC(t *testing.T, home string) string {
	t.Helper()
	dest := filepath.Join(home, "dotfiles", "zshrc")
	if err := os.MkdirAll(filepath.Dir(dest), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, []byte("export A=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dest, filepath.Join(home, ".zshrc")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	return dest
}

func TestShellInstallThroughALinkAsksAndTheLinkStaysALink(t *testing.T) {
	t.Parallel()
	var questions []string
	deps, home := railDeps(t, 100, true, &questions)
	dest := linkedRC(t, home)

	code, out, errOut := runCLI(t, deps, "shell", "install")

	if code != 0 || out != "" {
		t.Fatalf("code = %d, stdout = %q, stderr = %q", code, out, errOut)
	}
	if len(questions) != 2 || !strings.Contains(questions[1], "`.zshrc` is a link to `~/dotfiles/zshrc`") || !strings.HasSuffix(questions[1], "Add the ck line there?") {
		t.Errorf("questions = %q, want the link question second, naming the link and the real file", questions)
	}
	if got := readFile(t, dest); !strings.Contains(got, "# >>> Cloud Kit >>>") {
		t.Errorf("real file = %q", got)
	}
	if fi, err := os.Lstat(filepath.Join(home, ".zshrc")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Error(".zshrc is not a link any more")
	}
}

func TestShellInstallThroughALinkWithNoLeavesTheLinkAndPrintsTheBlock(t *testing.T) {
	t.Parallel()
	deps, home := railDeps(t, 100, true, nil)
	dest := linkedRC(t, home)
	answers := 0
	deps.Answer = func(context.Context, string) (bool, error) { answers++; return answers == 1, nil } // the first answer is yes, the second is no

	code, out, errOut := runCLI(t, deps, "shell", "install")

	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	if got := readFile(t, dest); got != "export A=1\n" {
		t.Errorf("real file = %q, want it untouched", got)
	}
	if !strings.Contains(out, "# >>> Cloud Kit >>>") || !strings.Contains(ansiCode.ReplaceAllString(errOut, ""), "▲ ") {
		t.Errorf("stdout = %q, stderr = %q; want the block and a warning", out, errOut)
	}
	if !fileExists(filepath.Join(home, ".config", "cloudkit", "shell", "ck.zsh")) {
		t.Error("the shell file was not written")
	}
}

// --yes answers every question of install, also the one about a linked file.
func TestShellInstallYesEditsThroughALinkAndKeepsTheLink(t *testing.T) {
	t.Parallel()
	deps, home := shellDeps(t, nil)
	dest := linkedRC(t, home)

	code, _, errOut := runCLI(t, deps, "shell", "install", "--yes")

	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	got := readFile(t, dest)
	if !strings.HasPrefix(got, "export A=1\n") || strings.Count(got, "# >>> Cloud Kit >>>") != 1 {
		t.Errorf("real file = %q, want the old text and one block", got)
	}
	if fi, err := os.Lstat(filepath.Join(home, ".zshrc")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Error(".zshrc is not a link any more")
	}
}

// ck leaves a link alone when the real file does not qualify, and prints the
// block. A yes does not change that.
func TestShellInstallLeavesALinkThatCkMayNotEditAlone(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		setup func(t *testing.T, home string) (realFile string) // returns the real file, or "" for none
		args  []string
		want  string // text that stderr must hold
	}{
		{"a read-only file, with --yes", func(t *testing.T, home string) string {
			dest := linkedRC(t, home)
			if err := os.Chmod(dest, 0o400); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(dest, 0o600) })
			return dest
		}, []string{"--yes"}, ""},
		{"a link to a missing file, with a yes to the question", func(t *testing.T, home string) string {
			if err := os.Symlink(filepath.Join(home, "gone"), filepath.Join(home, ".zshrc")); err != nil {
				t.Skipf("no symlinks here: %v", err)
			}
			return ""
		}, nil, "does not exist"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			deps, home := railDeps(t, 100, true, nil)
			realFile := tt.setup(t, home)

			code, out, errOut := runCLI(t, deps, append([]string{"shell", "install"}, tt.args...)...)

			if code != 0 {
				t.Fatalf("code = %d, stderr = %q", code, errOut)
			}
			if !strings.Contains(out, "# >>> Cloud Kit >>>") || !strings.Contains(errOut, tt.want) {
				t.Errorf("stdout = %q, stderr = %q; want the block and %q", out, errOut, tt.want)
			}
			if realFile != "" && readFile(t, realFile) != "export A=1\n" {
				t.Error("ck changed the read-only file")
			}
		})
	}
}

func TestShellUninstallScreenOnTheRail(t *testing.T) {
	t.Parallel()
	deps, home := railDeps(t, 100, true, nil)
	if code, _, errOut := runCLI(t, deps, "shell", "install"); code != 0 {
		t.Fatal(errOut)
	}

	code, _, errOut := runCLI(t, deps, "shell", "uninstall")

	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	want := `╭ shell uninstall  zsh
│
│ ● ck will do this
│     remove  the ck line from ~/.zshrc
│     delete  ~/.config/cloudkit/shell/ck.zsh
│ ✔ Remove ck from your shell? Yes
│ ✔ Removed the ck line from ~/.zshrc
│ ✔ Deleted ~/.config/cloudkit/shell/ck.zsh
╰ ✔ done: open a new shell to finish
`
	if got := ansiCode.ReplaceAllString(errOut, ""); got != want {
		t.Errorf("screen =\n%s\nwant\n%s", got, want)
	}
	if strings.Contains(readFile(t, filepath.Join(home, ".zshrc")), "Cloud Kit") {
		t.Error("the block is left")
	}
}

func TestShellUninstallRemovesALineWithNoMarkers(t *testing.T) {
	t.Parallel()
	deps, home := shellDeps(t, nil)
	rc := filepath.Join(home, ".zshrc")
	if err := os.WriteFile(rc, []byte("export A=1\nsource ~/.config/cloudkit/shell/ck.zsh\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if code, _, errOut := runCLI(t, deps, "shell", "uninstall", "--yes"); code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}

	if got := readFile(t, rc); got != "export A=1\n" {
		t.Errorf(".zshrc = %q", got)
	}
}

func TestShellUninstallThroughALinkAsksAndKeepsTheLink(t *testing.T) {
	t.Parallel()
	var questions []string
	deps, home := railDeps(t, 100, true, &questions)
	dest := linkedRC(t, home)
	if err := os.WriteFile(dest, []byte("export A=1\nsource ~/.config/cloudkit/shell/ck.zsh\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	code, _, errOut := runCLI(t, deps, "shell", "uninstall")

	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	if len(questions) != 2 || !strings.HasSuffix(questions[1], "Remove the ck line there?") {
		t.Errorf("questions = %q", questions)
	}
	if got := readFile(t, dest); got != "export A=1\n" {
		t.Errorf("real file = %q", got)
	}
	if fi, err := os.Lstat(filepath.Join(home, ".zshrc")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Error(".zshrc is not a link any more")
	}
}

// --yes also answers the question of uninstall for a linked file.
func TestShellUninstallYesRemovesTheLineThroughALink(t *testing.T) {
	t.Parallel()
	deps, home := shellDeps(t, nil)
	dest := linkedRC(t, home)
	if err := os.WriteFile(dest, []byte("export A=1\nsource ~/.config/cloudkit/shell/ck.zsh\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	code, _, errOut := runCLI(t, deps, "shell", "uninstall", "--yes")

	if code != 0 || readFile(t, dest) != "export A=1\n" {
		t.Errorf("code = %d, dest = %q, stderr = %q", code, readFile(t, dest), errOut)
	}
	if fi, err := os.Lstat(filepath.Join(home, ".zshrc")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Error(".zshrc is not a link any more")
	}
}

func TestShellUninstallWithNothingToRemoveIsAShortRail(t *testing.T) {
	t.Parallel()
	deps, _ := railDeps(t, 100, true, nil)

	code, _, errOut := runCLI(t, deps, "shell", "uninstall")

	want := "╭ shell uninstall  zsh\n│\n│ ● ck is not loaded by a shell file. Nothing to remove.\n╰\n"
	if got := ansiCode.ReplaceAllString(errOut, ""); code != 0 || got != want {
		t.Errorf("code = %d, screen =\n%s\nwant\n%s", code, got, want)
	}
}

// linkedDropInFolder makes ~/.zshrc load ~/.zshrc.d, and makes ~/.zshrc.d a link
// to a folder outside HOME. It returns that real folder.
func linkedDropInFolder(t *testing.T, home string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(home, ".zshrc"), []byte("for f in ~/.zshrc.d/*; do source $f; done\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	realDir := filepath.Join(home, "dotfiles", "zshrc.d")
	if err := os.MkdirAll(realDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realDir, filepath.Join(home, ".zshrc.d")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	return realDir
}

func TestShellInstallInALinkedDropInFolderAsksAboutTheLink(t *testing.T) {
	t.Parallel()
	var questions []string
	deps, home := railDeps(t, 100, true, &questions)
	realDir := linkedDropInFolder(t, home)

	code, _, errOut := runCLI(t, deps, "shell", "install")

	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	if len(questions) != 2 || !strings.Contains(questions[1], "`.zshrc.d` is a link to `~/dotfiles/zshrc.d`") {
		t.Errorf("questions = %q, want the link question second, naming the folder link", questions)
	}
	if got := readFile(t, filepath.Join(realDir, "ck.zsh")); !strings.Contains(got, "# >>> Cloud Kit >>>") {
		t.Errorf("drop-in in the real folder = %q", got)
	}
}

func TestShellInstallAnswerNoLeavesALinkedDropInFolderAlone(t *testing.T) {
	t.Parallel()
	deps, home := railDeps(t, 100, true, nil)
	realDir := linkedDropInFolder(t, home)
	answers := 0
	deps.Answer = func(context.Context, string) (bool, error) { answers++; return answers == 1, nil } // the first answer is yes, the second is no

	code, out, errOut := runCLI(t, deps, "shell", "install")

	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	if fileExists(filepath.Join(realDir, "ck.zsh")) {
		t.Error("ck wrote through the link after a no")
	}
	if !strings.Contains(out, "# >>> Cloud Kit >>>") {
		t.Errorf("stdout = %q, want the block to add by hand", out)
	}
}

func TestShellInstallYesWritesThroughALinkedDropInFolder(t *testing.T) {
	t.Parallel()
	deps, home := shellDeps(t, nil)
	realDir := linkedDropInFolder(t, home)

	code, _, errOut := runCLI(t, deps, "shell", "install", "--yes")

	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	if got := readFile(t, filepath.Join(realDir, "ck.zsh")); !strings.Contains(got, "# >>> Cloud Kit >>>") {
		t.Errorf("drop-in in the real folder = %q", got)
	}
	if fi, err := os.Lstat(filepath.Join(home, ".zshrc.d")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Error(".zshrc.d is not a link any more")
	}
}
