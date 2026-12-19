package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

// shellDeps builds deps with a fake home folder, so no test touches a real startup
// file.
func shellDeps(t *testing.T, extra map[string]string) (Deps, string) {
	t.Helper()
	home := t.TempDir()
	env := map[string]string{"HOME": home, "SHELL": "/bin/zsh", "XDG_CACHE_HOME": filepath.Join(home, "cache")}
	for k, v := range extra {
		env[k] = v
	}
	return Deps{Deps: app.Deps{Getenv: func(k string) string { return env[k] }},
		GOOS:  "linux",
		Build: BuildInfo{Version: "1.2.3"},
	}, home
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p) //nolint:gosec // G304: a path in a temp folder
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func fileExists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func TestShellInstallPrintShowsTheTargetAndChangesNothing(t *testing.T) {
	t.Parallel()
	deps, home := shellDeps(t, nil)

	code, out, errOut := runCLI(t, deps, "shell", "install", "--print")

	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	for _, want := range []string{
		filepath.Join(home, ".zshrc"),
		filepath.Join(home, ".config", "cloudkit", "shell", "ck.zsh"),
		"# >>> Cloud Kit >>>",
		`[ -f "$HOME/.config/cloudkit/shell/ck.zsh" ] && source "$HOME/.config/cloudkit/shell/ck.zsh"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}
	if fileExists(filepath.Join(home, ".zshrc")) || fileExists(filepath.Join(home, ".config")) {
		t.Error("--print wrote a file")
	}
}

func TestShellInstallYesWritesTheFileAndTheLineOnce(t *testing.T) {
	t.Parallel()
	deps, home := shellDeps(t, nil)
	rc := filepath.Join(home, ".zshrc")
	if err := os.WriteFile(rc, []byte("export A=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	for range 2 {
		if code, _, errOut := runCLI(t, deps, "shell", "install", "--yes"); code != 0 {
			t.Fatalf("code = %d, stderr = %q", code, errOut)
		}
	}

	if got := readFile(t, rc); strings.Count(got, "# >>> Cloud Kit >>>") != 1 || !strings.HasPrefix(got, "export A=1\n") {
		t.Errorf(".zshrc = %q, want the old line and one block", got)
	}
	file := readFile(t, filepath.Join(home, ".config", "cloudkit", "shell", "ck.zsh"))
	for _, want := range []string{"CK_SHELL_VERSION='1.2.3'", "_ck_hook() {", "compdef _ck ck", "autoload -Uz compinit", "alias"} {
		if want == "alias" {
			if strings.Contains(file, "alias ec2=") {
				t.Error("aliases without --aliases")
			}
			continue
		}
		if !strings.Contains(file, want) {
			t.Errorf("shell file lacks %q", want)
		}
	}
}

func TestShellInstallAliasesFlag(t *testing.T) {
	t.Parallel()
	deps, home := shellDeps(t, nil)

	if code, _, errOut := runCLI(t, deps, "shell", "install", "--yes", "--aliases", "bash"); code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}

	if !strings.Contains(readFile(t, filepath.Join(home, ".config", "cloudkit", "shell", "ck.bash")), "alias ec2='ck aws ec2'") {
		t.Error("no aliases in the bash file")
	}
	if !fileExists(filepath.Join(home, ".bashrc")) {
		t.Error("the bash argument did not choose .bashrc")
	}
}

func TestShellInstallWithoutTerminalAndWithoutYesPrintsThePlanAndFails(t *testing.T) {
	t.Parallel()
	deps, home := shellDeps(t, nil)

	code, out, errOut := runCLI(t, deps, "shell", "install")

	if code != 1 || out != "" {
		t.Errorf("code = %d, stdout = %q; want 1 and nothing on stdout", code, out)
	}
	for _, want := range []string{filepath.Join(home, ".zshrc"), "ck shell install --yes"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr lacks %q:\n%s", want, errOut)
		}
	}
	if fileExists(filepath.Join(home, ".zshrc")) || fileExists(filepath.Join(home, ".config")) {
		t.Error("a file was written")
	}
}

// ADR 0009: with no terminal and no --yes, install leaves a linked startup file
// alone. It still writes the shell file and prints the block.
func TestShellInstallWithoutTerminalOnALinkWritesTheShellFileAndPrintsTheBlock(t *testing.T) {
	t.Parallel()
	deps, home := shellDeps(t, nil)
	dest := linkedRC(t, home)

	code, out, errOut := runCLI(t, deps, "shell", "install")

	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	if got := readFile(t, dest); got != "export A=1\n" {
		t.Errorf("real file = %q, want it untouched", got)
	}
	if !strings.Contains(out, "# >>> Cloud Kit >>>") {
		t.Errorf("stdout = %q, want the block to add by hand", out)
	}
	if !fileExists(filepath.Join(home, ".config", "cloudkit", "shell", "ck.zsh")) {
		t.Error("the shell file was not written")
	}
}

func TestShellInstallAsksInATerminal(t *testing.T) {
	t.Parallel()
	for _, answer := range []bool{true, false} {
		t.Run(fmt.Sprintf("answer %v", answer), func(t *testing.T) {
			t.Parallel()
			deps, home := shellDeps(t, nil)
			var asked string
			deps.Terminal = true
			deps.Answer = func(_ context.Context, q string) (bool, error) { asked = q; return answer, nil }

			code, _, errOut := runCLI(t, deps, "shell", "install")

			wrote := fileExists(filepath.Join(home, ".zshrc"))
			if wrote != answer || (code == 0) != answer {
				t.Errorf("code = %d, wrote = %v, stderr = %q", code, wrote, errOut)
			}
			if asked == "" || !strings.Contains(errOut, filepath.Join(home, ".zshrc")) {
				t.Errorf("the target was not named before the question: asked %q, stderr %q", asked, errOut)
			}
		})
	}
}

func TestShellInstallRemovesTheOldEvalLineWithTheSameYes(t *testing.T) {
	t.Parallel()
	deps, home := shellDeps(t, nil)
	rc := filepath.Join(home, ".zshrc")
	if err := os.WriteFile(rc, []byte("eval \"$(ck shell-init)\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if code, _, errOut := runCLI(t, deps, "shell", "install", "--yes"); code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}

	if got := readFile(t, rc); strings.Contains(got, "ck shell-init") || !strings.Contains(got, "# >>> Cloud Kit >>>") {
		t.Errorf(".zshrc = %q", got)
	}
}

// With --yes, install follows a chain of two links to the real file. Both links
// stay links.
func TestShellInstallYesFollowsAChainOfLinks(t *testing.T) {
	t.Parallel()
	deps, home := shellDeps(t, nil)
	dotfile := filepath.Join(home, "dotfiles-zshrc")
	if err := os.WriteFile(dotfile, []byte("export A=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	middle := filepath.Join(home, "middle-zshrc")
	if err := os.Symlink(dotfile, middle); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if err := os.Symlink(middle, filepath.Join(home, ".zshrc")); err != nil {
		t.Fatal(err)
	}

	code, _, errOut := runCLI(t, deps, "shell", "install", "--yes")

	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	if got := readFile(t, dotfile); !strings.HasPrefix(got, "export A=1\n") || strings.Count(got, "# >>> Cloud Kit >>>") != 1 {
		t.Errorf("real file = %q, want the old text and one block", got)
	}
	for _, link := range []string{middle, filepath.Join(home, ".zshrc")} {
		if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Errorf("%s is not a link any more", filepath.Base(link))
		}
	}
}

func TestShellInstallWithRC(t *testing.T) {
	t.Parallel()
	deps, home := shellDeps(t, nil)
	rc := filepath.Join(t.TempDir(), "my-rc")

	if code, _, errOut := runCLI(t, deps, "shell", "install", "--yes", "--rc", rc); code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}

	if !strings.Contains(readFile(t, rc), "# >>> Cloud Kit >>>") || fileExists(filepath.Join(home, ".zshrc")) {
		t.Error("the --rc file is not the target")
	}
}

func TestShellInstallFailsWhenItCannotTellTheShell(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		env  map[string]string
		args []string
		want string
	}{
		{"an unknown shell in the argument", nil, []string{"--yes", "fish"}, `unknown shell "fish"`},
		{"an unknown shell in SHELL", map[string]string{"SHELL": "/usr/bin/fish"}, []string{"--yes"}, "ck shell install zsh"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			deps, _ := shellDeps(t, tt.env)

			code, _, errOut := runCLI(t, deps, append([]string{"shell", "install"}, tt.args...)...)

			if code != 1 || !strings.Contains(errOut, tt.want) {
				t.Errorf("code = %d, stderr = %q", code, errOut)
			}
		})
	}
}

func TestShellInstallForPowerShellAsksPwshForTheProfile(t *testing.T) {
	t.Parallel()
	deps, home := shellDeps(t, nil)
	profile := filepath.Join(home, "ps", "profile.ps1")
	deps.Runner = &run.Fake{Handle: func(_ context.Context, c run.Cmd) run.Result {
		if c.Name == "pwsh" {
			return run.Result{Stdout: profile + "\n"}
		}
		return run.Result{}
	}}

	if code, _, errOut := runCLI(t, deps, "shell", "install", "--yes", "powershell"); code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}

	if !strings.Contains(readFile(t, profile), "Test-Path") {
		t.Error("the profile has no line")
	}
	if !strings.Contains(readFile(t, filepath.Join(home, ".config", "cloudkit", "shell", "ck.ps1")), "Register-ArgumentCompleter") {
		t.Error("the PowerShell file has no completion")
	}
}

func TestShellUninstallRemovesTheLineAndTheFile(t *testing.T) {
	t.Parallel()
	deps, home := shellDeps(t, nil)
	if code, _, errOut := runCLI(t, deps, "shell", "install", "--yes"); code != 0 {
		t.Fatal(errOut)
	}

	code, _, errOut := runCLI(t, deps, "shell", "uninstall")
	if code != 1 || !strings.Contains(errOut, "--yes") {
		t.Errorf("without a terminal and --yes: code = %d, stderr = %q; want a failure that names --yes", code, errOut)
	}
	if !strings.Contains(readFile(t, filepath.Join(home, ".zshrc")), "# >>> Cloud Kit >>>") {
		t.Fatal("uninstall wrote without a yes")
	}

	if code, _, errOut := runCLI(t, deps, "shell", "uninstall", "--yes"); code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}

	if strings.Contains(readFile(t, filepath.Join(home, ".zshrc")), "Cloud Kit >>>") || fileExists(filepath.Join(home, ".config", "cloudkit", "shell", "ck.zsh")) {
		t.Error("the marker or the shell file is left")
	}
	if code, _, errOut := runCLI(t, deps, "shell", "uninstall", "--yes"); code != 0 || !strings.Contains(errOut, "Nothing to remove") {
		t.Errorf("a second run: code = %d, stderr = %q", code, errOut)
	}
}

func TestShellInstallRefreshWritesOnlyAnExistingShellFile(t *testing.T) {
	t.Parallel()
	deps, home := shellDeps(t, nil)
	file := filepath.Join(home, ".config", "cloudkit", "shell", "ck.zsh")

	if code, _, errOut := runCLI(t, deps, "shell", "install", "--refresh"); code != 0 || fileExists(file) {
		t.Fatalf("with no file: code = %d, file written = %v, stderr = %q", code, fileExists(file), errOut)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("# old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	deps.Build.Version = "2.0.0"

	if code, _, errOut := runCLI(t, deps, "shell", "install", "--refresh"); code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}

	if !strings.Contains(readFile(t, file), "CK_SHELL_VERSION='2.0.0'") {
		t.Error("the file is not written again")
	}
	if fileExists(filepath.Join(home, ".zshrc")) {
		t.Error("--refresh wrote a startup file")
	}
}

func TestUpdateRunsTheNewBinaryToWriteTheShellFileAgain(t *testing.T) {
	t.Parallel()
	for _, installed := range []bool{true, false} {
		f := newFakeRelease(t, nil)
		exe := installedBinary(t)
		deps, home := shellDeps(t, nil)
		deps.Build.Version = "1.0.0"
		deps.UpdateBaseURL = f.srv.URL
		deps.Executable = func() (string, error) { return exe, nil }
		fake := &run.Fake{}
		deps.Runner = fake
		if installed {
			file := filepath.Join(home, ".config", "cloudkit", "shell", "ck.zsh")
			if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte("# old\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}

		code, _, errOut := runCLI(t, deps, "update")

		if code != 0 {
			t.Fatalf("code = %d, stderr = %q", code, errOut)
		}
		var got []string
		for _, c := range fake.Calls() {
			got = append(got, c.Name+" "+strings.Join(c.Args, " "))
		}
		realExe, _ := filepath.EvalSymlinks(exe)
		want := realExe + " shell install --refresh"
		if installed && (len(got) != 1 || got[0] != want) {
			t.Errorf("calls = %q, want %q", got, want)
		}
		if !installed && len(got) != 0 {
			t.Errorf("calls = %q, want none without a shell file", got)
		}
	}
}

func TestShellIsInTheToolsGroup(t *testing.T) {
	t.Parallel()
	root, _ := newRootCmd(Deps{Deps: app.Deps{Runner: &run.Fake{}}})
	c, _, err := root.Find([]string{"shell"})
	if err != nil || c.GroupID != app.GroupID("Tools") {
		t.Errorf("shell command: %v, group %q", err, c.GroupID)
	}
	if _, _, err := root.Find([]string{"shell-init"}); err == nil {
		if c, _, _ := root.Find([]string{"shell-init"}); c != root {
			t.Error("shell-init still exists")
		}
	}
}

// offerDeclinedFile is the name of the cache file that remembers a no.
const offerDeclinedFile = "shell-offer-declined"

// world holds a fake home folder, a fake AWS config, and a terminal.
type world struct {
	t    *testing.T
	deps Deps
	env  map[string]string
}

func (w *world) run(args ...string) (int, string, string) {
	w.t.Helper()
	return runCLI(w.t, w.deps, args...)
}

// offerWorld is a session world with a fake home folder and two AWS profiles with
// valid credentials.
func offerWorld(t *testing.T) (*world, string) {
	t.Helper()
	home := t.TempDir()
	cfg := filepath.Join(home, "aws-config")
	const profiles = "[profile dev-sso]\nsso_session = corp\nsso_account_id = 111111111111\nsso_role_name = Admin\nregion = us-east-1\n" +
		"[sso-session corp]\nsso_start_url = https://example.awsapps.com/start\nsso_region = us-east-1\n" +
		"[profile static-keys]\naws_access_key_id = AKIAEXAMPLE\nregion = ap-south-1\n"
	if err := os.WriteFile(cfg, []byte(profiles), 0o600); err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, env: map[string]string{
		"AWS_CONFIG_FILE":             cfg,
		"AWS_SHARED_CREDENTIALS_FILE": filepath.Join(home, "none"),
		"HOME":                        home,
		"SHELL":                       "/bin/zsh",
		"XDG_CACHE_HOME":              filepath.Join(home, "cache"),
	}}
	w.deps = Deps{
		Deps: app.Deps{
			Runner:   &run.Fake{},
			Terminal: true,
			Now:      func() time.Time { return time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC) },
			Getenv:   func(k string) string { return w.env[k] },
			Select:   func(context.Context, string, []string) (int, error) { return 0, nil },
		},
		GOOS: "linux",
		Clouds: withAWS(func(_ context.Context, tg aws.Target) (*aws.API, error) {
			return &aws.API{Region: tg.Region, STS: okSTS{}}, nil
		}),
	}
	return w, home
}

// gcpOfferDeps builds deps for a terminal where gcloud has one configuration and a
// valid token.
func gcpOfferDeps(t *testing.T) (Deps, string) {
	t.Helper()
	deps, home := shellDeps(t, nil)
	deps.Runner = &run.Fake{Handle: func(_ context.Context, c run.Cmd) run.Result {
		switch strings.Join(c.Args, " ") {
		case "config configurations list --format=json":
			return run.Result{Stdout: `[{"name": "dev", "is_active": true, "properties": {"core": {"account": "me@example.com", "project": "my-project"}, "compute": {"region": "us-central1", "zone": "us-central1-a"}}}]`}
		case "auth print-access-token":
			return run.Result{Stdout: "fake-token-never-printed\n"}
		}
		return run.Result{}
	}}
	deps.Terminal = true
	deps.Select = func(context.Context, string, []string) (int, error) { return 0, nil }
	return deps, home
}

func TestFirstRunOffersToLoadCkAndInstallsOnYes(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"aws", "session"}, {"aws", "switch"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			w, home := offerWorld(t)
			var questions []string
			w.deps.Answer = func(_ context.Context, q string) (bool, error) { questions = append(questions, q); return true, nil }

			code, _, errOut := w.run(args...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			if len(questions) != 1 || !strings.Contains(questions[0], "Load ck in your shell now?") {
				t.Errorf("questions = %q", questions)
			}
			if !strings.Contains(readFile(t, filepath.Join(home, ".zshrc")), "# >>> Cloud Kit >>>") {
				t.Error(".zshrc has no block")
			}
		})
	}
}

func TestFirstRunRemembersANo(t *testing.T) {
	t.Parallel()
	w, home := offerWorld(t)
	asked := 0
	w.deps.Answer = func(context.Context, string) (bool, error) { asked++; return false, nil }

	for range 2 {
		if code, _, errOut := w.run("aws", "session"); code != 0 {
			t.Fatalf("code = %d\n%s", code, errOut)
		}
	}

	if asked != 1 {
		t.Errorf("asked %d times, want once", asked)
	}
	if fileExists(filepath.Join(home, ".zshrc")) {
		t.Error("a no wrote a file")
	}
	if !fileExists(filepath.Join(home, "cache", "cloudkit", offerDeclinedFile)) {
		t.Error("the no is not saved in the cache folder")
	}
}

func TestFirstRunWithoutATerminalPrintsTheHintOnly(t *testing.T) {
	t.Parallel()
	w, home := offerWorld(t)
	w.deps.Terminal = false
	w.deps.Select = nil
	w.deps.Answer = func(context.Context, string) (bool, error) { t.Error("asked without a terminal"); return true, nil }

	code, _, errOut := w.run("aws", "session", "dev-sso")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if !strings.Contains(errOut, "ck shell install") || strings.Contains(errOut, "shell-init") || strings.Contains(errOut, "go run") {
		t.Errorf("stderr = %q, want the new hint only", errOut)
	}
	if fileExists(filepath.Join(home, ".zshrc")) {
		t.Error("a file was written")
	}
}

func TestFirstRunDoesNotAskWhenCkIsLoadedOrWhenExporting(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		env  map[string]string
		args []string
	}{
		{"CK_SHELL is set", map[string]string{"CK_SHELL": "zsh"}, []string{"aws", "session"}},
		{"--export", nil, []string{"aws", "session", "--export"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w, home := offerWorld(t)
			for k, v := range tt.env {
				w.env[k] = v
			}
			w.deps.Answer = func(context.Context, string) (bool, error) { t.Error("asked"); return true, nil }

			if code, _, errOut := w.run(tt.args...); code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			if fileExists(filepath.Join(home, ".zshrc")) {
				t.Error("a file was written")
			}
		})
	}
}

func TestFirstRunOfGCPSessionAndSwitchOffersToLoadCk(t *testing.T) {
	t.Parallel()
	for _, sub := range []string{"session", "switch"} {
		t.Run(sub, func(t *testing.T) {
			t.Parallel()
			deps, home := gcpOfferDeps(t)
			asked := 0
			deps.Answer = func(context.Context, string) (bool, error) { asked++; return true, nil }

			code, _, errOut := runCLI(t, deps, "gcp", sub)

			if code != 0 || asked != 1 {
				t.Fatalf("code = %d, asked = %d\n%s", code, asked, errOut)
			}
			if !strings.Contains(readFile(t, filepath.Join(home, ".zshrc")), "# >>> Cloud Kit >>>") {
				t.Error(".zshrc has no block")
			}
		})
	}
}
