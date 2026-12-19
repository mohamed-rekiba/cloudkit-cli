package app

import (
	"context"
	"strings"
	"time"
	"unicode"

	"github.com/spf13/cobra"
)

// CompletionLimit caps the wait of a completion. The user waits after Tab, and
// the default --timeout of 30 seconds is far too long for that. A smaller
// --timeout still wins.
const CompletionLimit = 5 * time.Second

// Lister returns all candidates for one argument or flag. The prefix filter
// runs after it, so a Lister ignores what the user typed.
type Lister func(ctx context.Context, cmd *cobra.Command, args []string) ([]cobra.Completion, error)

// Completion builds the completion functions of the commands.
type Completion struct{ f *Factory }

// Func wraps list into the function that cobra calls on Tab.
//
// An error in a completion must never reach the shell, so an error returns no
// values, no file names, and no text. CompletionLimit bounds the time. maxArgs
// is the number of arguments before the one to complete: when the line has
// that many, nothing is left to offer. -1 means any number.
func (c *Completion) Func(maxArgs int, list Lister) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
		if maxArgs >= 0 && len(args) >= maxArgs {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		ctx := cmd.Context()
		if ctx == nil {
			ctx = context.Background()
		}
		ctx, cancel := context.WithTimeout(ctx, c.f.completionTimeout())
		defer cancel()
		items, err := list(ctx, cmd, args)
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		return completionsWithPrefix(items, toComplete), cobra.ShellCompDirectiveNoFileComp
	}
}

// completionTimeout returns --timeout, or CompletionLimit when --timeout is
// unset or longer.
func (f *Factory) completionTimeout() time.Duration {
	if f.G.Timeout <= 0 || f.G.Timeout > CompletionLimit {
		return CompletionLimit
	}
	return f.G.Timeout
}

// completionsWithPrefix filters the items on the typed prefix and lists each
// value once. An item is "value" or "value<TAB>description". Some shells do
// not filter, so Cloud Kit does it for all of them.
func completionsWithPrefix(items []cobra.Completion, prefix string) []cobra.Completion {
	var out []cobra.Completion
	seen := map[string]bool{}
	for _, item := range items {
		value, _, _ := strings.Cut(item, "\t")
		if !strings.HasPrefix(value, prefix) || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, item)
	}
	return out
}

// Completable says whether s is safe to offer. It rejects an empty value and a
// value with a space, because the shells quote a space in different ways.
func Completable(s string) bool {
	return s != "" && !strings.ContainsFunc(s, unicode.IsSpace)
}

// WithDesc adds the descriptions to value, separated by commas. Empty
// descriptions drop out. When none is left, the result is the bare value.
func WithDesc(value string, desc ...string) cobra.Completion {
	var parts []string
	for _, d := range desc {
		if d != "" {
			parts = append(parts, d)
		}
	}
	if len(parts) == 0 {
		return value
	}
	return cobra.CompletionWithDesc(value, strings.Join(parts, ", "))
}

// FlagValue reads a string flag that the user already typed on the line, so
// one completion can depend on another flag. It returns "" when cmd has no
// such flag.
func FlagValue(cmd *cobra.Command, name string) string {
	v, err := cmd.Flags().GetString(name)
	if err != nil {
		return ""
	}
	return v
}

// RegisterFlagCompletion sets the completion of a flag and drops the error.
// Cobra fails only for a missing flag or a second registration. Each caller
// owns its flags and registers once, so the error cannot occur.
func RegisterFlagCompletion(cmd *cobra.Command, flag string, fn cobra.CompletionFunc) {
	_ = cmd.RegisterFlagCompletionFunc(flag, fn) // cannot fail: see the doc comment
}
