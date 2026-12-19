// Package doctor holds the checks of `ck doctor` and their screens. The
// `host add` command of each cloud runs them too, for the host entry that it
// wrote.
package doctor

import (
	"context"
	"fmt"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// Check is one result of `ck doctor`. Only the first three fields go to JSON.
type Check struct {
	Check  string    `json:"check"`
	Result ui.Result `json:"result"`
	Detail string    `json:"detail"`

	// The fields below shape the screen. They stay out of the JSON, so the
	// JSON keeps one form.

	// Cloud is "AWS" or "GCP" for a credentials check, and "" for others.
	Cloud string `json:"-"`
	// Info is the short text for a passing credentials check. It goes on the
	// summary line of the cloud.
	Info string `json:"-"`
	// Hint is the command that fixes the check.
	Hint string `json:"-"`
	// Section forces the group of the row. Only the shell rows set it. All
	// other rows get their group from Cloud and the name.
	Section string `json:"-"`
	// FixDesc says in one line what Fix does. `ck doctor --fix` shows it
	// before it asks.
	FixDesc string                          `json:"-"`
	Fix     func(ctx context.Context) error `json:"-"`
}

// OK returns a row with the result ok.
func OK(name, detail string) Check { return Check{Check: name, Result: ui.ResultOK, Detail: detail} }

// Warn returns a row with the result warn. Use it for a problem that does not
// block the user.
func Warn(name, detail string) Check {
	return Check{Check: name, Result: ui.ResultWarn, Detail: detail}
}

// Fail returns a row with the result fail. Use it for a problem that blocks
// the user.
func Fail(name, detail string) Check {
	return Check{Check: name, Result: ui.ResultFail, Detail: detail}
}

// ToolCheck checks that the tool t is on PATH. A missing tool fails, and its
// install hint is the fix.
func ToolCheck(r run.Runner, t run.Tool) Check {
	path, err := r.LookPath(t.Name)
	if err != nil {
		c := Fail(t.Name, "not installed. "+t.Hint)
		c.Hint = t.Hint
		return c
	}
	return OK(t.Name, path)
}

// Steps turns the checks into rows for the plain list. A row keeps the full
// name of the check, and its detail is one line with the fix in it.
func Steps(checks []Check) []ui.Row {
	rows := make([]ui.Row, len(checks))
	for i, c := range checks {
		rows[i] = ui.Row{Result: c.Result, Name: c.Check, Detail: c.plainDetail()}
	}
	return rows
}

// Failed returns the error that ends `ck doctor`, or nil when no check
// failed. A warning does not fail the run.
func Failed(checks []Check) error {
	failed := 0
	for _, c := range checks {
		if c.Result == ui.ResultFail {
			failed++
		}
	}
	if failed > 0 {
		return fmt.Errorf("doctor found %d problem(s)", failed)
	}
	return nil
}

// Report writes the checks to stdout: JSON with -o json, else the plain list.
// It returns Failed. A terminal with color gets the rail instead. See Show
// and Finish.
func Report(u *ui.UI, checks []Check) error {
	var err error
	if u.JSON {
		err = u.Print(ui.Table{}, checks)
	} else {
		err = u.Rows(u.Out, Steps(checks))
	}
	if err != nil {
		return err
	}
	return Failed(checks)
}
