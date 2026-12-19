// Package shellinit writes the shell file of `ck` and the line that loads it
// from a startup file. A child process cannot change the variables or the
// prompt of its parent shell. So a command that changes the session writes
// shell code to a pending file, and a prompt hook in the shell file sources
// that file before the next prompt. The shell has no function named ck, so
// the name finds the binary. The package reads and writes the startup files
// of the user, so it plans first (Detect) and writes later (Apply).
package shellinit

import (
	"strings"
)

// aliases are short names for the commands that people run every day. They
// are opt-in, because a short name can hide another program.
const aliases = `alias ec2='ck aws ec2' ecs='ck aws ecs' gce='ck gcp gce' mig='ck gcp mig'
`

// Var is one shell variable that a command sets. An empty Value clears it.
type Var struct {
	Name  string
	Value string
}

// Export returns the lines that set or clear each variable. The value goes in
// single quotes, so the shell never expands it. A name or a profile with a
// $ or a backtick then cannot run code.
func Export(vars []Var) string {
	var b strings.Builder
	for _, v := range vars {
		if v.Value == "" {
			b.WriteString("unset " + v.Name + "\n")
			continue
		}
		b.WriteString("export " + v.Name + "=" + quoteAll(v.Value) + "\n")
	}
	return b.String()
}

// quoteAll writes s as one word in single quotes, even a plain word. One rule
// for all values is easier to check than a rule for each. A single quote in s
// ends the quotes, gets a backslash, and starts the quotes again.
func quoteAll(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Script returns the shell code for bash and zsh. With aliases, it adds the
// short names.
func Script(withAliases bool) string {
	if withAliases {
		return script + aliases
	}
	return script
}

// script is the body of the hook. Rules that it follows:
//   - The file exports CK_SHELL_PID once. The commands of ck use it to name
//     the pending file of this terminal. It first removes the session file
//     and the pending file of that number, because a dead shell can have
//     left them.
//   - The hook is the pattern of direnv: add-zsh-hook precmd in zsh, and
//     PROMPT_COMMAND in bash. With no pending file, it does one file test and
//     starts no program.
//   - The hook keeps the exit status of the last command, so $? stays true
//     for the user.
//   - The prompt keeps only the characters in the safe set, so a name cannot
//     add a prompt escape, a command substitution, or a quote.
//   - The original prompt lives in _ck_orig, which is not exported. It is
//     saved once and forgotten when the prefix is empty.
//   - The file removes a function named ck, so a function that a shell
//     defined by hand cannot hide the binary.
//
// The bracket characters are octal escapes (\133 and \135) because tr reads
// a bracket in a set as the start of a class.
const script = `# Cloud Kit prompt hook for bash and zsh.

unset -f ck 2>/dev/null

# A shell that died left files under its number, and the system can give the
# number to this shell. Remove them, so this shell starts with no session. A
# second load in the same shell keeps its files. The tests of the files are
# builtins, so a shell with no stale file starts no program.
if [ "${CK_SHELL_PID:-}" != "$$" ]; then
  for _ck_f in "${XDG_STATE_HOME:-$HOME/.local/state}/cloudkit/sessions/$$.json" \
    "${XDG_STATE_HOME:-$HOME/.local/state}/cloudkit/sessions/$$.pending.${CK_SHELL}"; do
    [ -e "$_ck_f" ] && command rm -f "$_ck_f"
  done
  unset _ck_f
fi
export CK_SHELL_PID=$$

_ck_prompt() {
  local _ck_p=''
  if [ -n "${AWS_PROFILE:-}" ]; then
    _ck_p="[${AWS_PROFILE}:${AWS_REGION:-}] "
  fi
  if [ -n "${GCLOUD_ACTIVE_CONFIG:-}" ]; then
    _ck_p="${_ck_p}[gcloud:${GCLOUD_ACCOUNT:-}:${GCLOUD_PROJECT:-}] "
  fi
  _ck_p=$(printf '%s' "$_ck_p" | LC_ALL=C tr -cd 'A-Za-z0-9._@:/\133\135 -')
  if [ -n "$_ck_p" ]; then
    if [ -z "${_ck_orig+x}" ]; then
      if [ -n "${ZSH_VERSION:-}" ]; then _ck_orig="${PROMPT-}"; else _ck_orig="${PS1-}"; fi
    fi
    if [ -n "${ZSH_VERSION:-}" ]; then PROMPT="${_ck_p}${_ck_orig}"; else PS1="${_ck_p}${_ck_orig}"; fi
  elif [ -n "${_ck_orig+x}" ]; then
    if [ -n "${ZSH_VERSION:-}" ]; then PROMPT="$_ck_orig"; else PS1="$_ck_orig"; fi
    unset _ck_orig
  fi
}

_ck_hook() {
  local _ck_status=$?
  local _ck_file="${XDG_STATE_HOME:-$HOME/.local/state}/cloudkit/sessions/${CK_SHELL_PID}.pending.${CK_SHELL}"
  if [ -f "$_ck_file" ]; then
    . "$_ck_file"
    command rm -f "$_ck_file"
    _ck_prompt
  fi
  return $_ck_status
}

if [ -n "${ZSH_VERSION:-}" ]; then
  autoload -Uz add-zsh-hook
  add-zsh-hook precmd _ck_hook
elif [[ ";${PROMPT_COMMAND[*]:-};" != *";_ck_hook;"* ]]; then
  if [[ "$(declare -p PROMPT_COMMAND 2>&1)" == "declare -a"* ]]; then
    PROMPT_COMMAND=(_ck_hook "${PROMPT_COMMAND[@]}")
  else
    PROMPT_COMMAND="_ck_hook${PROMPT_COMMAND:+;$PROMPT_COMMAND}"
  fi
fi
`
