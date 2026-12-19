package jobtest

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// HintNamesACommand fails when a hint tells the user to run something that
// does not exist. A hint such as "ck aws ec2 ls --profile my-profile" must
// match a command in the tree under root, and each flag in it must exist on
// that command.
//
// The check skips a word in angle brackets, because it is a placeholder. A
// word after the command is a value if the command has no children, and a
// mistyped command if it has some. A short flag counts by its first letter,
// so "-ojson" and "-o json" both pass. A group such as "-yv" is not supported.
func HintNamesACommand(root *cobra.Command, hint string) error {
	words := strings.Fields(hint)
	if len(words) == 0 || words[0] != root.Name() {
		return fmt.Errorf("hint %q must start with %q", hint, root.Name())
	}
	cmd, rest, err := root.Find(words[1:])
	if err != nil {
		return fmt.Errorf("hint %q: %w", hint, err)
	}

	hasCommands := len(visibleChildren(cmd)) > 0
	var errs []error
	for _, w := range rest {
		switch {
		case strings.HasPrefix(w, "--"):
			name, _, _ := strings.Cut(strings.TrimPrefix(w, "--"), "=")
			if !hasLongFlag(cmd, name) {
				errs = append(errs, fmt.Errorf("%q has no flag --%s", cmd.CommandPath(), name))
			}
		case strings.HasPrefix(w, "-") && len(w) > 1:
			if !hasShortFlag(cmd, w[1:2]) {
				errs = append(errs, fmt.Errorf("%q has no flag -%s", cmd.CommandPath(), w[1:2]))
			}
		case hasCommands && !strings.HasPrefix(w, "<"):
			errs = append(errs, fmt.Errorf("no command %q under %q", w, cmd.CommandPath()))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("hint %q: %w", hint, err)
	}
	return nil
}

func hasLongFlag(cmd *cobra.Command, name string) bool {
	return cmd.Flag(name) != nil
}

func hasShortFlag(cmd *cobra.Command, short string) bool {
	for _, set := range []*pflag.FlagSet{cmd.LocalFlags(), cmd.InheritedFlags()} {
		if set.ShorthandLookup(short) != nil {
			return true
		}
	}
	return false
}

// HintsNameACommand makes a rule from HintNamesACommand. hints gives the hints
// that one command can show, for example the Hint fields of its lookups or
// the hints that a fake run prints.
func HintsNameACommand(hints func(*cobra.Command) []string) Rule {
	return Rule{
		Name: "hints-name-a-command",
		Check: func(env Env, c *cobra.Command) error {
			var errs []error
			for _, h := range hints(c) {
				if err := HintNamesACommand(env.Root, h); err != nil {
					errs = append(errs, err)
				}
			}
			return errors.Join(errs...)
		},
	}
}
