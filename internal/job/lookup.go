package job

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
)

// Choice is one thing that a lookup found: an instance, a region, a cluster.
// It holds plain data only, so a plugin can send it over gRPC.
type Choice struct {
	// Value is the word that the user types and that the command receives.
	Value string
	// Key separates choices with the same Value, such as two instances with
	// one name. The builder uses it to map a choice back to its own data.
	Key string
	// Aliases are other words for the same thing, such as the ID of an
	// instance. Completion offers them. Find decides what matches.
	Aliases []string
	// Label is a one-line name. A pick list shows it when Cells is empty. The
	// error for a missing terminal lists it too, so the user sees the options.
	Label string
	// Cells are the columns of one row in a pick list. The list pads each
	// column to its widest cell.
	Cells []string
	// Detail is the help text that a shell shows next to the value.
	Detail string
	// State lets Want filter by state. Only instances set it.
	State State
}

// Lookup holds everything that one kind of argument needs: the search, the
// pick list, the completion, and the hint in the error. A command fills in a
// Lookup and writes none of those itself.
type Lookup struct {
	// Kind goes into the tag of the command.
	Kind Kind
	// What names one thing in an error message, such as "instance".
	What string
	// Title heads the pick list. Empty gives "Pick a" and What, with "an" before
	// a vowel. A word such as "SSO profile" reads wrong that way, so it sets
	// its own title.
	Title string
	// Hint is the command that shows the things, such as "ck aws ec2 ls".
	Hint string
	// EmptyHint replaces Hint when no thing exists. Empty keeps Hint.
	EmptyHint string
	// StartHint is the command that starts an instance. The error uses it when
	// the list wants running instances and all are stopped.
	StartHint string
	// Header names the columns of Cells. A list of several columns needs it.
	Header []string
	// Want keeps only the choices in this state in a pick list. Empty keeps
	// all. A name that the user types skips the filter.
	Want State
	// Qualifier goes before What in the error for an empty list with a Target,
	// as in "no running task in cluster my-cluster".
	Qualifier string
	// Target says where the lookup searches, such as "in cluster my-cluster".
	// The error of Pick adds it. It is a func so that it reads the flags when
	// the error is made, not when the Lookup is built. Nil or empty means none.
	Target func() string
	// Current returns the value that is in use, such as the profile of the
	// session. The pick list marks that row and starts the cursor on it. Nil
	// or empty means none.
	Current func() string
	// Timeout limits each call of Find and each completion. It is a func because
	// the Lookup is built before cobra reads --timeout. Nil or zero adds no
	// limit, except the fixed limit of a completion.
	Timeout func() time.Duration
	// Wait wraps the fetch of Pick, for example with a spinner and a label.
	// The pick list shows only after Wait returns, so the spinner never
	// covers it.
	Wait func(ctx context.Context, label string, fn func(ctx context.Context) error) error
	// AutoPick takes the only item of a list without a prompt, so a missing
	// name is no error then. With more items and no terminal, Pick fails and
	// names the items.
	AutoPick bool
	// Find returns all choices for an empty ref. For a ref it returns the ones
	// that the ref names: none, one, or many.
	Find func(ctx context.Context, ref string) ([]Choice, error)
}

// Wanting returns a copy of lk that lists only the choices in state s. For
// example, start offers stopped instances and stop offers running ones.
func (lk Lookup) Wanting(s State) Lookup {
	lk.Want = s
	return lk
}

// Arg sets up the first argument of cmd: it completes from lk and tags cmd
// with the kind.
func (lk Lookup) Arg(cmd *cobra.Command) {
	MarkArg(cmd, lk.Kind)
	cmd.ValidArgsFunction = lk.completion(1)
}

// MustFlag completes the flag name of cmd from lk. It panics when the flag
// is missing or has a completion already. That is a mistake in the code, and
// the tree tests find it when they build the tree.
func (lk Lookup) MustFlag(cmd *cobra.Command, name string) {
	if err := cmd.RegisterFlagCompletionFunc(name, lk.completion(-1)); err != nil {
		panic(fmt.Sprintf("job: completion of --%s on %q: %v", name, cmd.CommandPath(), err))
	}
}

// timeout calls Timeout late, at use, because --timeout has a value only after
// cobra parses the flags.
func (lk Lookup) timeout() time.Duration {
	if lk.Timeout == nil {
		return 0
	}
	return lk.Timeout()
}

// target calls Target at use. A non-empty result gets a leading space, so
// the caller can append it to a phrase.
func (lk Lookup) target() string {
	if lk.Target == nil {
		return ""
	}
	if s := lk.Target(); s != "" {
		return " " + s
	}
	return ""
}

// completion builds the completion function. An error here must not reach the
// shell, so it gives no values and turns off file names. maxArgs is the
// number of arguments before this one. -1 means any number.
func (lk Lookup) completion(maxArgs int) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
		if maxArgs >= 0 && len(args) >= maxArgs {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		ctx := cmd.Context()
		if ctx == nil {
			ctx = context.Background()
		}
		limit := app.CompletionLimit
		if t := lk.timeout(); t > 0 && t < limit {
			limit = t
		}
		ctx, cancel := context.WithTimeout(ctx, limit)
		defer cancel()
		list, err := lk.Find(ctx, "")
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		return completions(list, toComplete), cobra.ShellCompDirectiveNoFileComp
	}
}

// completions keeps the words that start with prefix and lists each word once.
// It skips a word with a space, because the shells quote such a word in
// different ways.
func completions(list []Choice, prefix string) []cobra.Completion {
	var out []cobra.Completion
	seen := map[string]bool{}
	for _, c := range list {
		for _, word := range append([]string{c.Value}, c.Aliases...) {
			if !strings.HasPrefix(word, prefix) || seen[word] || !completable(word) {
				continue
			}
			seen[word] = true
			if c.Detail == "" {
				out = append(out, word)
			} else {
				out = append(out, cobra.CompletionWithDesc(word, c.Detail))
			}
		}
	}
	return out
}

// completable rejects an empty word and a word with a space.
func completable(s string) bool {
	return s != "" && !strings.ContainsFunc(s, unicode.IsSpace)
}

// List calls Find once and applies the timeout of the lookup. A command that
// draws its own wait calls List directly. Pick calls it inside Wait.
func (lk Lookup) List(ctx context.Context, ref string) ([]Choice, error) {
	if t := lk.timeout(); t > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, t)
		defer cancel()
	}
	return lk.Find(ctx, ref)
}

// fetch calls List once. It uses Wait when set, so the user sees a progress
// line.
func (lk Lookup) fetch(ctx context.Context, ref string) (list []Choice, err error) {
	call := func(ctx context.Context) (err error) {
		list, err = lk.List(ctx, ref)
		return err
	}
	if lk.Wait == nil {
		return list, call(ctx)
	}
	label := "Listing " + lk.What + "s"
	if ref != "" {
		label = "Finding " + ref
	}
	err = lk.Wait(ctx, label, call)
	return list, err
}
