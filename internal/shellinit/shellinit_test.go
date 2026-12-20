package shellinit

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestExport(t *testing.T) {
	t.Parallel()
	posix := []Var{
		{"AWS_PROFILE", "my-profile"},
		{"AWS_REGION", ""},
		{"ODD", "it's $(id) `id` \"q\""},
	}
	posixWant := "export AWS_PROFILE='my-profile'\n" +
		"unset AWS_REGION\n" +
		`export ODD='it'\''s $(id) ` + "`id`" + ` "q"'` + "\n"
	powerShell := []Var{
		{"AWS_PROFILE", "my-profile"},
		{"AWS_REGION", ""},
		{"ODD", "it's $(id) `id` \"q\" \u2018x\u2019"},
	}
	powerShellWant := "$env:AWS_PROFILE = 'my-profile'\n" +
		"Remove-Item Env:AWS_REGION -ErrorAction SilentlyContinue\n" +
		"$env:ODD = 'it''s $(id) `id` \"q\" \u2018\u2018x\u2019\u2019'\n"
	one := []Var{{"A", "b"}}
	tests := []struct {
		name string
		got  string
		want string
	}{
		{"Export quotes values and clears empty ones", Export(posix), posixWant},
		{"ExportPowerShell quotes values and clears empty ones", ExportPowerShell(powerShell), powerShellWant},
		{"ExportFor powershell", ExportFor(PowerShell, one), ExportPowerShell(one)},
		{"ExportFor posix", ExportFor(POSIX, one), Export(one)},
		{"ExportFor an empty name gives the POSIX lines", ExportFor("", one), Export(one)},
		{"ExportFor an unknown name gives the POSIX lines", ExportFor("other", one), Export(one)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if tt.got != tt.want {
				t.Errorf("got\n%s\nwant\n%s", tt.got, tt.want)
			}
		})
	}
}

func TestAliasesOnlyOnRequest(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		text string
		// want lists strings that the text must hold. none lists strings that it
		// must not hold. has is the expected answer of HasAliases, when set.
		want []string
		none string
		has  *bool
	}{
		{name: "Script without aliases", text: Script(false), none: "alias "},
		{name: "Script with aliases", text: Script(true), want: []string{"ec2='ck aws ec2'", "ecs='ck aws ecs'", "gce='ck gcp gce'", "mig='ck gcp mig'"}},
		{name: "PowerShellScript without aliases", text: PowerShellScript(false), none: "function global:ec2"},
		{name: "PowerShellScript with aliases", text: PowerShellScript(true), want: []string{"function global:ec2 { ck aws ec2 @args }", "function global:mig { ck gcp mig @args }"}},
		{name: "zsh file without aliases", text: Content(Zsh, ContentOptions{Version: "1"}), none: "alias ec2=", has: ptr(false)},
		{name: "zsh file with aliases", text: Content(Zsh, ContentOptions{Version: "1", Aliases: true}), want: []string{"alias ec2='ck aws ec2'"}, has: ptr(true)},
		{name: "PowerShell file with aliases", text: Content(PowerShell, ContentOptions{Version: "1", Aliases: true}), want: []string{"function global:ec2"}, has: ptr(true)},
		{name: "bash file without aliases", text: Content(Bash, ContentOptions{Version: "1"}), has: ptr(false)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			for _, w := range tt.want {
				if !strings.Contains(tt.text, w) {
					t.Errorf("the text lacks %q", w)
				}
			}
			if tt.none != "" && strings.Contains(tt.text, tt.none) {
				t.Errorf("the text has %q", tt.none)
			}
			if tt.has != nil && HasAliases(tt.text) != *tt.has {
				t.Errorf("HasAliases = %v, want %v", !*tt.has, *tt.has)
			}
		})
	}
}

func ptr[T any](v T) *T { return &v }

// harness runs a shell snippet after it loads the script. HOME is a temp
// folder, so a pending file never lands in the real state folder.
type harness struct {
	t      *testing.T
	shell  string
	dir    string
	script string
}

func newHarness(t *testing.T, shell string) *harness {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the checks of the bash and zsh hook run on Unix only")
	}
	path, err := exec.LookPath(shell)
	if err != nil {
		if shell == "zsh" {
			t.Skip("zsh is not on PATH, so the zsh checks of the shell hook do not run")
		}
		t.Fatalf("%s is not on PATH: %v", shell, err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "init.sh"), []byte(Script(false)), 0o600); err != nil {
		t.Fatal(err)
	}
	return &harness{t: t, shell: path, dir: dir, script: filepath.Join(dir, "init.sh")}
}

type result struct {
	out, errOut string
	args        string
}

// pend is a shell function that writes the pending file of this shell, as
// `ck` does. Its argument is the shell code.
const pend = `_pend() {
  _d="$HOME/.local/state/cloudkit/sessions"
  mkdir -p "$_d"
  printf '%s' "$1" > "$_d/$CK_SHELL_PID.pending.$CK_SHELL"
}
`

// run sets an original prompt, loads the script, and runs body.
func (h *harness) run(env []string, body string) result {
	h.t.Helper()
	prelude := ". \"$INIT\"\nPS1='orig> '\n" + pend
	if filepath.Base(h.shell) == "zsh" {
		prelude = ". \"$INIT\"\nPROMPT='orig> '\n" + pend
	}
	cmd := exec.Command(h.shell, "-c", prelude+body) //nolint:gosec // G204: the shell is bash or zsh, and the body comes from the test
	if filepath.Base(h.shell) == "zsh" {
		cmd.Args = []string{h.shell, "-f", "-c", prelude + body}
	}
	cmd.Dir = h.dir
	cmd.Env = append([]string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + h.dir,
		"INIT=" + h.script,
		"CK_SHELL=" + filepath.Base(h.shell),
	}, env...)
	var out, errOut strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errOut
	_ = cmd.Run()
	return result{out: out.String(), errOut: errOut.String()}
}

func forShells(t *testing.T, f func(t *testing.T, h *harness)) {
	t.Helper()
	for _, shell := range []string{"bash", "zsh"} {
		t.Run(shell, func(t *testing.T) {
			t.Parallel()
			f(t, newHarness(t, shell))
		})
	}
}

const show = `printf 'PROFILE=%s\nREGION=%s\nPS1=%s\nSAVED=%s\n' "${AWS_PROFILE-}" "${AWS_REGION-}" "$PS1" "${_ck_orig+set}"`

// showPS1 prints the prompt like show does, for the shell that keeps it in
// PS1 and not in PROMPT.
func (h *harness) show() string {
	if filepath.Base(h.shell) == "zsh" {
		return strings.Replace(show, `"$PS1"`, `"$PROMPT"`, 1)
	}
	return show
}

func TestHookSetsTheVariablesAndThePromptFromThePendingFile(t *testing.T) {
	forShells(t, func(t *testing.T, h *harness) {
		code := Export([]Var{{"AWS_PROFILE", "my-profile"}, {"AWS_REGION", "us-east-1"}})

		r := h.run([]string{"CODE=" + code}, `_pend "$CODE"`+"\n_ck_hook\n"+h.show())

		for _, want := range []string{"PROFILE=my-profile", "REGION=us-east-1", "PS1=[my-profile:us-east-1] orig> ", "SAVED=set"} {
			if !strings.Contains(r.out, want+"\n") {
				t.Errorf("stdout lacks %q:\n%s\nstderr:\n%s", want, r.out, r.errOut)
			}
		}
	})
}

func TestHookRemovesThePendingFile(t *testing.T) {
	forShells(t, func(t *testing.T, h *harness) {
		r := h.run([]string{"CODE=" + Export([]Var{{"AWS_PROFILE", "my-profile"}})}, `_pend "$CODE"`+"\n_ck_hook\nls \"$HOME/.local/state/cloudkit/sessions\" | wc -l")

		if got := strings.TrimSpace(r.out); got != "0" {
			t.Errorf("the pending file is still there: %s files\nstderr: %s", got, r.errOut)
		}
	})
}

func TestHookWithNoPendingFileStartsNoProgram(t *testing.T) {
	forShells(t, func(t *testing.T, h *harness) {
		// With an empty PATH, a program start fails. The test shows that the
		// hook starts none when no file is pending.
		r := h.run(nil, "PATH=''\n_ck_hook\necho \"STATUS=$?\"\n"+h.show())

		for _, want := range []string{"STATUS=0", "PS1=orig> ", "SAVED="} {
			if !strings.Contains(r.out, want+"\n") {
				t.Errorf("stdout lacks %q:\n%s\nstderr:\n%s", want, r.out, r.errOut)
			}
		}
		if r.errOut != "" {
			t.Errorf("the hook printed on stderr: %q", r.errOut)
		}
	})
}

func TestHookKeepsTheExitStatusOfTheLastCommand(t *testing.T) {
	forShells(t, func(t *testing.T, h *harness) {
		r := h.run([]string{"CODE=" + Export([]Var{{"AWS_PROFILE", "my-profile"}})}, `_pend "$CODE"`+"\n(exit 7)\n_ck_hook\necho \"STATUS=$?\"")

		if !strings.Contains(r.out, "STATUS=7\n") {
			t.Errorf("status not kept:\n%s", r.out)
		}
	})
}

func TestHookTwiceKeepsTheOriginalPrompt(t *testing.T) {
	forShells(t, func(t *testing.T, h *harness) {
		code := Export([]Var{{"AWS_PROFILE", "my-profile"}, {"AWS_REGION", "us-east-1"}})

		r := h.run([]string{"CODE=" + code}, `_pend "$CODE"`+"\n_ck_hook\n"+`_pend "$CODE"`+"\n_ck_hook\n"+h.show())

		if !strings.Contains(r.out, "PS1=[my-profile:us-east-1] orig> \n") {
			t.Errorf("the prefix was added twice or the original was lost:\n%s", r.out)
		}
	})
}

func TestHookChangesTheRegionAndRefreshesThePrompt(t *testing.T) {
	forShells(t, func(t *testing.T, h *harness) {
		login := Export([]Var{{"AWS_PROFILE", "my-profile"}, {"AWS_REGION", "us-east-1"}})
		region := Export([]Var{{"AWS_REGION", "eu-west-1"}, {"AWS_DEFAULT_REGION", "eu-west-1"}})

		r := h.run([]string{"LOGIN=" + login, "REGION=" + region}, `_pend "$LOGIN"`+"\n_ck_hook\n"+`_pend "$REGION"`+"\n_ck_hook\n"+h.show())

		for _, want := range []string{"PROFILE=my-profile", "REGION=eu-west-1", "PS1=[my-profile:eu-west-1] orig> "} {
			if !strings.Contains(r.out, want+"\n") {
				t.Errorf("stdout lacks %q:\n%s", want, r.out)
			}
		}
	})
}

func TestHookClearsTheVariablesAndRestoresThePrompt(t *testing.T) {
	forShells(t, func(t *testing.T, h *harness) {
		login := Export([]Var{{"AWS_PROFILE", "my-profile"}, {"AWS_REGION", "us-east-1"}})
		logout := Export([]Var{{"AWS_PROFILE", ""}, {"AWS_REGION", ""}})

		r := h.run([]string{"LOGIN=" + login, "LOGOUT=" + logout}, `_pend "$LOGIN"`+"\n_ck_hook\n"+`_pend "$LOGOUT"`+"\n_ck_hook\n"+h.show())

		for _, want := range []string{"PROFILE=", "REGION=", "PS1=orig> ", "SAVED="} {
			if !strings.Contains(r.out, want+"\n") {
				t.Errorf("stdout lacks %q:\n%s", want, r.out)
			}
		}
	})
}

func TestAHostileNameCannotRunCodeOrChangeThePrompt(t *testing.T) {
	forShells(t, func(t *testing.T, h *harness) {
		marker := filepath.Join(h.dir, "pwned")
		name := "p$(touch " + marker + ")`touch " + marker + "`';touch " + marker + ";'\\u%n\n"
		code := Export([]Var{{"AWS_PROFILE", name}, {"AWS_REGION", "us-east-1"}})

		r := h.run([]string{"CODE=" + code}, `_pend "$CODE"`+"\n_ck_hook\n"+h.show()+"\neval \"$PS1\" >/dev/null 2>&1 || true")

		if _, err := os.Stat(marker); err == nil {
			t.Fatal("a profile name ran code")
		}
		ps1 := ""
		for _, l := range strings.Split(r.out, "\n") {
			if v, ok := strings.CutPrefix(l, "PS1="); ok {
				ps1 = v
			}
		}
		if strings.ContainsAny(ps1, "$`\\%'") {
			t.Errorf("the prompt keeps an unsafe character: %q", ps1)
		}
		if !strings.HasSuffix(ps1, ":us-east-1] orig> ") {
			t.Errorf("prompt = %q, want the safe part and the original", ps1)
		}
	})
}

func TestThePromptShowsTheGcloudConfig(t *testing.T) {
	forShells(t, func(t *testing.T, h *harness) {
		env := []string{"AWS_PROFILE=my-profile", "AWS_REGION=us-east-1", "GCLOUD_ACTIVE_CONFIG=dev", "GCLOUD_ACCOUNT=me@example.com", "GCLOUD_PROJECT=my-project"}

		r := h.run(env, "_ck_prompt\n"+h.show())

		want := "PS1=[my-profile:us-east-1] [gcloud:me@example.com:my-project] orig> \n"
		if !strings.Contains(r.out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, r.out)
		}
	})
}

func TestAnEmptyPrefixLeavesThePromptAlone(t *testing.T) {
	forShells(t, func(t *testing.T, h *harness) {
		r := h.run(nil, "_ck_prompt\n"+h.show())

		if !strings.Contains(r.out, "PS1=orig> \n") || !strings.Contains(r.out, "SAVED=\n") {
			t.Errorf("the prompt changed with no profile:\n%s", r.out)
		}
	})
}

var gcpSession = []Var{
	{"CLOUDSDK_ACTIVE_CONFIG_NAME", "dev"},
	{"GCLOUD_ACTIVE_CONFIG", "dev"},
	{"GCLOUD_ACCOUNT", "me@example.com"},
	{"GCLOUD_PROJECT", "my-project"},
}

const showGcloud = `printf 'CONFIG=%s\nSDK=%s\nACCOUNT=%s\nPROJECT=%s\nPS1=%s\nSAVED=%s\n' "${GCLOUD_ACTIVE_CONFIG-}" "${CLOUDSDK_ACTIVE_CONFIG_NAME-}" "${GCLOUD_ACCOUNT-}" "${GCLOUD_PROJECT-}" "$PS1" "${_ck_orig+set}"`

func (h *harness) showGcloud() string {
	if filepath.Base(h.shell) == "zsh" {
		return strings.Replace(showGcloud, `"$PS1"`, `"$PROMPT"`, 1)
	}
	return showGcloud
}

func TestHookSetsTheGCPVariablesAndThePrompt(t *testing.T) {
	forShells(t, func(t *testing.T, h *harness) {
		r := h.run([]string{"CODE=" + Export(gcpSession)}, `_pend "$CODE"`+"\n_ck_hook\n"+h.showGcloud())

		for _, want := range []string{"CONFIG=dev", "SDK=dev", "ACCOUNT=me@example.com", "PROJECT=my-project", "PS1=[gcloud:me@example.com:my-project] orig> ", "SAVED=set"} {
			if !strings.Contains(r.out, want+"\n") {
				t.Errorf("stdout lacks %q:\n%s", want, r.out)
			}
		}
	})
}

func TestHookClearsTheGCPVariablesAndRestoresThePrompt(t *testing.T) {
	forShells(t, func(t *testing.T, h *harness) {
		cleared := Export([]Var{{"CLOUDSDK_ACTIVE_CONFIG_NAME", ""}, {"GCLOUD_ACTIVE_CONFIG", ""}, {"GCLOUD_ACCOUNT", ""}, {"GCLOUD_PROJECT", ""}})

		r := h.run([]string{"LOGIN=" + Export(gcpSession), "LOGOUT=" + cleared}, `_pend "$LOGIN"`+"\n_ck_hook\n"+`_pend "$LOGOUT"`+"\n_ck_hook\n"+h.showGcloud())

		for _, want := range []string{"CONFIG=", "SDK=", "ACCOUNT=", "PROJECT=", "PS1=orig> ", "SAVED="} {
			if !strings.Contains(r.out, want+"\n") {
				t.Errorf("stdout lacks %q:\n%s", want, r.out)
			}
		}
	})
}

func TestTheScriptExportsTheShellPIDOnce(t *testing.T) {
	forShells(t, func(t *testing.T, h *harness) {
		r := h.run(nil, `echo "PID=$CK_SHELL_PID"; sh -c 'echo "CHILD=$CK_SHELL_PID"'; echo "SELF=$$"`)

		var pid, child, self string
		for _, l := range strings.Split(r.out, "\n") {
			if v, ok := strings.CutPrefix(l, "PID="); ok {
				pid = v
			}
			if v, ok := strings.CutPrefix(l, "CHILD="); ok {
				child = v
			}
			if v, ok := strings.CutPrefix(l, "SELF="); ok {
				self = v
			}
		}
		if pid == "" || pid != self || pid != child {
			t.Errorf("CK_SHELL_PID = %q, child sees %q, $$ = %q: want one exported number", pid, child, self)
		}
	})
}

// A shell that dies leaves its session files under its number, and the system
// can give that number to a new shell. The shell file removes the files of
// its own number when it loads, so the new shell starts with no session. A
// second load in the same shell keeps its files.
func TestTheScriptRemovesTheSessionFilesOfAReusedShellNumber(t *testing.T) {
	forShells(t, func(t *testing.T, h *harness) {
		// plant makes the files of this shell number and of another number.
		const plant = `_d="$HOME/.local/state/cloudkit/sessions"
mkdir -p "$_d"
echo '{}' > "$_d/$$.json"
echo 'export AWS_PROFILE=stale' > "$_d/$$.pending.$CK_SHELL"
echo '{}' > "$_d/1.json"
`
		const list = `echo "FILES=$(ls "$_d" | wc -l | tr -d ' ')"; ls "$_d" | grep -c '^1.json$'`
		tests := []struct {
			name string
			body string
			want string
		}{
			// CK_SHELL_PID names another shell, as a variable that a parent
			// shell exported does.
			{"a new shell removes the files of its number", plant + "export CK_SHELL_PID=1\n. \"$INIT\"\n" + list, "FILES=1\n1\n"},
			// CK_SHELL_PID is already this shell, so this is a second load.
			{"a second load in the same shell keeps its files", plant + ". \"$INIT\"\n" + list, "FILES=3\n1\n"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				// Each case has its own HOME, so the files of one case do not
				// change the result of another.
				if r := newHarness(t, filepath.Base(h.shell)).run(nil, tt.body); r.out != tt.want {
					t.Errorf("stdout = %q, want %q\nstderr: %s", r.out, tt.want, r.errOut)
				}
			})
		}
	})
}

func TestTheScriptRemovesTheOldFunctionAndKeepsNoFunctionNamedCK(t *testing.T) {
	forShells(t, func(t *testing.T, h *harness) {
		// A function named ck, that a shell defined by hand, must not hide the
		// binary after the file loads.
		r := h.run(nil, "ck() { echo old; }\n. \"$INIT\"\ntype ck 2>&1 | head -1")

		if strings.Contains(r.out, "function") || strings.Contains(r.out, "old") {
			t.Errorf("ck is still a function:\n%s", r.out)
		}
	})
}

func TestTheHookIsRegisteredOnceForThePrompt(t *testing.T) {
	t.Parallel()
	t.Run("bash", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, "bash")
		r := h.run(nil, `. "$INIT"; echo "PC=${PROMPT_COMMAND}"`)
		if got := strings.Count(r.out, "_ck_hook"); got != 1 {
			t.Errorf("PROMPT_COMMAND has the hook %d times, want 1:\n%s", got, r.out)
		}
	})
	t.Run("bash with an existing prompt command", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, "bash")
		r := h.run([]string{"PROMPT_COMMAND=echo-first"}, `. "$INIT"; echo "PC=${PROMPT_COMMAND}"`)
		if !strings.Contains(r.out, "PC=_ck_hook;echo-first\n") {
			t.Errorf("the old prompt command was lost:\n%s", r.out)
		}
	})
	t.Run("bash array", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, "bash")
		r := h.run(nil, `PROMPT_COMMAND=(echo-first); . "$INIT"; echo "PC=${PROMPT_COMMAND[*]}"`)
		if !strings.Contains(r.out, "PC=_ck_hook echo-first\n") {
			t.Errorf("the hook is not first in the array:\n%s", r.out)
		}
	})
	t.Run("zsh", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t, "zsh")
		r := h.run(nil, `. "$INIT"; . "$INIT"; print "PF=${precmd_functions[*]}"`)
		if !strings.Contains(r.out, "PF=_ck_hook\n") {
			t.Errorf("precmd_functions = %q, want the hook once", r.out)
		}
	})
}

// This test uses a full terminal: the shell reads lines from stdin and draws
// a prompt for each one, so the hook runs as it does for a user. A fake `ck`
// in PATH writes the pending file, as the binary does.
const fakeCK = `#!/bin/sh
d="$HOME/.local/state/cloudkit/sessions"
mkdir -p "$d"
printf "export AWS_PROFILE='my-profile'\nexport AWS_REGION='us-east-1'\n" > "$d/$CK_SHELL_PID.pending.$CK_SHELL"
echo "fake ck ran"
`

func interactive(t *testing.T, shell, rcName string) (string, []string) {
	t.Helper()
	h := newHarness(t, shell)
	bin := filepath.Join(h.dir, "bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "ck"), []byte(fakeCK), 0o700); err != nil { //nolint:gosec // G306: a test stub must be executable
		t.Fatal(err)
	}
	rc := filepath.Join(h.dir, rcName)
	if err := os.WriteFile(rc, []byte(Content(shell, ContentOptions{Version: "1.2.3"})+"\nPATH='"+bin+":'\"$PATH\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + h.dir, "ZDOTDIR=" + h.dir, "TERM=dumb"}
	return h.shell, env
}

func TestWhichCKIsTheBinaryAndASessionReachesTheNextPrompt(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		shell string
		args  []string
		rc    string
		which string
	}{
		{"zsh", []string{"-i"}, ".zshrc", "which ck"},
		{"bash", []string{"--norc", "--noprofile", "-i"}, ".bashrc", "type -P ck; type ck"},
	} {
		t.Run(tc.shell, func(t *testing.T) {
			t.Parallel()
			shell, env := interactive(t, tc.shell, tc.rc)
			dir := ""
			for _, e := range env {
				if v, ok := strings.CutPrefix(e, "HOME="); ok {
					dir = v
				}
			}
			args := tc.args
			if tc.shell == "bash" {
				args = []string{"--rcfile", filepath.Join(dir, tc.rc), "-i"}
			}
			cmd := exec.Command(shell, args...) //nolint:gosec // G204: the shell is bash or zsh from PATH
			detach(cmd)
			cmd.Dir = dir
			cmd.Env = env
			cmd.Stdin = strings.NewReader(tc.which + "\nck aws session\necho \"PROFILE=$AWS_PROFILE REGION=$AWS_REGION\"\nexit\n")
			var out, errOut strings.Builder
			cmd.Stdout, cmd.Stderr = &out, &errOut
			_ = cmd.Run()

			bin := filepath.Join(dir, "bin", "ck")
			if !strings.Contains(out.String(), bin) {
				t.Errorf("which ck does not print the path of the binary %s:\nstdout:\n%s\nstderr:\n%s", bin, out.String(), errOut.String())
			}
			if strings.Contains(out.String(), "function") || strings.Contains(out.String(), "shell function") {
				t.Errorf("ck is a function:\n%s", out.String())
			}
			if !strings.Contains(out.String(), "PROFILE=my-profile REGION=us-east-1") {
				t.Errorf("the hook did not set the variables before the next prompt:\nstdout:\n%s\nstderr:\n%s", out.String(), errOut.String())
			}
		})
	}
}
