package shellinit

// This file writes the shell file and the block in the target. Install is the
// one function that does both, so `ck shell install --yes` and the fix of
// `ck doctor` give the same result.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshsetup"
)

// edit rewrites a file through change. It writes only when the text changes
// or the file is missing, so a repeat run leaves the time stamp alone and a
// dotfiles tool sees no change.
func edit(path string, change func(string) (string, error)) error {
	old, err := readOrEmpty(path)
	if err != nil {
		return err
	}
	out, err := change(old)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if out == old {
		there, err := sshsetup.Exists(path)
		if err != nil {
			return err
		}
		if there {
			return nil
		}
	}
	return sshsetup.WriteFileAtomic(path, []byte(out), 0o644)
}

// Apply writes the shell file, then the block in the target. It edits a link
// only through ThroughLink. Then it writes a temp file in the folder of the
// real file and renames it over the real file, so the link stays a link. With
// removeLegacy, it removes the Legacy lines.
func (p Plan) Apply(ctx context.Context, content string, removeLegacy bool) error {
	// Check the target first, so a bad file stops the run before any write.
	if err := ctx.Err(); err != nil {
		return err
	}
	if p.canEdit() && !p.Loaded {
		old, err := readOrEmpty(p.writePath())
		if err != nil {
			return err
		}
		if _, err := setBlock(old, p.Block); err != nil {
			return fmt.Errorf("%s: %w", p.Target, err)
		}
	}
	if err := sshsetup.WriteFileAtomic(p.ShellFile, []byte(content), 0o644); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !p.canEdit() {
		return nil
	}
	for _, m := range p.Move {
		// Leave a block in a link alone. The user said yes to one file only.
		if link, _ := linkOf(m, p.Shell, defaultNixStore); link != "" {
			continue
		}
		if err := stripBlock(m, p.Shell); err != nil {
			return err
		}
	}
	err := edit(p.writePath(), func(t string) (string, error) {
		if removeLegacy {
			t = dropLegacy(t)
		}
		if p.Loaded {
			return t, nil
		}
		return setBlock(t, p.Block)
	})
	if err != nil {
		return err
	}
	if removeLegacy {
		done := map[string]bool{p.Target: true}
		for _, l := range p.Legacy {
			if l.Symlink || done[l.Path] {
				continue
			}
			done[l.Path] = true
			if err := edit(l.Path, func(t string) (string, error) { return dropLegacy(t), nil }); err != nil {
				return err
			}
		}
	}
	return nil
}

// stripBlock removes the block from a file. It removes the file too when it
// is a drop-in file of `ck` that the removal leaves empty.
func stripBlock(path, shell string) error {
	text, err := readOrEmpty(path)
	if err != nil {
		return err
	}
	out, err := removeBlock(text)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if strings.TrimSpace(out) == "" && filepath.Base(path) == "ck."+shellExt(shell) {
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

// InstallOptions are the choices of Install.
type InstallOptions struct {
	// RC is the target file. Empty means Detect chooses it.
	RC string
	// Aliases adds the short names.
	Aliases bool
	// RemoveLegacy removes the lines that load `ck` with `ck shell-init`.
	RemoveLegacy bool
	// ThroughLink lets Install edit the real file when the target is a link
	// that `ck` may edit. The caller asks the user first.
	ThroughLink bool
	// Version is the version of `ck` that the file records.
	Version string
	// Completion returns the completion code of `ck` for a shell. It is the
	// output of `ck completion`. A nil Completion leaves the completion out.
	Completion func(shell string) (string, error)
}

// Install writes the shell file and the line. `ck shell install --yes` and
// the fix of `ck doctor` both call it, so the two cannot differ.
func Install(ctx context.Context, env Env, shell string, o InstallOptions) (Plan, error) {
	p, err := Detect(ctx, env, shell, o.RC)
	if err != nil {
		return Plan{}, err
	}
	content, err := o.Content(shell)
	if err != nil {
		return Plan{}, err
	}
	p.ThroughLink = o.ThroughLink
	return p, p.Apply(ctx, content, o.RemoveLegacy)
}

// Content builds the text of the shell file from the options of Install.
func (o InstallOptions) Content(shell string) (string, error) {
	var completion string
	if o.Completion != nil {
		c, err := o.Completion(shell)
		if err != nil {
			return "", fmt.Errorf("make the completion code: %w", err)
		}
		completion = c
	}
	return Content(shell, ContentOptions{Version: o.Version, Aliases: o.Aliases, Completion: completion}), nil
}
