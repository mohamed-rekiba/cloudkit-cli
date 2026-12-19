package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/app/apptest"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job/jobtest"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/plugin"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

// pluginDeps points the plugins folder at a temp folder and removes the built-in
// clouds, so only plugins load.
func pluginDeps(t *testing.T) (Deps, string) {
	t.Helper()
	data := t.TempDir()
	env := map[string]string{"XDG_DATA_HOME": data, "HOME": t.TempDir()}
	return Deps{
		Deps:   app.Deps{Getenv: func(k string) string { return env[k] }},
		Clouds: func(f *app.Factory) []Cloud { return pluginClouds(f) },
	}, filepath.Join(data, "cloudkit", "plugins")
}

// program copies a built test plugin to a file that carries the plugin name.
func program(t *testing.T, built, name string) string {
	t.Helper()
	data, err := os.ReadFile(pluginPrograms[built])
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), plugin.FileName(name))
	if err := os.WriteFile(path, data, 0o700); err != nil { //nolint:gosec // G306: the plugin must run
		t.Fatal(err)
	}
	return path
}

func addFake(t *testing.T, deps Deps) {
	t.Helper()
	if code, _, errOut := runCLI(t, deps, "plugin", "add", "--yes", program(t, "fake", "fake")); code != 0 {
		t.Fatalf("plugin add: exit %d: %s", code, errOut)
	}
}

func listPlugins(t *testing.T, deps Deps) []pluginInfo {
	t.Helper()
	code, out, errOut := runCLI(t, deps, "plugin", "ls", "-o", "json")
	if code != 0 {
		t.Fatalf("plugin ls: exit %d: %s", code, errOut)
	}
	var list []pluginInfo
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		t.Fatalf("plugin ls -o json: %v\n%s", err, out)
	}
	return list
}

func TestPluginAddCopiesTheProgramAndSavesTheSum(t *testing.T) {
	deps, dir := pluginDeps(t)
	src := program(t, "fake", "fake")
	sum, err := plugin.FileSum(t.Context(), src)
	if err != nil {
		t.Fatal(err)
	}

	code, _, errOut := runCLI(t, deps, "plugin", "add", "--yes", src)

	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	for _, want := range []string{"Copied the program to", "Saved the SHA-256 in plugins.json", "The plugin answers with protocol 1"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr lacks %q:\n%s", want, errOut)
		}
	}
	if got, err := plugin.FileSum(t.Context(), filepath.Join(dir, plugin.FileName("fake"))); err != nil || got != sum {
		t.Errorf("the copy has the sum %q, %v, want %q", got, err, sum)
	}
	list := listPlugins(t, deps)
	if len(list) != 1 || list[0].Name != "fake" || list[0].SHA256 != sum || list[0].State != plugin.StateOK || list[0].Protocol != 1 || list[0].Version != "0.1.0" {
		t.Errorf("plugin ls = %+v", list)
	}
}

func TestPluginAddAsksFirstAndAnswersNoByDefault(t *testing.T) {
	deps, dir := pluginDeps(t)
	src := program(t, "fake", "fake")

	// Without a terminal or --yes, ck cannot ask, so it installs nothing.
	code, _, errOut := runCLI(t, deps, "plugin", "add", src)
	if code == 0 || !strings.Contains(errOut, "Pass --yes") {
		t.Errorf("without a terminal: exit %d, stderr %q", code, errOut)
	}

	// A no installs nothing.
	deps.Terminal = true
	var asked string
	deps.Answer = func(_ context.Context, q string) (bool, error) { asked = q; return false, nil }
	code, _, errOut = runCLI(t, deps, "plugin", "add", src)
	if code == 0 || !strings.Contains(errOut, "you answered no") {
		t.Errorf("answer no: exit %d, stderr %q", code, errOut)
	}
	if !strings.Contains(asked, "ck-cloud-fake") || !strings.Contains(asked, "SHA-256") {
		t.Errorf("the question = %q, want the file and the sum", asked)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("the plugins folder exists after an answer of no")
	}
}

func TestPluginAddRemovesAProgramThatFailsTheHandshake(t *testing.T) {
	deps, dir := pluginDeps(t)

	code, _, errOut := runCLI(t, deps, "plugin", "add", "--yes", program(t, "old", "fake"))

	if code == 0 || !strings.Contains(errOut, "protocol") || !strings.Contains(errOut, "Build the plugin against this version of ck") {
		t.Errorf("exit %d, stderr %q: want the protocol error with the fix", code, errOut)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		for _, f := range left {
			if f.Name() != plugin.IndexFile {
				t.Errorf("the folder keeps %s after a failed add", f.Name())
			}
		}
	}
	if list := listPlugins(t, deps); len(list) != 0 {
		t.Errorf("plugin ls = %+v, want none", list)
	}
}

func TestPluginAddRefusesABadNameAndADoubleAdd(t *testing.T) {
	deps, _ := pluginDeps(t)
	bad := filepath.Join(t.TempDir(), "my-cloud")
	if err := os.WriteFile(bad, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runCLI(t, deps, "plugin", "add", "--yes", bad); code == 0 || !strings.Contains(errOut, "must be named ck-cloud-<name>") {
		t.Errorf("bad name: exit %d, stderr %q", code, errOut)
	}
	if code, _, errOut := runCLI(t, deps, "plugin", "add", "--yes", filepath.Join(t.TempDir(), "ck-cloud-aws")); code == 0 || !strings.Contains(errOut, "is a command of ck") {
		t.Errorf("reserved name: exit %d, stderr %q", code, errOut)
	}
	addFake(t, deps)
	code, _, errOut := runCLI(t, deps, "plugin", "add", "--yes", program(t, "fake", "fake"))
	if code == 0 || !strings.Contains(errOut, "already added") || !strings.Contains(errOut, "ck plugin rm fake") {
		t.Errorf("double add: exit %d, stderr %q", code, errOut)
	}
}

func TestPluginLsShowsAChangedProgramAndEmptyList(t *testing.T) {
	deps, dir := pluginDeps(t)

	code, out, errOut := runCLI(t, deps, "plugin", "ls")
	if code != 0 || !strings.Contains(errOut, "No plugin") || !strings.Contains(errOut, "ck plugin add <file>") {
		t.Errorf("empty: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	if _, out, _ := runCLI(t, deps, "plugin", "ls", "-o", "json"); strings.TrimSpace(out) != "[]" {
		t.Errorf("empty -o json = %q, want []", out)
	}

	addFake(t, deps)
	code, out, _ = runCLI(t, deps, "plugin", "ls")
	if code != 0 || !strings.Contains(out, "NAME") || !strings.Contains(out, "fake") || !strings.Contains(out, "ok") {
		t.Errorf("ls: exit %d, stdout %q", code, out)
	}

	f, err := os.OpenFile(filepath.Join(dir, plugin.FileName("fake")), os.O_APPEND|os.O_WRONLY, 0) //nolint:gosec // G304: a path in a temp folder
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("x")
	_ = f.Close()
	code, out, errOut = runCLI(t, deps, "plugin", "ls")
	if code != 0 || !strings.Contains(out, plugin.StateChanged) || !strings.Contains(errOut, "ck plugin rm fake") {
		t.Errorf("changed: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestPluginRmDeletesTheProgramAndTheSum(t *testing.T) {
	deps, dir := pluginDeps(t)
	addFake(t, deps)

	code, _, errOut := runCLI(t, deps, "plugin", "rm", "--yes", "fake")

	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	for _, want := range []string{"Deleted the program", "Removed the sum from plugins.json"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr lacks %q:\n%s", want, errOut)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, plugin.FileName("fake"))); err == nil {
		t.Error("the program is still there")
	}
	if list := listPlugins(t, deps); len(list) != 0 {
		t.Errorf("plugin ls = %+v, want none", list)
	}
}

func TestPluginRmNeedsANameWithoutATerminalAndKnowsTheNames(t *testing.T) {
	deps, _ := pluginDeps(t)
	addFake(t, deps)

	code, _, errOut := runCLI(t, deps, "plugin", "rm", "--yes")
	if code == 0 || !strings.Contains(errOut, "name the plugin") || !strings.Contains(errOut, "ck plugin ls") {
		t.Errorf("no name: exit %d, stderr %q", code, errOut)
	}
	code, _, errOut = runCLI(t, deps, "plugin", "rm", "--yes", "nope")
	if code == 0 || !strings.Contains(errOut, `no plugin named "nope"`) {
		t.Errorf("unknown name: exit %d, stderr %q", code, errOut)
	}
	code, out, _ := runCLI(t, deps, "__complete", "plugin", "rm", "")
	if code != 0 || !strings.Contains(out, "fake") {
		t.Errorf("completion: exit %d, stdout %q", code, out)
	}
}

func TestACloudOfAPluginRunsTheSharedJobsThroughTheRoot(t *testing.T) {
	deps, _ := pluginDeps(t)
	addFake(t, deps)

	code, out, errOut := runCLI(t, deps, "fake", "vm", "ls", "-o", "json")

	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	var list []map[string]any
	if err := json.Unmarshal([]byte(out), &list); err != nil || len(list) != 5 || list[0]["cloud"] != "fake" {
		t.Errorf("ck fake vm ls -o json = %s (%v)", out, err)
	}
}

func TestACloudOfAPluginThatChangedDoesNotRunAndNamesTheFix(t *testing.T) {
	deps, dir := pluginDeps(t)
	addFake(t, deps)
	if err := os.WriteFile(filepath.Join(dir, plugin.FileName("fake")), []byte("not the program"), 0o600); err != nil {
		t.Fatal(err)
	}

	code, _, errOut := runCLI(t, deps, "fake", "vm", "ls")

	if code == 0 || !strings.Contains(errOut, "does not match plugins.json") || !strings.Contains(errOut, "ck plugin rm fake") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

func TestDoctorListsEachPluginWithItsState(t *testing.T) {
	deps, dir := pluginDeps(t)
	addFake(t, deps)

	check := func() map[string]string {
		t.Helper()
		_, out, errOut := runCLI(t, deps, "doctor", "-o", "json")
		var checks []struct{ Check, Result, Detail string }
		if err := json.Unmarshal([]byte(out), &checks); err != nil {
			t.Fatalf("doctor -o json: %v\n%s\n%s", err, out, errOut)
		}
		got := map[string]string{}
		for _, c := range checks {
			got[c.Check] = c.Result + ": " + c.Detail
		}
		return got
	}
	if got := check()["plugin fake"]; !strings.HasPrefix(got, "ok: 0.1.0 · protocol 1") {
		t.Errorf("doctor row = %q", got)
	}
	if got := check()["FAKE credentials"]; !strings.HasPrefix(got, "ok") {
		t.Errorf("credentials row = %q", got)
	}
	if err := os.WriteFile(filepath.Join(dir, plugin.FileName("fake")), []byte("not the program"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := check()["plugin fake"]; !strings.HasPrefix(got, "fail:") || !strings.Contains(got, "does not match plugins.json") {
		t.Errorf("doctor row of a changed plugin = %q", got)
	}
}

func TestThePluginCommandsFollowTheCommandContract(t *testing.T) {
	t.Parallel()
	var plug *cobra.Command
	root, _ := apptest.Root(app.Deps{}, func(f *app.Factory) *cobra.Command {
		plug = newPluginCmd(&env{Factory: f})
		return plug
	})
	jobtest.Run(t, root, jobtest.ContractRules(), nil)
	for _, hint := range []string{"ck plugin ls", "ck plugin add", "ck plugin rm"} {
		if err := jobtest.HintNamesACommand(root, hint); err != nil {
			t.Error(err)
		}
	}
	if k, ok := job.ArgKind(mustFind(t, plug, "rm")); !ok || k != kindPlugin {
		t.Errorf("plugin rm argument kind = %q, %v", k, ok)
	}
}

func mustFind(t *testing.T, parent *cobra.Command, name string) *cobra.Command {
	t.Helper()
	c, _, err := parent.Find([]string{name})
	if err != nil || c.Name() != name {
		t.Fatalf("no command %s: %v", name, err)
	}
	return c
}

func TestPluginScreensDrawTheRailAtEachWidth(t *testing.T) {
	for _, cols := range []int{60, 100, 120} {
		deps, _ := pluginDeps(t)
		deps.Deps = apptest.RailDeps(deps.Deps, cols)
		deps.Terminal = true
		deps.Answer = func(context.Context, string) (bool, error) { return true, nil }

		code, _, errOut := runCLI(t, deps, "plugin", "add", program(t, "fake", "fake"))
		plain := escapeCodes.ReplaceAllString(errOut, "")
		if code != 0 {
			t.Fatalf("width %d: add: exit %d\n%s", cols, code, plain)
		}
		for _, want := range []string{"╭ plugin add", "✔ Read ck-cloud-fake", "▲ A plugin runs as a program", "✔ Add ck-cloud-fake", "✔ The plugin answers with protocol 1", "╰ ✔ added fake"} {
			if !strings.Contains(plain, want) {
				t.Errorf("width %d: the screen lacks %q:\n%s", cols, want, plain)
			}
		}
		noWiderThan(t, cols, plain)

		code, _, errOut = runCLI(t, deps, "plugin", "rm", "fake")
		plain = escapeCodes.ReplaceAllString(errOut, "")
		if code != 0 {
			t.Fatalf("width %d: rm: exit %d\n%s", cols, code, plain)
		}
		for _, want := range []string{"╭ plugin rm  fake", "✔ Deleted the program", "✔ Removed the sum from plugins.json", "╰ ✔ removed fake"} {
			if !strings.Contains(plain, want) {
				t.Errorf("width %d: the screen lacks %q:\n%s", cols, want, plain)
			}
		}
		noWiderThan(t, cols, plain)
	}
}

// noWiderThan fails when a rail line is wider than the terminal. It skips the live
// line of a wait, because that line holds cursor codes.
func noWiderThan(t *testing.T, cols int, plain string) {
	t.Helper()
	for _, l := range strings.Split(plain, "\n") {
		if !strings.Contains(l, "\x1b") && utf8.RuneCountInString(l) > cols {
			t.Errorf("width %d: the line %q is wider than the terminal", cols, l)
		}
	}
}

func TestPluginsFolderFollowsTheOSOfTheDeps(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		deps func(getenv func(string) string) Deps
	}{
		{"GOOS of the app deps", func(g func(string) string) Deps {
			return Deps{Deps: app.Deps{Runner: &run.Fake{}, GOOS: "windows", Getenv: g}}
		}},
		{"GOOS of the cli deps", func(g func(string) string) Deps {
			return Deps{Deps: app.Deps{Runner: &run.Fake{}, Getenv: g}, GOOS: "windows"}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			local := t.TempDir()
			_, a := newRootCmd(tt.deps(func(k string) string {
				if k == "LOCALAPPDATA" {
					return local
				}
				return ""
			}))

			store, err := a.pluginStore()
			if err != nil {
				t.Fatal(err)
			}

			if want := filepath.Join(local, "cloudkit", "plugins"); store.Dir != want {
				t.Errorf("Dir = %q, want %q", store.Dir, want)
			}
			if err := os.MkdirAll(store.Dir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := store.Save(context.Background(), plugin.Entry{Name: "fake", File: "ck-cloud-fake", SHA256: "00"}); err != nil {
				t.Fatal(err)
			}
			if got := len(pluginClouds(a.Factory)); got != 1 {
				t.Errorf("pluginClouds = %d clouds, want the one in the folder of Windows", got)
			}
		})
	}
}
