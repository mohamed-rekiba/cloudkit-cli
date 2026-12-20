package shellinit

// This file decides where `ck shell install` writes: the shell, the startup
// file, the drop-in folder, and the line that loads the shell file. It reads
// files and never writes one, so a dry run and a real run agree.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshsetup"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// The names of the shells that read the POSIX shell file. PowerShell is in
// powershell.go.
const (
	Zsh  = "zsh"
	Bash = "bash"
)

// Env holds everything that detection reads from outside: the OS, the
// environment, and the PowerShell profile. A test fills it with a fake home
// folder and a fake environment, so no test reads the real startup files.
type Env struct {
	GOOS   string
	Getenv func(string) string
	// PowerShellProfile returns $PROFILE as pwsh reports it. It needs a
	// PowerShell start, so the caller passes it only when pwsh is there. A nil
	// function, or an error, gives the documented default path.
	PowerShellProfile func() (string, error)
	// NixStore is the folder that a tool such as Nix builds files in. Those
	// files are read-only, so `ck` does not edit a file that a link leads to
	// there. Empty means /nix/store.
	NixStore string
}

// getenv reads the environment and treats a nil Getenv as empty.
func (e Env) getenv(k string) string {
	if e.Getenv == nil {
		return ""
	}
	return e.Getenv(k)
}

// dirs finds the folders of the user with the same rules as the SSH files.
func (e Env) dirs() (sshsetup.Dirs, error) { return sshsetup.NewDirs(e.GOOS, e.getenv) }

// ShellName picks the shell. Windows has PowerShell. Elsewhere the basename
// of SHELL decides, because SHELL holds a path such as /bin/zsh. The login
// shell may differ from the shell that runs now, so install also takes a
// shell name from the user.
func ShellName(goos string, getenv func(string) string) (string, error) {
	if goos == "windows" {
		return PowerShell, nil
	}
	sh := getenv("SHELL")
	switch filepath.Base(sh) {
	case Zsh:
		return Zsh, nil
	case Bash:
		return Bash, nil
	}
	if sh == "" {
		return "", errors.New("cannot tell your shell: SHELL is not set. Name it: zsh, bash, or powershell")
	}
	return "", fmt.Errorf("cannot use the shell in SHELL (%s). Name one: zsh, bash, or powershell", filepath.Base(sh))
}

// shellExt is the file extension of the shell file of a shell.
func shellExt(shell string) string {
	if shell == PowerShell {
		return "ps1"
	}
	return shell
}

// validShell rejects a name that has no shell file.
func validShell(shell string) error {
	switch shell {
	case Zsh, Bash, PowerShell:
		return nil
	}
	return fmt.Errorf("unknown shell %q: use zsh, bash, or powershell", shell)
}

// finder knows the paths for one shell. It holds the OS and the environment,
// and it touches no file by itself.
type finder struct {
	env   Env
	dirs  sshsetup.Dirs
	shell string
}

func newFinder(env Env, shell string) (finder, error) {
	if err := validShell(shell); err != nil {
		return finder{}, err
	}
	d, err := env.dirs()
	if err != nil {
		return finder{}, err
	}
	return finder{env: env, dirs: d, shell: shell}, nil
}

// shellFile is the file that Cloud Kit owns. It holds the hook, and a
// startup file only loads it.
func (f finder) shellFile() string { return f.dirs.ShellFile("ck." + shellExt(f.shell)) }

func (f finder) goos() string { return f.env.GOOS }

// psProfile returns the PowerShell profile. Without a reported path it
// falls back to the documented one for the OS, so a user who has never run
// pwsh still gets a target.
func (f finder) psProfile() string {
	if f.env.PowerShellProfile != nil {
		if p, err := f.env.PowerShellProfile(); err == nil && strings.TrimSpace(p) != "" {
			return strings.TrimSpace(p)
		}
	}
	if f.dirs.Windows {
		return f.dirs.Home + `\Documents\PowerShell\Microsoft.PowerShell_profile.ps1`
	}
	return filepath.Join(f.dirs.Config, "powershell", "Microsoft.PowerShell_profile.ps1")
}

// zdotdirRC returns the .zshrc in ZDOTDIR. zsh reads it there and not in
// the home folder, so a user with ZDOTDIR set never reads ~/.zshrc.
func (f finder) zdotdirRC() string {
	if d := f.env.getenv("ZDOTDIR"); d != "" {
		return filepath.Join(d, ".zshrc")
	}
	return ""
}

// rcFiles lists the startup files that can hold the block or an old line.
// Bash reads .bash_profile in a login shell and .bashrc in other shells, so
// both count.
func (f finder) rcFiles() []string {
	h := f.dirs.Home
	switch f.shell {
	case Zsh:
		out := []string{filepath.Join(h, ".zshrc")}
		if z := f.zdotdirRC(); z != "" {
			out = append(out, z)
		}
		return out
	case Bash:
		return []string{filepath.Join(h, ".bashrc"), filepath.Join(h, ".bash_profile")}
	}
	return []string{f.psProfile()}
}

// omzCustom is the custom folder of Oh My Zsh. Oh My Zsh loads every .zsh
// file there, which makes it a drop-in folder. It comes from ZSH_CUSTOM, or
// from $ZSH/custom when that folder exists.
func (f finder) omzCustom() string {
	if f.shell != Zsh {
		return ""
	}
	if c := f.env.getenv("ZSH_CUSTOM"); c != "" {
		return c
	}
	if z := f.env.getenv("ZSH"); z != "" {
		c := filepath.Join(z, "custom")
		if fi, err := os.Stat(c); err == nil && fi.IsDir() {
			return c
		}
	}
	return ""
}

// folder is a drop-in folder that a startup file loads with a glob. pattern
// is the text that the glob has, and dir is the folder on disk.
type folder struct{ pattern, dir string }

// folders lists the drop-in folders that are in common use for the shell.
func (f finder) folders() []folder {
	h := f.dirs.Home
	switch f.shell {
	case Zsh:
		cfg := f.env.getenv("XDG_CONFIG_HOME")
		if cfg == "" {
			cfg = filepath.Join(h, ".config")
		}
		return []folder{
			{".zshrc.d", filepath.Join(h, ".zshrc.d")},
			{"zsh/conf.d", filepath.Join(cfg, "zsh", "conf.d")},
		}
	case Bash:
		return []folder{{".bashrc.d", filepath.Join(h, ".bashrc.d")}}
	}
	return nil
}

// dropInName is the file name that ck uses in a drop-in folder. The
// extension shows to the glob of the startup file: a glob such as *.zsh must
// match it.
func dropInName(shell string) string { return "ck." + shellExt(shell) }

// dropInName is the drop-in file name for the shell of f.
func (f finder) dropInName() string { return dropInName(f.shell) }

// knownTargets lists every file that can hold the block. Uninstall and the
// check search all of them, because the user may have moved the block.
func (f finder) knownTargets() []string {
	out := f.rcFiles()
	if c := f.omzCustom(); c != "" {
		out = append(out, filepath.Join(c, f.dropInName()))
	}
	for _, fo := range f.folders() {
		out = append(out, filepath.Join(fo.dir, f.dropInName()))
	}
	return unique(out)
}

// unique drops empty and repeated strings and keeps the order.
func unique(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// folderError marks a startup file that is a folder, or a link to one.
// Doctor finds it with errors.AsType and shows a fail row, because a later
// run of install cannot fix it.
type folderError struct{ error }

// Unwrap returns the wrapped error.
func (e folderError) Unwrap() error { return e.error }

// errIfFolder returns a folderError when path is a folder, or a link to one.
// It runs before a read or a write, so `ck` never writes into or over a
// folder.
func errIfFolder(path string) error {
	fi, err := os.Stat(path)
	if err != nil || !fi.IsDir() {
		return nil // a missing path is empty text, and another error shows at the read
	}
	what := path + " is a folder, not a file"
	if isSymlink(path) {
		if dest, err := filepath.EvalSymlinks(path); err == nil {
			what = path + " is a link to a folder (" + dest + "), not to a file"
		}
	}
	return folderError{ui.Hint(errors.New(what+". Move it away, or point it at a file, then run this again. To use another startup file, pass it with --rc"), "ck shell install --help")}
}

// readOrEmpty reads a startup file. A missing file is empty text, because
// install may create it. Any other error is an error. A folder gives an error
// that names the folder and the fix.
func readOrEmpty(path string) (string, error) {
	if err := errIfFolder(path); err != nil {
		return "", err
	}
	b, err := os.ReadFile(path) //nolint:gosec // G304: the path is a startup file under the home folder, or --rc
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	return string(b), nil
}

// isSymlink reports whether path itself is a link. It does not follow the
// link.
func isSymlink(path string) bool {
	fi, err := os.Lstat(path)
	return err == nil && fi.Mode()&os.ModeSymlink != 0
}

// isComment reports whether a line of a startup file is a comment. A line
// that is commented out loads nothing, so detection skips it.
func isComment(line string) bool { return strings.HasPrefix(strings.TrimSpace(line), "#") }

// sourcedFolder returns the drop-in folder that the startup file loads with
// a glob, or an empty string. A glob with an extension that is not that of the
// shell file, such as *.sh, skips ck.zsh, so it does not count.
func (f finder) sourcedFolder(rcText string) string {
	for _, fo := range f.folders() {
		re := regexp.MustCompile(regexp.QuoteMeta(fo.pattern) + `["']?/\*(\.[A-Za-z0-9]+)?`)
		for _, line := range strings.Split(rcText, "\n") {
			if isComment(line) {
				continue
			}
			m := re.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			if m[1] != "" && m[1] != "."+shellExt(f.shell) {
				continue // the glob skips ck.zsh or ck.bash
			}
			return fo.dir
		}
	}
	return ""
}

// sourcesBashrc matches a line of .bash_profile that loads .bashrc.
var sourcesBashrc = regexp.MustCompile(`\.bashrc\b`)

// sourcesFile reports whether a line of text, that is not a comment, matches
// re.
func sourcesFile(text string, re *regexp.Regexp) bool {
	for _, line := range strings.Split(text, "\n") {
		if !isComment(line) && re.MatchString(line) {
			return true
		}
	}
	return false
}

// Detect finds where install writes. rc, when set, is the target and skips
// the search. It reads files and writes none.
func Detect(ctx context.Context, env Env, shell, rc string) (Plan, error) {
	if err := ctx.Err(); err != nil {
		return Plan{}, err
	}
	f, err := newFinder(env, shell)
	if err != nil {
		return Plan{}, err
	}
	p := Plan{Shell: shell, ShellFile: f.shellFile()}
	if p.Line, err = f.line(); err != nil {
		return Plan{}, err
	}
	p.Block = MarkerStart + "\n" + p.Line + "\n" + MarkerEnd + "\n"

	scans, err := f.loaders(rc)
	if err != nil {
		return Plan{}, err
	}
	var marked, bare []fileScan
	for _, sc := range scans {
		if sc.Block || sc.Old {
			marked = append(marked, sc)
		} else {
			bare = append(bare, sc)
		}
	}
	switch {
	case rc != "":
		p.Target, p.Reason = rc, "the --rc flag"
		for _, m := range marked {
			if m.Path != rc {
				p.Move = append(p.Move, m.Path)
			}
		}
	case len(marked) > 0:
		p.Target, p.Reason = marked[0].Path, "the line is already there"
		for _, m := range marked[1:] {
			p.Move = append(p.Move, m.Path)
		}
	case len(bare) > 0:
		p.Target, p.Reason = bare[0].Path, "a line there loads the shell file already"
	default:
		p.Target, p.Reason, err = f.chooseTarget()
		if err != nil {
			return Plan{}, err
		}
	}
	for _, sc := range scans {
		if sc.Path == p.Target {
			p.Present, p.OldBlock = sc.Block, sc.Old
			p.Loaded = !sc.Block && !sc.Old && len(sc.Bare) > 0
		}
	}
	if link, li := linkOf(p.Target, shell, env.nixStore()); link != "" {
		p.Symlink, p.Link = true, link
		p.Real, p.Editable, p.NoEdit = li.Real, li.Editable, li.NoEdit
		p.Reason = "a symlink: " + p.Reason
	}
	if !p.Loaded {
		old, err := readOrEmpty(p.Target)
		if err != nil {
			return Plan{}, err
		}
		updated, err := setBlock(old, p.Block)
		if err != nil {
			return Plan{}, fmt.Errorf("%s: %w", p.Target, err)
		}
		p.Changes = updated != old
	}
	p.DropIn = filepath.Base(p.Target) == f.dropInName()
	p.Legacy, err = f.legacy(p.Target)
	return p, err
}

// chooseTarget picks a target when no file has the line yet. The order is:
// PowerShell profile, the custom folder of Oh My Zsh, a drop-in folder that
// the startup file already loads, and last the startup file. A drop-in file
// needs no edit of a file that the user keeps by hand.
func (f finder) chooseTarget() (target, reason string, err error) {
	if f.shell == PowerShell {
		return f.psProfile(), "the PowerShell profile", nil
	}
	if c := f.omzCustom(); c != "" {
		return filepath.Join(c, f.dropInName()), "Oh My Zsh loads each .zsh file in " + c, nil
	}
	rc, why, err := f.defaultRC()
	if err != nil {
		return "", "", err
	}
	text, err := readOrEmpty(rc)
	if err != nil {
		return "", "", err
	}
	if dir := f.sourcedFolder(text); dir != "" {
		return filepath.Join(dir, f.dropInName()), rc + " loads each file in " + dir, nil
	}
	return rc, why, nil
}

// defaultRC is the startup file when nothing else applies. On macOS a
// Terminal window starts a login shell, so bash reads .bash_profile and not
// .bashrc. The block goes into .bashrc only when .bash_profile loads it.
func (f finder) defaultRC() (path, why string, err error) {
	h := f.dirs.Home
	switch f.shell {
	case Zsh:
		if z := f.zdotdirRC(); z != "" {
			return z, "ZDOTDIR is set", nil
		}
		return filepath.Join(h, ".zshrc"), "the end of .zshrc", nil
	}
	if f.goos() == "darwin" {
		bp := filepath.Join(h, ".bash_profile")
		text, err := readOrEmpty(bp)
		if err != nil {
			return "", "", err
		}
		if sourcesFile(text, sourcesBashrc) {
			return filepath.Join(h, ".bashrc"), ".bash_profile loads .bashrc, and bash on macOS reads .bash_profile", nil
		}
		return bp, "bash on macOS reads .bash_profile", nil
	}
	return filepath.Join(h, ".bashrc"), "the end of .bashrc", nil
}

// line is the line that loads the shell file. It has a guard, so a missing
// file does not print an error at each start. A path that has a character
// that the line cannot quote is an error and is never guessed. A path under
// the home folder uses $HOME. On Windows the bash and zsh line is for Git
// Bash: the path has forward slashes, as the Include line of SSH has. A
// PowerShell path under %APPDATA% uses $env:APPDATA.
func (f finder) line() (string, error) {
	file := f.shellFile()
	if f.shell == PowerShell {
		if ad := f.env.getenv("APPDATA"); f.dirs.Windows && ad != "" && strings.HasPrefix(file, ad+`\`) {
			ref := `$env:APPDATA\` + strings.TrimPrefix(file, ad+`\`)
			return psLine(`"` + ref + `"`), nil
		}
		if h := f.dirs.Home; !f.dirs.Windows && strings.HasPrefix(file, h+"/") {
			return psLine(`"$HOME/` + strings.TrimPrefix(file, h+"/") + `"`), nil
		}
		if strings.Contains(file, "'") {
			return "", fmt.Errorf("the path %s has a quote that the profile line cannot hold", file)
		}
		return psLine("'" + file + "'"), nil
	}
	ref, home := file, f.dirs.Home
	if f.dirs.Windows || filepath.Separator == '\\' {
		// Git Bash reads C:/Users/me, and its $HOME is /c/Users/me. $HOME/x
		// works in Git Bash and for a native program, so the line uses it.
		// A test may build Unix dirs on a Windows host, and then the paths
		// still have backslashes.
		ref, home = strings.ReplaceAll(file, `\`, "/"), strings.ReplaceAll(home, `\`, "/")
	}
	if rel, ok := cutHome(ref, home, f.dirs.Windows); ok {
		ref = "$HOME/" + rel
	}
	if strings.ContainsAny(strings.ReplaceAll(ref, "$HOME", ""), "\"$`\\\n") {
		return "", fmt.Errorf("the path %s has a character that the line cannot hold", file)
	}
	return `[ -f "` + ref + `" ] && source "` + ref + `"`, nil
}

// cutHome returns the part of file after the home folder, when file is under
// it. Both paths hold forward slashes. The paths of Windows ignore the case.
func cutHome(file, home string, fold bool) (string, bool) {
	home = strings.TrimRight(home, "/")
	n := len(home) + 1
	if home == "" || len(file) < n || file[n-1] != '/' {
		return "", false
	}
	same := file[:n-1] == home
	if fold {
		same = strings.EqualFold(file[:n-1], home)
	}
	return file[n:], same
}

// psLine builds the PowerShell form of the guarded line.
func psLine(quoted string) string { return "if (Test-Path " + quoted + ") { . " + quoted + " }" }
