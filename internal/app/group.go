package app

import (
	"strings"

	"github.com/spf13/cobra"
)

// GroupID returns the cobra group ID for a group title.
func GroupID(title string) string { return strings.ToLower(title) }

// AddGroup adds the commands to parent under a group with the title. Help
// lists the groups in the order of the calls.
func AddGroup(parent *cobra.Command, title string, cmds ...*cobra.Command) {
	parent.AddGroup(&cobra.Group{ID: GroupID(title), Title: title})
	for _, c := range cmds {
		c.GroupID = GroupID(title)
		parent.AddCommand(c)
	}
}

// Group makes cmd a command that only holds other commands. With no argument
// it prints help. With an unknown argument it fails and names it. Cobra does
// that only for the root, so a group needs NoArgs.
func Group(cmd *cobra.Command) *cobra.Command {
	cmd.Args = cobra.NoArgs
	cmd.RunE = func(cmd *cobra.Command, _ []string) error { return cmd.Help() }
	return cmd
}
