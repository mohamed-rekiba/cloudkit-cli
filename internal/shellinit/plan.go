package shellinit

// This file holds the Plan that Detect returns and that Apply carries out. A
// Plan is plain data, so the command can show it and ask before any write,
// and a test can check it with no file.

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/text"
)

// The markers around the line that `ck` adds to a startup file. Uninstall and
// a refresh find the block by them, so the text must not change.
const (
	MarkerStart = "# >>> Cloud Kit >>>"
	MarkerEnd   = "# <<< Cloud Kit <<<"
)

// Plan says what install does. Detect fills it, and Apply carries it out.
type Plan struct {
	Shell string
	// ShellFile is the file that Cloud Kit owns. It holds the prompt hook.
	ShellFile string
	// Target is the file that holds the marked block.
	Target string
	// Reason says why Detect chose the target. The question to the user shows
	// it.
	Reason string
	// Line is the line that loads the shell file. Block is that line with the
	// two markers around it.
	Line  string
	Block string
	// Present is true when the target already holds the block.
	Present bool
	// OldBlock is true when the target holds a block with the markers of an
	// older version. Apply replaces it with Block.
	OldBlock bool
	// Loaded is true when a line in the target loads the shell file with no
	// markers around it, for example a line that the user wrote. Apply adds
	// nothing to the target then.
	Loaded bool
	// Symlink is true when the target is a link, or a drop-in file in a folder
	// that is a link. Link is that link. Real is the file at the end of the chain
	// of links, and it is empty when the chain points nowhere. Editable is true
	// when `ck` may edit Real after a yes. NoEdit says why it may not.
	Symlink  bool
	Link     string
	Real     string
	Editable bool
	NoEdit   string
	// ThroughLink is the yes of the user to edit Real. Apply edits Real only
	// when it is set and Editable is true. A link usually leads to a file in the
	// dotfiles of the user, and an edit there changes more than one machine.
	ThroughLink bool
	// Changes is true when Apply changes the target.
	Changes bool
	// DropIn is true when the target is a file that only `ck` uses, so Apply
	// may delete it whole.
	DropIn bool
	// Move lists the other files that hold a block. Apply removes the block
	// there, so only one file loads the shell file.
	Move []string
	// Legacy lists the old lines that load `ck` with `ck shell-init`.
	Legacy []Legacy
}

// Summary describes the plan in text, for --print and for the question.
func (p Plan) Summary() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Shell:      %s\n", p.Shell)
	fmt.Fprintf(&b, "Shell file: %s\n", p.ShellFile)
	fmt.Fprintf(&b, "Target:     %s (%s)\n", p.Target, p.Reason)
	switch {
	case p.Loaded:
		b.WriteString("A line there loads the shell file already, so ck adds nothing.\n")
		return p.summaryTail(&b)
	case p.Symlink && !p.Changes:
		b.WriteString("The block is there, and ck changes nothing in it:\n")
	case p.Symlink && p.Editable:
		fmt.Fprintf(&b, "%s is a link to %s. ck asks before it adds the block there:\n", filepath.Base(p.Link), p.LinkDest())
	case p.Symlink:
		fmt.Fprintf(&b, "ck does not edit it: %s. Add this to the source of your dotfiles:\n", p.NoEdit)
	case p.OldBlock:
		b.WriteString("The old ck block becomes this block:\n")
	case p.Present:
		b.WriteString("The block is there. ck writes it again:\n")
	default:
		b.WriteString("The block:\n")
	}
	b.WriteString(text.Indent(p.Block) + "\n")
	return p.summaryTail(&b)
}

// summaryTail adds the lines for the blocks to move and the old lines. An
// old line in a link is for the user to remove, because `ck` does not edit
// through a link without a yes.
func (p Plan) summaryTail(b *strings.Builder) string {
	for _, m := range p.Move {
		fmt.Fprintf(b, "Remove the block from: %s\n", m)
	}
	for _, l := range p.Legacy {
		if l.Symlink {
			fmt.Fprintf(b, "Old line in %s (a symlink, so remove it by hand): %s\n", l.Path, l.Text)
			continue
		}
		fmt.Fprintf(b, "Old line in %s (line %d, ck removes it with a yes): %s\n", l.Path, l.Line, l.Text)
	}
	return b.String()
}

// HasLegacy reports whether `ck` can remove an old line. A line in a link is
// not one that it can remove.
func (p Plan) HasLegacy() bool {
	for _, l := range p.Legacy {
		if !l.Symlink {
			return true
		}
	}
	return false
}

// LinkDest is what the link points to: the real file, or for a link to a
// folder, the real folder.
func (p Plan) LinkDest() string { return linkDest(p.Link, p.Target, p.Real) }

// linkDest picks the file or the folder. When the link is the target itself,
// it points to the file. Else a folder in the path is the link, and the
// folder of the real file is what it points to.
func linkDest(link, path, realFile string) string {
	if link != path {
		return filepath.Dir(realFile)
	}
	return realFile
}

// writePath is the file that Apply edits: the target, or the real file at the
// end of its links.
func (p Plan) writePath() string {
	if p.Symlink {
		return p.Real
	}
	return p.Target
}

// canEdit is true when Apply may edit the target: it is not a link, or the
// user said yes to the edit of the real file.
func (p Plan) canEdit() bool { return !p.Symlink || (p.ThroughLink && p.Editable) }
