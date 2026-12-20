package jobtest

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
)

// ContractRules returns the rules that need only the tags and the flags of a
// command. Each call builds a new set, so one caller can fill in Exceptions
// without a change for the others.
func ContractRules() []Rule {
	return []Rule{ArgumentsHaveALookup(), ArgumentsHaveAnExample(), WritesTakeYes(), ListsTakeOutput(), PickFlagsHaveALookup(), CommandsDeclareExplain()}
}

// PickFlagsHaveALookup fails a command with a pick flag that is no string
// flag, or that has no completion. A bare pick flag shows a list, so the flag
// needs the lookup that the completion uses.
func PickFlagsHaveALookup() Rule {
	return Rule{
		Name: "pick-flags-have-a-lookup",
		Check: func(_ Env, c *cobra.Command) error {
			var err error
			c.LocalFlags().VisitAll(func(f *pflag.Flag) {
				if err != nil || !app.IsPick(f) {
					return
				}
				if f.Value.Type() != "string" {
					err = fmt.Errorf("--%s is a pick flag of type %s, not string", f.Name, f.Value.Type())
					return
				}
				if _, ok := c.GetFlagCompletionFunc(f.Name); !ok {
					err = fmt.Errorf("--%s is a pick flag with no completion", f.Name)
				}
			})
			return err
		},
	}
}

// ArgumentsHaveALookup fails a command that tags an argument but has no
// completion for it. The tag promises a lookup, and the check keeps it.
func ArgumentsHaveALookup() Rule {
	return Rule{
		Name: "arguments-have-a-lookup",
		Check: func(_ Env, c *cobra.Command) error {
			k, ok := job.ArgKind(c)
			if ok && c.ValidArgsFunction == nil {
				return errors.New("the argument is a " + string(k) + ", but the command has no ValidArgsFunction")
			}
			return nil
		},
	}
}

// ArgumentsHaveAnExample fails a command that tags an argument but shows no
// example. The example shows how to write the name.
func ArgumentsHaveAnExample() Rule {
	return Rule{
		Name: "arguments-have-an-example",
		Check: func(_ Env, c *cobra.Command) error {
			if _, ok := job.ArgKind(c); ok && c.Example == "" {
				return errors.New("the command takes a name, but its help has no example")
			}
			return nil
		},
	}
}

// WritesTakeYes fails a command that changes a resource and has no --yes. A
// script needs the flag to skip the question. A parent may define it.
func WritesTakeYes() Rule {
	return Rule{
		Name: "writes-take-yes",
		Check: func(_ Env, c *cobra.Command) error {
			if job.Writes(c) && c.Flag("yes") == nil {
				return errors.New("the command writes, but it has no --yes flag")
			}
			return nil
		},
	}
}

// ListsTakeOutput fails a command that prints a list and has no -o/--output,
// because a script needs the JSON form.
func ListsTakeOutput() Rule {
	return Rule{
		Name: "lists-take-output",
		Check: func(_ Env, c *cobra.Command) error {
			if !job.Lists(c) {
				return nil
			}
			if f := c.Flag("output"); f == nil || f.Shorthand != "o" {
				return errors.New("the command prints a list, but it has no -o/--output flag")
			}
			return nil
		},
	}
}

// CommandsDeclareExplain fails a command with no tag of app.MarkExplain. A
// command with subcommands and no tag prints its help, and needs none. A
// command that writes or hands the terminal to a tool must show, not run.
func CommandsDeclareExplain() Rule {
	return Rule{
		Name: "commands-declare-explain",
		Check: func(_ Env, c *cobra.Command) error {
			m, ok := app.ExplainOf(c)
			switch {
			case !ok && c.HasSubCommands():
				return nil
			case !ok:
				return errors.New("the command has no app.MarkExplain tag: say what it does under --explain")
			case m != app.ExplainShows && (job.Writes(c) || job.Interactive(c)):
				return fmt.Errorf("the command writes or starts a tool, so it must show under --explain, not %s", m)
			case m != app.ExplainShows && m != app.ExplainRuns:
				return fmt.Errorf("the explain tag %q is no mode", m)
			}
			return nil
		},
	}
}
