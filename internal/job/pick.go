package job

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// Prompter is the small view of the terminal that Pick uses. A test swaps it
// for a fake, so no test needs a real prompt.
type Prompter interface {
	// CanPick says whether a person can answer. It needs a terminal, and
	// JSON output must be off, because a script cannot answer a prompt.
	CanPick() bool
	// Choose shows the rows and returns the index of the one the user took.
	Choose(ctx context.Context, c ui.Choices) (int, error)
}

// NewPrompter makes the Prompter of a run. It draws the pick list on u, the UI
// of the command, so the answer line stays on the rail of the command.
func NewPrompter(f *app.Factory, u *ui.UI) Prompter { return factoryPrompter{f: f, u: u} }

type factoryPrompter struct {
	f *app.Factory
	u *ui.UI
}

func (p factoryPrompter) CanPick() bool { return p.f.CanPick() }

func (p factoryPrompter) Choose(ctx context.Context, c ui.Choices) (int, error) {
	return p.u.ChooseRow(ctx, c)
}

// NameRequiredError means the user gave no name and no pick list can show.
// A caller that wants to add to the message finds this type with errors.As.
type NameRequiredError struct {
	// What is the kind of thing that needs a name, such as "instance".
	What string
}

func (e *NameRequiredError) Error() string {
	return fmt.Sprintf("name the %s. There is no pick list without a terminal, or with -o json", e.What)
}

// Need runs first in a command whose name is optional. It fails before any
// cloud call when there is no name and no way to ask, so the user does not
// wait for a call that cannot help. The error names the command that lists
// the names. Pick can name the choices too, but only after it has them.
func Need(p Prompter, lk Lookup, ref string) error {
	return NeedName(p, lk.What, lk.Hint, ref)
}

// NeedName does the work of Need for a command that has no Lookup. what is
// the kind of argument, and listCmd is the command that shows the names.
// The error is a *NameRequiredError.
func NeedName(p Prompter, what, listCmd, ref string) error {
	if ref != "" || p.CanPick() {
		return nil
	}
	return noTerminalError(what, listCmd, nil)
}

// noTerminalError is the error of a pick list that no terminal can show. It
// names the choices when it has them, so a script knows what to pass.
func noTerminalError(what, listCmd string, list []Choice) error {
	var err error = &NameRequiredError{What: what}
	if len(list) > 0 {
		names := make([]string, len(list))
		for i, c := range list {
			names[i] = c.Label
			if names[i] == "" {
				names[i] = c.Value
			}
		}
		err = fmt.Errorf("%w\nName one of these:\n  %s", err, strings.Join(names, "\n  "))
	}
	return ui.Hint(err, listCmd)
}

// wanted keeps the choices in the state that lk.Want names.
func wanted(lk Lookup, list []Choice) []Choice {
	var fit []Choice
	for _, c := range list {
		if lk.Want == "" || c.State == lk.Want {
			fit = append(fit, c)
		}
	}
	return fit
}

// Pick returns the one choice to act on. A ref that matches one choice wins.
// With no ref, or a ref that matches many, the user picks from a list of the
// choices in the state lk.Want. With lk.AutoPick, a list of one skips the
// prompt. When nothing fits, the error carries a hint with the next
// command.
func Pick(ctx context.Context, p Prompter, lk Lookup, ref string) (Choice, error) {
	if !lk.AutoPick {
		if err := Need(p, lk, ref); err != nil {
			return Choice{}, err
		}
	}
	list, err := lk.fetch(ctx, ref)
	if err != nil {
		return Choice{}, err
	}
	if ref != "" {
		switch len(list) {
		case 0:
			return Choice{}, ui.Hint(fmt.Errorf("no %s named %q%s", lk.What, ref, lk.target()), lk.Hint)
		case 1:
			return list[0], nil
		}
		title := fmt.Sprintf("%d %ss are named %q. Pick one", len(list), lk.What, ref)
		i, err := p.Choose(ctx, choices(title, lk, list))
		if err != nil {
			return Choice{}, err
		}
		return list[i], nil
	}

	stopped := false
	for _, c := range list {
		stopped = stopped || c.State == StateStopped
	}
	fit := wanted(lk, list)
	if len(fit) == 0 {
		return Choice{}, noChoiceError(lk, len(list) == 0, stopped)
	}
	if lk.AutoPick && len(fit) == 1 {
		return fit[0], nil
	}
	if lk.AutoPick && !p.CanPick() {
		return Choice{}, noTerminalError(lk.What, lk.Hint, fit)
	}
	title := lk.Title
	if title == "" {
		title = "Pick a" + article(lk.What) + " " + lk.What
	}
	i, err := p.Choose(ctx, choices(title, lk, fit))
	if err != nil {
		return Choice{}, err
	}
	return fit[i], nil
}

// article gives "n" after "a" for a word that starts with a vowel: "Pick an
// instance", "Pick a cluster".
func article(word string) string {
	if word != "" && strings.ContainsAny(word[:1], "aeiou") {
		return "n"
	}
	return ""
}

// noChoiceError words the error for an empty list. The text and the hint
// depend on why it is empty: nothing exists, or only the other state does.
func noChoiceError(lk Lookup, none, stopped bool) error {
	empty := lk.Hint
	if lk.EmptyHint != "" {
		empty = lk.EmptyHint
	}
	switch {
	case none:
		if target := lk.target(); target != "" {
			return ui.Hint(fmt.Errorf("no %s%s%s", qualified(lk), lk.What, target), empty)
		}
		return ui.Hint(fmt.Errorf("no %s found", lk.What), empty)
	case lk.Want == StateStopped:
		return ui.Hint(fmt.Errorf("no stopped %s: all are running", lk.What), lk.Hint)
	case lk.Want == StateRunning && stopped && lk.StartHint != "":
		return ui.Hint(fmt.Errorf("no running %s: all are stopped", lk.What), lk.StartHint)
	}
	return ui.Hint(fmt.Errorf("no %s %s", lk.Want, lk.What), lk.Hint)
}

// qualified returns the qualifier plus a space, so the caller can put it in
// front of a word. It returns "" when lk has none.
func qualified(lk Lookup) string {
	if lk.Qualifier == "" {
		return ""
	}
	return lk.Qualifier + " "
}

// choices builds the rows of the pick list. A choice shows its cells first,
// then its label, then its value. The header shows only when a row has more
// than one column, because one column needs no title.
func choices(title string, lk Lookup, list []Choice) ui.Choices {
	rows := make([][]string, len(list))
	for i, c := range list {
		switch {
		case len(c.Cells) > 0:
			rows[i] = c.Cells
		case c.Label != "":
			rows[i] = []string{c.Label}
		default:
			rows[i] = []string{c.Value}
		}
	}
	c := ui.Choices{Title: title, Rows: rows, Current: -1}
	if lk.Current != nil {
		if cur := lk.Current(); cur != "" {
			c.Current = slices.IndexFunc(list, func(ch Choice) bool { return ch.Value == cur })
		}
	}
	if len(rows) > 0 && len(rows[0]) > 1 {
		c.Header = lk.Header
	}
	return c
}
