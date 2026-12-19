package shellinit

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// oldMarkerStart and oldMarkerEnd are the markers of a block of an earlier
// form. ck treats such a block as its own: Install replaces it with a block
// between MarkerStart and MarkerEnd, and uninstall removes it.
const (
	// oldMarkerStart and oldMarkerEnd are the markers of a block of an earlier
	// form. `ck` treats such a block as its own: Install replaces it with a block
	// between MarkerStart and MarkerEnd, and uninstall removes it.
	oldMarkerStart = "# >>> ck >>>"
	oldMarkerEnd   = "# <<< ck <<<"
)

// span holds the index of the start line and of the end line of a block.
type span [2]int

// spansOf finds the blocks between two markers. A start with no end is an
// error, because removing from the start to the end of the file could delete
// the code of the user.
func spansOf(lines []string, start, end string) ([]span, error) {
	var out []span
	for i := 0; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) != start {
			continue
		}
		stop := -1
		for j := i + 1; j < len(lines); j++ {
			if strings.TrimSpace(lines[j]) == end {
				stop = j
				break
			}
		}
		if stop < 0 {
			return nil, fmt.Errorf("the file has the start marker %q and no end marker %q. Fix it by hand, then run this again", start, end)
		}
		out = append(out, span{i, stop})
		i = stop
	}
	return out, nil
}

// blocks holds the blocks of a text: the ones with MarkerStart and MarkerEnd,
// the ones with the old markers, and both in the order of the file.
type blocks struct {
	lines    []string
	current  []span
	old      []span
	combined []span
}

// findBlocks splits text into lines and finds its blocks.
func findBlocks(text string) (blocks, error) {
	b := blocks{lines: strings.Split(text, "\n")}
	var err error
	if b.current, err = spansOf(b.lines, MarkerStart, MarkerEnd); err != nil {
		return blocks{}, err
	}
	if b.old, err = spansOf(b.lines, oldMarkerStart, oldMarkerEnd); err != nil {
		return blocks{}, err
	}
	b.combined = append(append([]span{}, b.current...), b.old...)
	sort.Slice(b.combined, func(i, j int) bool { return b.combined[i][0] < b.combined[j][0] })
	return b, nil
}

// inside reports whether line i is in a block, markers included.
func (b blocks) inside(i int) bool {
	for _, s := range b.combined {
		if i >= s[0] && i <= s[1] {
			return true
		}
	}
	return false
}

// fileScan says how a startup file loads the shell file.
type fileScan struct {
	Path string
	// Block is true for a block with MarkerStart and MarkerEnd. Old is true for
	// a block with the old markers.
	Block, Old bool
	// Bare holds the lines (0-based) that load the shell file outside a block.
	// The user wrote them.
	Bare []int
}

// loads is true when the file loads the shell file in any form.
func (s fileScan) loads() bool { return s.Block || s.Old || len(s.Bare) > 0 }

// scan reads a startup file. A missing file loads nothing.
func (f finder) scan(path string) (fileScan, error) {
	text, err := readOrEmpty(path)
	if err != nil {
		return fileScan{}, err
	}
	b, err := findBlocks(text)
	if err != nil {
		return fileScan{}, fmt.Errorf("%s: %w", path, err)
	}
	s := fileScan{Path: path, Block: len(b.current) > 0, Old: len(b.old) > 0}
	re := f.loadRe()
	for i, line := range b.lines {
		if !isComment(line) && !b.inside(i) && re.MatchString(line) {
			s.Bare = append(s.Bare, i)
		}
	}
	return s, nil
}

// scanFiles lists the startup files that can load the shell file: the known
// targets, and the other startup files of the shell. A user may have put an
// old line in any of them.
func (f finder) scanFiles() []string {
	out := f.knownTargets()
	h := f.dirs.Home
	dirs := []string{h}
	if d := f.env.getenv("ZDOTDIR"); d != "" && f.shell == Zsh {
		dirs = append(dirs, d)
	}
	var names []string
	switch f.shell {
	case Zsh:
		names = []string{".zshenv", ".zprofile", ".zlogin"}
	case Bash:
		names = []string{".profile", ".bash_login"}
	}
	for _, d := range dirs {
		for _, n := range names {
			out = append(out, filepath.Join(d, n))
		}
	}
	return unique(out)
}

// loaders returns the files that load the shell file, in the order of
// scanFiles, with extra last.
func (f finder) loaders(extra string) ([]fileScan, error) {
	var out []fileScan
	for _, p := range unique(append(f.scanFiles(), extra)) {
		s, err := f.scan(p)
		if err != nil {
			return nil, err
		}
		if s.loads() {
			out = append(out, s)
		}
	}
	return out, nil
}

// shellRefs lists the ways that a line may write the path of the shell file:
// the full path, and the forms with the home folder. A user or an older
// version may have written any of them.
func (f finder) shellRefs() []string {
	file := f.shellFile()
	refs := []string{file}
	h := f.dirs.Home
	for _, sep := range []string{"/", `\`} {
		if h == "" || !strings.HasPrefix(file, h+sep) {
			continue
		}
		rel := strings.TrimPrefix(file, h+sep)
		refs = append(refs, "$HOME/"+rel, "${HOME}/"+rel, "~/"+rel)
		if f.shell == PowerShell {
			refs = append(refs, "$env:USERPROFILE/"+rel)
		}
	}
	if ad := f.env.getenv("APPDATA"); f.shell == PowerShell && ad != "" && strings.HasPrefix(file, ad+`\`) {
		refs = append(refs, "$env:APPDATA/"+strings.TrimPrefix(file, ad+`\`))
	}
	return refs
}

// pathPattern builds a regular expression for a path. A slash and a backslash
// match each other, so a Windows path matches in both forms.
func pathPattern(p string) string {
	parts := strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' })
	for i := range parts {
		parts[i] = regexp.QuoteMeta(parts[i])
	}
	lead := ""
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) {
		lead = `[\\/]`
	}
	return lead + strings.Join(parts, `[\\/]`)
}

// loadRe matches a line that loads the shell file: `source` or a dot, then the
// path, in quotes or not. The guard before it, such as [ -f ... ] &&, does not
// matter. The caller skips comment lines. The characters around the path keep
// a longer path that has this one as a prefix from matching.
func (f finder) loadRe() *regexp.Regexp {
	refs := f.shellRefs()
	alts := make([]string, len(refs))
	for i, r := range refs {
		alts[i] = pathPattern(r)
	}
	flags := ""
	if f.shell == PowerShell {
		flags = "(?i)" // the paths of Windows ignore the case
	}
	return regexp.MustCompile(flags + `(?:^|[\s;&|({])(?:source|\.)\s+["']?(?:` + strings.Join(alts, "|") + `)["']?(?:$|[\s;&|)}])`)
}

// linkInfo says what `ck` can do with a startup file that is a link.
type linkInfo struct {
	// Real is the file at the end of the chain of links. It is empty when the
	// chain points nowhere.
	Real string
	// Editable is true when Real is a regular file that the user can write,
	// and no tool builds it.
	Editable bool
	// NoEdit says why `ck` leaves the file alone, when Editable is false.
	NoEdit string
}

// defaultNixStore is the folder of the Nix store. Nix builds the files under
// it and makes them read-only, and a change there does not last.
const defaultNixStore = "/nix/store"

// nixStore returns NixStore, or the default.
func (e Env) nixStore() string {
	if e.NixStore != "" {
		return e.NixStore
	}
	return defaultNixStore
}

// inDir reports whether path is dir or is under it. It splits on the
// separator of the OS, so a Windows path with backslashes matches too.
func inDir(path, dir string) bool {
	sep := string(filepath.Separator)
	return path == dir || strings.HasPrefix(path, strings.TrimSuffix(dir, sep)+sep)
}

// inspectLink follows the whole chain of links of path and says whether `ck`
// may edit the file at the end.
func inspectLink(path, nixStore string) linkInfo {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return linkInfo{NoEdit: "the link points to a file that does not exist"}
	}
	fi, err := os.Stat(resolved)
	if err != nil {
		return linkInfo{NoEdit: "the link points to a file that does not exist"}
	}
	li := linkInfo{Real: resolved}
	switch {
	case !fi.Mode().IsRegular():
		li.NoEdit = "the link does not point to a regular file"
	case inDir(resolved, nixStore):
		li.NoEdit = "a tool such as Nix builds the file, so a change does not last"
	default:
		w, err := os.OpenFile(resolved, os.O_WRONLY, 0)
		if err != nil {
			li.NoEdit = "you cannot write the file"
			return li
		}
		_ = w.Close()
		li.Editable = true
	}
	return li
}

// linkOf returns the link that stands between `ck` and the file at path, and
// what `ck` can do with it. The link is the file itself, or the folder of a
// drop-in file of `ck`. It is empty when there is none. A drop-in folder is
// often a link into a dotfiles repo, and a write through it changes that
// repo, so it gets the same question as a linked startup file.
func linkOf(path, shell, nixStore string) (string, linkInfo) {
	if isSymlink(path) {
		return path, inspectLink(path, nixStore)
	}
	dir := filepath.Dir(path)
	if filepath.Base(path) != dropInName(shell) || !isSymlink(dir) {
		return "", linkInfo{}
	}
	return dir, inspectLinkedFolder(path, nixStore)
}

// inspectLinkedFolder says what `ck` can do with a drop-in file in a folder
// that is a link. The file may not exist yet, so it checks the folder.
func inspectLinkedFolder(path, nixStore string) linkInfo {
	realDir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return linkInfo{NoEdit: "the link points to a folder that does not exist"}
	}
	realFile := filepath.Join(realDir, filepath.Base(path))
	if _, err := os.Lstat(realFile); err == nil {
		return inspectLink(realFile, nixStore) // a plain file in the real folder
	}
	fi, err := os.Stat(realDir)
	switch {
	case err != nil || !fi.IsDir():
		return linkInfo{NoEdit: "the link does not point to a folder"}
	case inDir(realDir, nixStore):
		return linkInfo{Real: realFile, NoEdit: "a tool such as Nix builds the folder, so a change does not last"}
	case fi.Mode().Perm()&0o200 == 0:
		return linkInfo{Real: realFile, NoEdit: "you cannot write in the folder"}
	}
	return linkInfo{Real: realFile, Editable: true}
}

// setBlock puts the block in the text, in place of the first block, or at the
// end. Other blocks go away, the old markers too, so the text never ends with
// two.
func setBlock(text, block string) (string, error) {
	b, err := findBlocks(text)
	if err != nil {
		return "", err
	}
	if len(b.combined) == 0 {
		switch {
		case strings.TrimSpace(text) == "":
			return block, nil
		case strings.HasSuffix(text, "\n"):
			return text + "\n" + block, nil
		}
		return text + "\n\n" + block, nil
	}
	var out []string
	prev := 0
	for n, r := range b.combined {
		out = append(out, b.lines[prev:r[0]]...)
		if n == 0 {
			out = append(out, strings.Split(strings.TrimSuffix(block, "\n"), "\n")...)
		}
		prev = r[1] + 1
	}
	out = append(out, b.lines[prev:]...)
	return strings.Join(out, "\n"), nil
}

// removeBlock removes every block. It also removes the blank line that
// Install put in front of the block, so install then uninstall restores the
// file.
func removeBlock(text string) (string, error) {
	b, err := findBlocks(text)
	if err != nil {
		return "", err
	}
	var out []string
	prev := 0
	for _, r := range b.combined {
		keep := b.lines[prev:r[0]]
		if n := len(keep); n > 0 && keep[n-1] == "" && (r[1]+1 >= len(b.lines) || b.lines[r[1]+1] == "") {
			keep = keep[:n-1]
		}
		out = append(out, keep...)
		prev = r[1] + 1
	}
	out = append(out, b.lines[prev:]...)
	return strings.Join(out, "\n"), nil
}
