package doctor

import (
	"path/filepath"
	"strings"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// ChangeStep makes a row from the text that sshsetup gives for one change.
// The first line becomes the detail. Later lines become a block, such as the
// text of a host entry. The detail drops the "[dry-run] " lead, which the
// title bar already shows, and the colon that introduces the block. It writes the home folder as ~, so a
// path fits the line. Plain keeps the whole text.
func ChangeStep(what, text, home string) ui.Row {
	first, block, _ := strings.Cut(text, "\n")
	st := ui.Row{Result: ui.ResultOK, Name: what, Plain: text}
	st.Detail = strings.TrimSuffix(strings.TrimPrefix(first, "[dry-run] "), ":")
	if home != "" {
		st.Detail = strings.ReplaceAll(st.Detail, home+string(filepath.Separator), "~/")
	}
	st.Block = block
	return st
}

// CheckStep turns a check into a row. host is the name in the title bar. With
// color the row drops it from its name, because the title says it. The plain
// form keeps it.
func CheckStep(u *ui.UI, c Check, host string) ui.Row {
	r := c.row()
	name := c.Check
	if u.Color && !u.JSON {
		name = strings.TrimPrefix(name, host+": ")
	}
	return ui.Row{
		Result: c.Result,
		Name:   name,
		Detail: r.Detail,
		Plain:  c.plainDetail(),
		Hint:   r.Hint,
	}
}

// CheckFooter chooses how the rail ends after a list of checks. The worst
// result sets the mark and the text. A failure gives the first fix as the next
// command. Otherwise the next command is next, and the text starts with
// ready.
func CheckFooter(checks []Check, ready, next string) (mark ui.Mark, text, nxt string) {
	counts, fix := tally(checks)
	switch {
	case counts[ui.ResultFail] > 0:
		return ui.MarkFail, problems(counts), fix
	case counts[ui.ResultWarn] > 0:
		return ui.MarkWarn, ready + " · " + problems(counts), next
	}
	return ui.MarkDone, ready, next
}
