package doctor

import (
	"fmt"
	"strings"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/text"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// firstLine returns the first line of s. A tool such as gcloud prints many
// lines for one error, and a row holds one line.
func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(line)
}

// plainDetail is the detail of a check on one line, with the fix in it, for
// the plain form.
func (c Check) plainDetail() string {
	line := firstLine(c.Detail)
	if c.Hint != "" && !strings.Contains(line, c.Hint) {
		line += ". Run: " + c.Hint
	}
	return line
}

// cause is the detail of a check that did not pass, on one line, without the
// fix and the "not valid: " lead. The screen shows the fix on its own line.
func (c Check) cause() string {
	line := firstLine(c.Detail)
	if c.Hint != "" {
		line = strings.TrimSuffix(strings.TrimSuffix(line, ". Run: "+c.Hint), ". "+c.Hint)
	}
	return strings.TrimPrefix(line, "not valid: ")
}

// row turns a check into a row of the screen. A credentials check shows as
// "signed in" or "not signed in" under the badge of its cloud.
func (c Check) row() ui.Row {
	if c.Cloud == "" {
		detail := c.Detail
		if c.Result != ui.ResultOK {
			detail = c.cause()
		} else {
			detail = firstLine(detail)
		}
		name := c.Check
		if c.Section == "Shell" {
			// The section title says Shell already.
			name = strings.TrimPrefix(name, "shell ")
		}
		return ui.Row{Result: c.Result, Name: name, Detail: detail, Hint: c.Hint}
	}
	if c.Result == ui.ResultOK {
		return ui.Row{Badge: c.Cloud, Result: ui.ResultOK, Name: "signed in", Detail: c.Info}
	}
	return ui.Row{Badge: c.Cloud, Result: c.Result, Name: "not signed in", Detail: c.cause(), Hint: c.Hint}
}

// section returns the group of a check as an index of sectionTitles. A name
// with ": " is a host entry check, because HostChecks puts the alias first.
func (c Check) section() int {
	switch {
	case c.Section == "Shell":
		return 3
	case c.Cloud != "":
		return 2
	case strings.Contains(c.Check, ": "):
		return 1
	}
	return 0
}

// sectionTitles fixes the order of the groups on the screen. The function
// section gives each check an index into it.
var sectionTitles = [...]string{"Tools", "Host", "Clouds", "Shell"}

// Show writes the checks on the open rail, with a section of rows for each
// group. A group with no check shows no title. Call it for each batch of
// checks, so rows show as each batch ends.
func Show(u *ui.UI, checks []Check) error {
	var rows [len(sectionTitles)][]ui.Row
	for _, c := range checks {
		rows[c.section()] = append(rows[c.section()], c.row())
	}
	for i, title := range sectionTitles {
		if len(rows[i]) == 0 {
			continue
		}
		if err := u.Section(u.Err, strings.ToUpper(title)); err != nil {
			return err
		}
		if err := u.Rows(u.Err, rows[i]); err != nil {
			return err
		}
	}
	return nil
}

// Finish ends the rail with the counts of the checks and the first fix as the
// next command. A failed check with no fix still ends the rail with the
// failure mark, and the next command is empty.
func Finish(u *ui.UI, checks []Check) error {
	counts, next := tally(checks)
	switch {
	case counts[ui.ResultFail] > 0:
		return u.End(ui.MarkFail, fmt.Sprintf("%d ok · %s", counts[ui.ResultOK], problems(counts)), next)
	case counts[ui.ResultWarn] > 0:
		return u.End(ui.MarkWarn, fmt.Sprintf("%d ok · %s", counts[ui.ResultOK], problems(counts)), next)
	}
	return u.End(ui.MarkDone, "all checks pass", "")
}

// tally counts the results of the checks. It also returns the fix of the
// first check that did not pass and has one.
func tally(checks []Check) (counts map[ui.Result]int, next string) {
	counts = map[ui.Result]int{}
	for _, c := range checks {
		counts[c.Result]++
		if next == "" && c.Hint != "" && c.Result != ui.ResultOK {
			next = c.Hint
		}
	}
	return counts, next
}

// problems counts the failures and warnings for the end of the rail, such as
// "1 problem · 2 warnings".
func problems(counts map[ui.Result]int) string {
	var parts []string
	if n := counts[ui.ResultFail]; n > 0 {
		parts = append(parts, fmt.Sprintf("%d %s", n, text.Plural(n, "problem")))
	}
	if n := counts[ui.ResultWarn]; n > 0 {
		parts = append(parts, fmt.Sprintf("%d %s", n, text.Plural(n, "warning")))
	}
	return strings.Join(parts, " · ")
}
