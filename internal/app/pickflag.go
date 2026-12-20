package app

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// pickAnnotation marks a flag that names a cloud object, such as --rds or -c.
// The flag takes its value in each form: --rds my-db, --rds=my-db, or a bare
// --rds that asks for a pick list.
const pickAnnotation = "ck_pick"

// MarkPick marks the flag name of cmd as a pick flag. It panics when the flag
// is missing. That is a mistake in the code, and the tree tests find it.
func MarkPick(cmd *cobra.Command, name string) {
	if err := cmd.Flags().SetAnnotation(name, pickAnnotation, []string{"true"}); err != nil {
		panic(fmt.Sprintf("app: pick flag --%s on %q: %v", name, cmd.CommandPath(), err))
	}
}

// IsPick says whether f is a pick flag.
func IsPick(f *pflag.Flag) bool {
	_, ok := f.Annotations[pickAnnotation]
	return ok
}

// NoValue says whether the user gave the pick flag name with no value. Then the
// command shows a pick list.
func NoValue(cmd *cobra.Command, name string) bool {
	f := cmd.Flags().Lookup(name)
	return f != nil && f.Changed && f.Value.String() == ""
}

// RewriteBarePicks rewrites a bare pick flag of the command in args as --name=, before
// cobra parses args. pflag gives a string flag the next word as its value,
// even a word that starts with a dash, so --rds --local 1 would set --rds to
// "--local". A flag is bare when it is the last word, or the next word starts
// with a dash. The words after -- go to a remote command and stay.
func RewriteBarePicks(root *cobra.Command, args []string) []string {
	if len(args) > 0 && strings.HasPrefix(args[0], cobra.ShellCompRequestCmd) {
		return args
	}
	cmd, _, err := root.Find(args)
	if err != nil || cmd == nil || cmd.DisableFlagParsing {
		return args
	}
	out := make([]string, len(args))
	copy(out, args)
	for i := 0; i < len(out); i++ {
		f := flagOf(cmd, out[i])
		if f == nil {
			if out[i] == "--" {
				break
			}
			continue
		}
		last := i == len(out)-1
		if IsPick(f) && (last || strings.HasPrefix(out[i+1], "-")) {
			out[i] = "--" + f.Name + "="
			continue
		}
		if f.NoOptDefVal == "" {
			i++ // the next word is the value of f
		}
	}
	return out
}

// flagOf returns the flag that the word w sets with its value in the next
// word: --name or -n. A word with = holds its value, and gives nil.
func flagOf(cmd *cobra.Command, w string) *pflag.Flag {
	var name, short string
	switch {
	case strings.Contains(w, "="), w == "--":
		return nil
	case strings.HasPrefix(w, "--"):
		name = w[2:]
	case len(w) == 2 && w[0] == '-':
		short = w[1:]
	default:
		return nil
	}
	for _, set := range []*pflag.FlagSet{cmd.Flags(), cmd.InheritedFlags()} {
		if name != "" {
			if f := set.Lookup(name); f != nil {
				return f
			}
		} else if f := set.ShorthandLookup(short); f != nil {
			return f
		}
	}
	return nil
}
