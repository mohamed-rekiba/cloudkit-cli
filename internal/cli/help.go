package cli

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/fang/v2"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// fang lists every flag that a command can take. The four global flags would
// fill most of the flag list of a short command. This file hides them, and the
// flags of the cloud, while fang prints. It then adds a TARGET group for the
// cloud flags and one line for the global flags.

// globalFlags returns the persistent flags of the root.
func globalFlags(root *cobra.Command) []*pflag.Flag {
	var out []*pflag.Flag
	root.PersistentFlags().VisitAll(func(f *pflag.Flag) { out = append(out, f) })
	return out
}

// targetFlags collects the persistent flags from c up to, but not including,
// the root. These are the flags of the cloud, such as --profile and --region.
// A flag name counts once.
func targetFlags(c *cobra.Command) []*pflag.Flag {
	var out []*pflag.Flag
	seen := map[string]bool{}
	for p := c; p != nil && p.HasParent(); p = p.Parent() {
		p.PersistentFlags().VisitAll(func(f *pflag.Flag) {
			if !seen[f.Name] {
				seen[f.Name] = true
				out = append(out, f)
			}
		})
	}
	return out
}

// helpSections gives the sections that fang prints after the flags. The root
// prints its own flags in full, so it gets none.
func (a *env) helpSections(c *cobra.Command) []fang.HelpSection {
	if !c.HasParent() {
		return nil
	}
	var sections []fang.HelpSection
	if target := targetFlags(c); len(target) > 0 {
		s := fang.HelpSection{Title: "target"}
		for _, f := range target {
			s.Items = append(s.Items, fang.HelpItem{Name: "--" + f.Name, Description: f.Usage})
		}
		sections = append(sections, s)
	}
	return append(sections, fang.HelpSection{
		Title: "global flags",
		Text:  strings.Join(a.globalNames, ", ") + ". Run " + c.Root().Name() + " --help.",
	})
}

// shapeHelp sets helpFunc on each command below the root.
func (a *env) shapeHelp(root *cobra.Command) {
	// Read the names now, while the flags are visible: helpFunc hides them later, and this loop skips hidden flags.
	for _, f := range globalFlags(root) {
		switch {
		case f.Hidden:
		case f.Shorthand != "":
			a.globalNames = append(a.globalNames, "-"+f.Shorthand)
		default:
			a.globalNames = append(a.globalNames, "--"+f.Name)
		}
	}
	var visit func(c *cobra.Command)
	visit = func(c *cobra.Command) {
		for _, child := range c.Commands() {
			child.SetHelpFunc(a.helpFunc)
			visit(child)
		}
	}
	visit(root)
}

// helpFunc prints the help of c with the global and cloud flags hidden, so fang
// leaves them out of its list. It puts the old state back at the end, because
// the same flag objects serve the next command.
func (a *env) helpFunc(c *cobra.Command, args []string) {
	c.InitDefaultHelpFlag()
	hidden := append(globalFlags(c.Root()), targetFlags(c)...)
	was := make([]bool, len(hidden))
	for i, f := range hidden {
		was[i], f.Hidden = f.Hidden, true
	}
	defer func() {
		for i, f := range hidden {
			f.Hidden = was[i]
		}
	}()
	if u := a.UI(); u.Color && !u.JSON {
		if cloud := a.cloudOf(c); cloud != "" {
			_, _ = fmt.Fprintln(c.OutOrStdout(), u.Badge(cloud))
		}
	}
	c.Root().HelpFunc()(c, args)
}

// cloudOf returns the name of the cloud that holds c, or "" for a command of ck.
func (a *env) cloudOf(c *cobra.Command) string {
	for ; c != nil && c.HasParent(); c = c.Parent() {
		if slices.Contains(a.cloudCmds, c) {
			return c.Name()
		}
	}
	return ""
}
