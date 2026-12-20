package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/plugin"
)

func TestShellInstallExplainActsAsPrint(t *testing.T) {
	t.Parallel()
	deps, home := shellDeps(t, nil)

	code, out, errOut := runCLI(t, deps, "shell", "install", "--explain")

	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	if !strings.Contains(out, filepath.Join(home, ".zshrc")) {
		t.Errorf("stdout lacks the target:\n%s", out)
	}
	if fileExists(filepath.Join(home, ".zshrc")) || fileExists(filepath.Join(home, ".config")) {
		t.Error("--explain wrote a file")
	}
}

func TestShellUninstallExplainShowsThePlanAndRemovesNothing(t *testing.T) {
	t.Parallel()
	deps, home := shellDeps(t, nil)
	if code, _, errOut := runCLI(t, deps, "shell", "install", "--yes"); code != 0 {
		t.Fatal(errOut)
	}

	code, _, errOut := runCLI(t, deps, "shell", "uninstall", "--explain")

	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	if !strings.Contains(errOut, "Remove the ck line from") {
		t.Errorf("stderr lacks the plan:\n%s", errOut)
	}
	if !strings.Contains(readFile(t, filepath.Join(home, ".zshrc")), "# >>> Cloud Kit >>>") {
		t.Error("uninstall removed the line")
	}
}

func TestPluginAddExplainCopiesAndStartsNothing(t *testing.T) {
	deps, dir := pluginDeps(t)

	code, _, errOut := runCLI(t, deps, "plugin", "add", "--explain", program(t, "fake", "fake"))

	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !strings.Contains(errOut, "would copy "+plugin.FileName("fake")+" to") {
		t.Errorf("stderr lacks the plan:\n%s", errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, plugin.FileName("fake"))); err == nil {
		t.Error("the program was copied")
	}
	if list := listPlugins(t, deps); len(list) != 0 {
		t.Errorf("plugin ls = %+v, want none", list)
	}
}

func TestPluginRmExplainDeletesNothing(t *testing.T) {
	deps, dir := pluginDeps(t)
	addFake(t, deps)

	code, _, errOut := runCLI(t, deps, "plugin", "rm", "--explain", "fake")

	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !strings.Contains(errOut, "would delete the program "+plugin.FileName("fake")+" and the SHA-256 of fake") {
		t.Errorf("stderr lacks the plan:\n%s", errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, plugin.FileName("fake"))); err != nil {
		t.Errorf("the program is gone: %v", err)
	}
}

func TestUpdateExplainNamesTheReleaseAndReplacesNothing(t *testing.T) {
	t.Parallel()
	f := newFakeRelease(t, nil)
	exe := installedBinary(t)
	before := fileText(t, exe)

	code, out, errOut := runCLI(t, updateDeps(f, exe, "1.0.0"), "update", "--explain")

	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	if fileText(t, exe) != before {
		t.Error("the binary was replaced")
	}
	resolved, err := filepath.EvalSymlinks(exe)
	if err != nil {
		t.Fatal(err)
	}
	if want := "would fetch ck 1.2.3"; !strings.Contains(errOut, want) || !strings.Contains(errOut, "replace "+resolved) {
		t.Errorf("stderr = %q, want %q and the path", errOut, want)
	}
	if out != "" {
		t.Errorf("stdout = %q, want nothing", out)
	}
}

func TestDoctorFixExplainMakesNoFix(t *testing.T) {
	t.Parallel()
	deps := withShell(t, badTokenDeps(), false)
	home := deps.Getenv("HOME")

	_, _, errOut := runCLI(t, deps, "doctor", "--fix", "--yes", "--explain")

	if fileExists(filepath.Join(home, ".zshrc")) {
		t.Errorf("doctor --fix --explain wrote .zshrc:\n%s", errOut)
	}
	if strings.Contains(errOut, "Fixed:") {
		t.Errorf("stderr = %q, want no fix", errOut)
	}
}
