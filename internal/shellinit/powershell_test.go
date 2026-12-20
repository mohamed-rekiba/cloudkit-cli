package shellinit

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPowerShellScriptHasAHookAndNoFunctionNamedCK(t *testing.T) {
	t.Parallel()
	ps := PowerShellScript(false)
	for _, want := range []string{"function global:prompt", "$env:CK_SHELL_PID", ".pending.ps1", "Remove-Item Function:\\ck"} {
		if !strings.Contains(ps, want) {
			t.Errorf("the PowerShell script lacks %q", want)
		}
	}
	if strings.Contains(ps, "function global:ck") {
		t.Error("the PowerShell script defines a function named ck")
	}
}

// pwshStub is a fake `ck` for PowerShell: a script on Unix and a batch file on
// Windows. It records its arguments, so a test can see how the hook called
// it.
const (
	psStubUnix = `#!/bin/sh
printf '%s\n' "$*" >> "$STUB_ARGS"
`
	psStubWindows = "@echo off\r\necho %*>> \"%STUB_ARGS%\"\r\n"
)

type pwshHarness struct {
	t    *testing.T
	pwsh string
	dir  string
}

func newPwshHarness(t *testing.T) *pwshHarness {
	t.Helper()
	pwsh, err := exec.LookPath("pwsh")
	if err != nil {
		t.Skip("pwsh is not on PATH, so the PowerShell checks of the shell hook do not run")
	}
	dir := t.TempDir()
	name, body := "ck", psStubUnix
	if runtime.GOOS == "windows" {
		name, body = "ck.cmd", psStubWindows
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o700); err != nil { //nolint:gosec // G306: a test stub must be executable
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "init.ps1"), []byte(PowerShellScript(true)), 0o600); err != nil {
		t.Fatal(err)
	}
	return &pwshHarness{t: t, pwsh: pwsh, dir: dir}
}

// run defines an original prompt, loads the script, and runs body. The state
// folders are in the temp folder, so no test touches the real ones.
func (h *pwshHarness) run(env []string, body string) result {
	h.t.Helper()
	args := filepath.Join(h.dir, "args")
	_ = os.Remove(args)
	// The startup file loads the hook through Invoke-Expression, so the test
	// does the same.
	prelude := "function prompt { 'orig> ' }\n" +
		"function pend($code) {\n" +
		"  $d = if ($env:OS -eq 'Windows_NT') { Join-Path $env:LOCALAPPDATA 'cloudkit\\state\\sessions' } else { Join-Path $env:XDG_STATE_HOME 'cloudkit/sessions' }\n" +
		"  New-Item -ItemType Directory -Force $d | Out-Null\n" +
		"  Set-Content -LiteralPath (Join-Path $d ($env:CK_SHELL_PID + '.pending.ps1')) -Value $code\n" +
		"}\n" +
		"Get-Content -Raw (Join-Path $env:INIT_DIR 'init.ps1') | Invoke-Expression\n"
	cmd := exec.Command(h.pwsh, "-NoProfile", "-NonInteractive", "-Command", prelude+body) //nolint:gosec // G204: the body comes from the test
	cmd.Dir = h.dir
	cmd.Env = append(os.Environ(),
		"PATH="+h.dir+string(os.PathListSeparator)+os.Getenv("PATH"),
		"INIT_DIR="+h.dir,
		"STUB_ARGS="+args,
		"XDG_STATE_HOME="+filepath.Join(h.dir, "state"),
		"LOCALAPPDATA="+filepath.Join(h.dir, "local"),
		"AWS_PROFILE=", "AWS_REGION=", "GCLOUD_ACTIVE_CONFIG=",
	)
	cmd.Env = append(cmd.Env, env...)
	var out, errOut strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errOut
	_ = cmd.Run()
	b, _ := os.ReadFile(args) //nolint:gosec // G304: the path is in the test folder
	return result{out: strings.ReplaceAll(out.String(), "\r\n", "\n"), errOut: errOut.String(), args: strings.TrimSpace(string(b))}
}

// psShow runs the prompt first, as a shell does before each command. Then it
// prints the variables and the prompt that it drew.
const psShow = `$ckPrompt = prompt; Write-Output ('PROFILE=' + $env:AWS_PROFILE); Write-Output ('REGION=' + $env:AWS_REGION); Write-Output ('PROMPT=' + $ckPrompt)`

func TestPowerShellPrompt(t *testing.T) {
	t.Parallel()
	login := ExportPowerShell([]Var{{"AWS_PROFILE", "my-profile"}, {"AWS_REGION", "us-east-1"}})
	logout := ExportPowerShell([]Var{{"AWS_PROFILE", ""}, {"AWS_REGION", ""}})
	const listPending = "$d = if ($env:OS -eq 'Windows_NT') { Join-Path $env:LOCALAPPDATA 'cloudkit\\state\\sessions' } else { Join-Path $env:XDG_STATE_HOME 'cloudkit/sessions' }\n" +
		"Write-Output ('FILES=' + @(Get-ChildItem $d -Filter '*.pending.ps1').Count)"
	tests := []struct {
		name string
		body string
		want []string // expected lines of stdout
	}{
		{"sets the variables from the pending file", "pend $env:LOGIN\n" + psShow,
			[]string{"PROFILE=my-profile", "REGION=us-east-1", "PROMPT=[my-profile:us-east-1] orig> "}},
		{"removes the pending file", "pend $env:LOGIN\n$null = prompt\n" + listPending,
			[]string{"FILES=0"}},
		{"a logout clears the variables and restores the prompt", "pend $env:LOGIN\n$null = prompt\npend $env:LOGOUT\n" + psShow,
			[]string{"PROFILE=", "REGION=", "PROMPT=orig> "}},
		{"a second run keeps one copy of the prefix", "pend $env:LOGIN\n$null = prompt\npend $env:LOGIN\n" + psShow,
			[]string{"PROMPT=[my-profile:us-east-1] orig> "}},
		{"no pending file leaves the prompt alone", psShow,
			[]string{"PROMPT=orig> "}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newPwshHarness(t)

			r := h.run([]string{"LOGIN=" + login, "LOGOUT=" + logout}, tt.body)

			for _, want := range tt.want {
				if !strings.Contains(r.out, want+"\n") {
					t.Errorf("stdout lacks %q:\n%s\nstderr:\n%s", want, r.out, r.errOut)
				}
			}
		})
	}
}

func TestPowerShellValueWithQuotesIsNotEvaluated(t *testing.T) {
	t.Parallel()
	h := newPwshHarness(t)
	code := ExportPowerShell([]Var{{"AWS_PROFILE", "it's $(Get-Date) `x"}, {"AWS_REGION", "r"}})

	r := h.run([]string{"CODE=" + code}, "pend $env:CODE\n"+psShow)

	if !strings.Contains(r.out, "PROFILE=it's $(Get-Date) `x\n") {
		t.Errorf("the value changed:\n%s\nstderr:\n%s", r.out, r.errOut)
	}
	if strings.Contains(r.out, "PROMPT=[it") && strings.ContainsAny(strings.SplitN(strings.SplitN(r.out, "PROMPT=", 2)[1], "\n", 2)[0], "'$`()") {
		t.Errorf("the prompt holds an unsafe character:\n%s", r.out)
	}
}

func TestPowerShellSetsTheShellPIDAndHasNoFunctionNamedCK(t *testing.T) {
	t.Parallel()
	h := newPwshHarness(t)

	// A function named ck, that a session defined by hand, must not hide the
	// binary after the file loads.
	r := h.run(nil, "function global:ck { 'old' }\nGet-Content -Raw (Join-Path $env:INIT_DIR 'init.ps1') | Invoke-Expression\n"+
		"Write-Output ('PID=' + ($env:CK_SHELL_PID -eq ('' + $PID)))\nWrite-Output ('FUNCTION=' + (Test-Path Function:\\ck))")

	for _, want := range []string{"PID=True", "FUNCTION=False"} {
		if !strings.Contains(r.out, want+"\n") {
			t.Errorf("stdout lacks %q:\n%s\nstderr:\n%s", want, r.out, r.errOut)
		}
	}
}

// This is the PowerShell form of the test for a reused shell number. The test
// sets CK_SHELL_PID to another number, as an inherited variable does, and
// loads the file again.
func TestPowerShellRemovesTheSessionFilesOfAReusedShellNumber(t *testing.T) {
	t.Parallel()
	const plant = `$d = if ($env:OS -eq 'Windows_NT') { Join-Path $env:LOCALAPPDATA 'cloudkit\state\sessions' } else { Join-Path $env:XDG_STATE_HOME 'cloudkit/sessions' }
New-Item -ItemType Directory -Force $d | Out-Null
Set-Content -LiteralPath (Join-Path $d ($PID.ToString() + '.json')) -Value '{}'
Set-Content -LiteralPath (Join-Path $d ($PID.ToString() + '.pending.ps1')) -Value '$env:AWS_PROFILE = 1'
Set-Content -LiteralPath (Join-Path $d '1.json') -Value '{}'
`
	const load = "Get-Content -Raw (Join-Path $env:INIT_DIR 'init.ps1') | Invoke-Expression\n"
	const list = "Write-Output ('COUNT=' + @(Get-ChildItem -LiteralPath $d).Count)\nWrite-Output ('OTHER=' + (Test-Path -LiteralPath (Join-Path $d '1.json')))"
	tests := []struct {
		name string
		body string
		want string
	}{
		{"a new shell removes the files of its number", plant + "$env:CK_SHELL_PID = '1'\n" + load + list, "COUNT=1\nOTHER=True\n"},
		{"a second load in the same shell keeps its files", plant + load + list, "COUNT=3\nOTHER=True\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			// Each case has its own state folder, so the files of one case do
			// not change the result of another.
			if r := newPwshHarness(t).run(nil, tt.body); r.out != tt.want {
				t.Errorf("stdout = %q, want %q\nstderr: %s", r.out, tt.want, r.errOut)
			}
		})
	}
}

func TestPowerShellAliasRunsTheCommand(t *testing.T) {
	t.Parallel()
	h := newPwshHarness(t)

	r := h.run(nil, "ec2 ls")

	if r.args != "aws ec2 ls" {
		t.Errorf("ck args = %q, want aws ec2 ls", r.args)
	}
}
