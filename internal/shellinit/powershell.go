package shellinit

import "strings"

// The names of the shells for the export format and for the shell file.
const (
	// POSIX is bash and zsh.
	POSIX = "posix"
	// PowerShell is Windows PowerShell 5.1 and PowerShell 7.
	PowerShell = "powershell"
)

// ExportFor returns the lines for the shell: POSIX or PowerShell. An unknown
// name gives the POSIX lines.
func ExportFor(shell string, vars []Var) string {
	if shell == PowerShell {
		return ExportPowerShell(vars)
	}
	return Export(vars)
}

// ExportPowerShell returns the PowerShell lines that set or clear each
// variable. The value is in single quotes, so PowerShell never expands it.
func ExportPowerShell(vars []Var) string {
	var b strings.Builder
	for _, v := range vars {
		if v.Value == "" {
			b.WriteString("Remove-Item Env:" + v.Name + " -ErrorAction SilentlyContinue\n")
			continue
		}
		b.WriteString("$env:" + v.Name + " = " + quotePowerShell(v.Value) + "\n")
	}
	return b.String()
}

// quotePowerShell writes s as one string in single quotes. A single quote in
// s is doubled. PowerShell also reads the typographic quotes as single quotes,
// so they are doubled too.
func quotePowerShell(s string) string {
	r := strings.NewReplacer("'", "''", "\u2018", "\u2018\u2018", "\u2019", "\u2019\u2019", "\u201a", "\u201a\u201a", "\u201b", "\u201b\u201b")
	return "'" + r.Replace(s) + "'"
}

// PowerShellScript returns the PowerShell code for the shell file of
// PowerShell. With aliases, it adds the short names as functions, because a
// PowerShell alias cannot take arguments.
func PowerShellScript(withAliases bool) string {
	if withAliases {
		return powerShellScript + powerShellAliases
	}
	return powerShellScript
}

// powerShellAliases are the short names as functions. See PowerShellScript.
const powerShellAliases = `function global:ec2 { ck aws ec2 @args }
function global:ecs { ck aws ecs @args }
function global:gce { ck gcp gce @args }
function global:mig { ck gcp mig @args }
`

// powerShellScript is the body of the PowerShell hook. Rules that it follows:
//   - The file sets CK_SHELL_PID once. The commands of `ck` use it to name the
//     pending file of this terminal. It first removes the session file and
//     the pending file of that number, because a dead shell can have left
//     them.
//   - The hook wraps the prompt function. With no pending file, it does one
//     file test and starts no program.
//   - The hook reads the pending file with Invoke-Expression, so the
//     execution policy for scripts does not apply to it.
//   - The prompt keeps only the characters in the safe set, so a name cannot
//     add an escape sequence for the terminal.
//   - The prompt reads the variables each time it runs, so it needs no state
//     except the original prompt. With no prefix, it returns the original
//     text as it is.
//   - The file removes a function named ck, so a function that a session
//     defined by hand cannot hide the binary.
const powerShellScript = `# Cloud Kit prompt hook for PowerShell.

Remove-Item Function:\ck -ErrorAction SilentlyContinue

function global:_ck_state_dir {
  if ($env:OS -eq 'Windows_NT') {
    Join-Path $env:LOCALAPPDATA 'cloudkit\state\sessions'
  } elseif ($env:XDG_STATE_HOME) {
    Join-Path $env:XDG_STATE_HOME 'cloudkit/sessions'
  } else {
    Join-Path $HOME '.local/state/cloudkit/sessions'
  }
}

# A shell that died left files under its number, and the system can give the
# number to this shell. Remove them, so this shell starts with no session. A
# second load in the same shell keeps its files.
if ($env:CK_SHELL_PID -ne ('' + $PID)) {
  foreach ($name in @(('' + $PID + '.json'), ('' + $PID + '.pending.ps1'))) {
    $stale = Join-Path (_ck_state_dir) $name
    if (Test-Path -LiteralPath $stale) { Remove-Item -LiteralPath $stale -ErrorAction SilentlyContinue }
  }
}
$env:CK_SHELL_PID = '' + $PID

if ($null -eq $global:_ck_orig_prompt) {
  $global:_ck_orig_prompt = if (Test-Path Function:\prompt) {
    (Get-Item Function:\prompt).ScriptBlock
  } else {
    { 'PS ' + $executionContext.SessionState.Path.CurrentLocation + ('>' * ($nestedPromptLevel + 1)) + ' ' }
  }
}

function global:prompt {
  $file = Join-Path (_ck_state_dir) ($env:CK_SHELL_PID + '.pending.ps1')
  if (Test-Path -LiteralPath $file) {
    Invoke-Expression ([System.IO.File]::ReadAllText($file))
    Remove-Item -LiteralPath $file -ErrorAction SilentlyContinue
  }
  $p = ''
  if ($env:AWS_PROFILE) {
    $p = '[' + $env:AWS_PROFILE + ':' + $env:AWS_REGION + '] '
  }
  if ($env:GCLOUD_ACTIVE_CONFIG) {
    $p += '[gcloud:' + $env:GCLOUD_ACCOUNT + ':' + $env:GCLOUD_PROJECT + '] '
  }
  $p = $p -replace '[^A-Za-z0-9._@:/\[\] -]', ''
  $p + (& $global:_ck_orig_prompt)
}
`
