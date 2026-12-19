package shellinit

// This file removes `ck` from the startup files and deletes the shell file.
// It finds lines with the same match that install uses, so a line that the
// user added by hand goes too.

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
)

// LinkDest is what the link points to, as in Plan.
func (h Holder) LinkDest() string { return linkDest(h.Link, h.Path, h.Real) }

// Holder is a file that loads the shell file, with a block or with a bare
// line.
type Holder struct {
	Path string
	// Symlink is true when Path is a link, or a drop-in file of `ck` in a
	// folder that is a link. Link is that link.
	Symlink bool
	Link    string
	// Real, Editable, and NoEdit mean the same as in Plan, for a link.
	Real     string
	Editable bool
	NoEdit   string
	// Through is the yes of the user to edit Real. The caller sets it.
	Through bool
}

// canEdit is true when Removal may edit the file, as in Plan.
func (h Holder) canEdit() bool { return !h.Symlink || (h.Through && h.Editable) }

// writePath is the file that an edit changes. For a link it is the real file.
func (h Holder) writePath() string {
	if h.Symlink {
		return h.Real
	}
	return h.Path
}

// Removal says what uninstall removes.
type Removal struct {
	Shell     string
	ShellFile string
	HasFile   bool
	Targets   []Holder
	load      *regexp.Regexp
}

// Empty is true when there is nothing to remove.
func (r Removal) Empty() bool { return !r.HasFile && len(r.Targets) == 0 }

// FindInstalled finds the blocks, the lines that load the shell file, and the
// shell file. rc adds a file to the search, for a target that detection does
// not know. It changes no file.
func FindInstalled(ctx context.Context, env Env, shell, rc string) (Removal, error) {
	if err := ctx.Err(); err != nil {
		return Removal{}, err
	}
	f, err := newFinder(env, shell)
	if err != nil {
		return Removal{}, err
	}
	r := Removal{Shell: shell, ShellFile: f.shellFile(), load: f.loadRe()}
	r.HasFile, err = sshsetup.Exists(r.ShellFile)
	if err != nil {
		return Removal{}, err
	}
	held, err := f.loaders(rc)
	if err != nil {
		return Removal{}, err
	}
	for _, h := range held {
		t := Holder{Path: h.Path}
		if link, li := linkOf(h.Path, shell, env.nixStore()); link != "" {
			t.Symlink, t.Link = true, link
			t.Real, t.Editable, t.NoEdit = li.Real, li.Editable, li.NoEdit
		}
		r.Targets = append(r.Targets, t)
	}
	return r, nil
}

// Apply removes the blocks, the lines that load the shell file, and the
// shell file. It edits a link only when the user said yes (Through) and the
// real file is one that `ck` may edit. A target that it may not edit stays,
// and the shell file still goes.
func (r Removal) Apply(ctx context.Context) error {
	for _, t := range r.Targets {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !t.canEdit() {
			continue
		}
		if err := r.strip(t); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Remove(r.ShellFile); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove %s: %w", r.ShellFile, err)
	}
	return nil
}

// strip removes the loading lines from one file. It removes the file too when
// it is a drop-in file of `ck` that the removal leaves empty.
func (r Removal) strip(t Holder) error {
	path := t.writePath()
	text, err := readOrEmpty(path)
	if err != nil {
		return err
	}
	out, err := removeBlock(text)
	if err != nil {
		return fmt.Errorf("%s: %w", t.Path, err)
	}
	out = removeBare(out, r.load)
	if strings.TrimSpace(out) == "" && filepath.Base(path) == "ck."+shellExt(r.Shell) {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove %s: %w", path, err)
		}
		return nil
	}
	if out == text {
		return nil
	}
	return sshsetup.WriteFileAtomic(path, []byte(out), 0o644)
}

// removeBare removes the lines that load the shell file and are not in a
// comment. It catches a line that the user wrote by hand.
func removeBare(text string, re *regexp.Regexp) string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if !isComment(line) && re.MatchString(line) {
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}
