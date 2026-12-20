package shellinit

// This file holds the shell checks of `ck doctor` and the refresh that
// `ck update` runs. Both work from the shell file that Install writes.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshsetup"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// shellsFor lists the shells that get a shell file on the OS. Windows has
// PowerShell only. The other systems have zsh and bash.
func shellsFor(goos string) []string {
	if goos == "windows" {
		return []string{PowerShell}
	}
	return []string{Zsh, Bash}
}

// Installed reports whether any shell file of Cloud Kit exists. A file that
// the check cannot read counts as absent, so a caller that only asks never
// gets an error.
func Installed(env Env) bool {
	for _, sh := range shellsFor(env.GOOS) {
		f, err := newFinder(env, sh)
		if err != nil {
			continue
		}
		if there, err := sshsetup.Exists(f.shellFile()); err == nil && there {
			return true
		}
	}
	return false
}

// Refresh writes each shell file that exists again, for the version, so
// `ck update` brings the hook and the completion up to date. It keeps the
// aliases that the file has and writes no startup file. A shell with no file
// is skipped, because the user never asked for it. It returns the files that
// it wrote.
func Refresh(ctx context.Context, env Env, version string, completion func(shell string) (string, error)) ([]string, error) {
	var done []string
	for _, sh := range shellsFor(env.GOOS) {
		if err := ctx.Err(); err != nil {
			return done, err
		}
		f, err := newFinder(env, sh)
		if err != nil {
			return done, err
		}
		file := f.shellFile()
		there, err := sshsetup.Exists(file)
		if err != nil {
			return done, err
		}
		if !there {
			continue
		}
		old, err := readOrEmpty(file)
		if err != nil {
			return done, err
		}
		o := InstallOptions{Version: version, Aliases: HasAliases(old), Completion: completion}
		content, err := o.Content(sh)
		if err != nil {
			return done, err
		}
		if err := sshsetup.WriteFileAtomic(file, []byte(content), 0o644); err != nil {
			return done, err
		}
		done = append(done, file)
	}
	return done, nil
}

// isFolderError reports whether err holds a folderError.
func isFolderError(err error) bool {
	_, ok := errors.AsType[folderError](err)
	return ok
}

// CheckResult is one row of the shell part of `ck doctor`.
type CheckResult struct {
	Name   string
	Result ui.Result // ok or warn
	Detail string
	// FixDesc says in one line what Fix does. Both are empty when no local
	// change fixes the row.
	FixDesc string
	Fix     func(ctx context.Context) error
}

// Check returns the rows for the shell: the shell file is loaded, it is from
// this version, the prompt hook is loaded, the completion is loaded, and a
// startup file holds the line. Most rows read the CK_* variables that the
// shell file exports. They show what the running shell loaded, and not what
// is on disk. A row that a local change can fix has a Fix, which calls
// Install.
func Check(ctx context.Context, env Env, version string, completion func(shell string) (string, error)) []CheckResult {
	if err := ctx.Err(); err != nil {
		return []CheckResult{{Name: "shell file", Result: ui.ResultWarn, Detail: err.Error()}}
	}
	shell := env.getenv("CK_SHELL")
	loaded := shell != ""
	if !loaded {
		var err error
		if shell, err = ShellName(env.GOOS, env.getenv); err != nil {
			return []CheckResult{{Name: "shell file", Result: ui.ResultWarn, Detail: err.Error()}}
		}
	}
	// hint is the usual fix.
	const hint = "Run: ck shell install"
	var rows []CheckResult

	// fix builds the Fix of a row. It keeps the aliases that the file on disk
	// has, so the fix does not drop them.
	fix := func(desc string) (string, func(context.Context) error) {
		return desc, func(ctx context.Context) error {
			aliases := false
			if f, err := newFinder(env, shell); err == nil {
				old, err := readOrEmpty(f.shellFile())
				if err != nil {
					return err
				}
				aliases = HasAliases(old)
			}
			_, err := Install(ctx, env, shell, InstallOptions{Version: version, Aliases: aliases, Completion: completion})
			return err
		}
	}

	if loaded {
		rows = append(rows, CheckResult{Name: "shell file", Result: ui.ResultOK, Detail: "loaded for " + shell})
	} else {
		rows = append(rows, CheckResult{Name: "shell file", Result: ui.ResultWarn, Detail: "CK_SHELL is not set, so this shell does not load ck. " + hint})
	}

	switch have := env.getenv("CK_SHELL_VERSION"); {
	case !loaded:
		rows = append(rows, CheckResult{Name: "version", Result: ui.ResultWarn, Detail: "the shell file is not loaded"})
	case have == version:
		rows = append(rows, CheckResult{Name: "version", Result: ui.ResultOK, Detail: "ck " + version})
	default:
		r := CheckResult{Name: "version", Result: ui.ResultWarn, Detail: fmt.Sprintf("the loaded file is from %q, and ck is %q. %s", have, version, hint)}
		r.FixDesc, r.Fix = fix("write the shell file again for v" + strings.TrimPrefix(version, "v"))
		rows = append(rows, r)
	}

	switch pid := env.getenv("CK_SHELL_PID"); {
	case !loaded:
		rows = append(rows, CheckResult{Name: "hook", Result: ui.ResultWarn, Detail: "the shell file is not loaded"})
	case pid != "":
		rows = append(rows, CheckResult{Name: "hook", Result: ui.ResultOK, Detail: "prompt hook loaded, shell pid " + pid})
	default:
		r := CheckResult{Name: "hook", Result: ui.ResultWarn, Detail: "this shell has no prompt hook: it loaded an older file, so a session command cannot change it. " + hint + ", then open a new shell"}
		r.FixDesc, r.Fix = fix("write the shell file again, with the prompt hook")
		rows = append(rows, r)
	}

	if loaded && env.getenv("CK_SHELL_COMPLETION") == "1" {
		rows = append(rows, CheckResult{Name: "completion", Result: ui.ResultOK, Detail: "loaded"})
	} else {
		rows = append(rows, CheckResult{Name: "completion", Result: ui.ResultWarn, Detail: "the completion is not loaded. Open a new shell after ck shell install"})
	}

	line := CheckResult{Name: "line"}
	f, err := newFinder(env, shell)
	var held []fileScan
	if err == nil {
		held, err = f.loaders("")
	}
	switch {
	case isFolderError(err):
		// A folder in place of a startup file is not a state that Install can
		// fix, so the row fails and has no Fix.
		line.Result, line.Detail = ui.ResultFail, err.Error()
	case err != nil:
		line.Result, line.Detail = ui.ResultWarn, err.Error()
	case len(held) > 0:
		line.Result, line.Detail = ui.ResultOK, held[0].Path
	default:
		line.Result = ui.ResultWarn
		line.Detail = "no startup file loads the shell file. " + hint
		if p, err := Detect(ctx, env, shell, ""); err == nil && !p.Symlink {
			line.FixDesc, line.Fix = fix("add the ck line to " + p.Target)
		}
	}
	return append(rows, line)
}
