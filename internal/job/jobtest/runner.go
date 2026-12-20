// Package jobtest walks the command tree of `ck` and checks one contract for
// every command of every cloud.
//
// A rule is a name and a check. The list of known failures can only shrink,
// and each exception needs a reason, so a debt never grows unseen. Test files
// of other packages import this package, as they import testing/fstest.
//
// A rule reads the typed tags of package job. It never guesses from the name
// of a command, because a name can change without notice.
package jobtest

import (
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/spf13/cobra"
)

// Env holds the context of a check, beyond the command itself.
type Env struct {
	// Root is the top of the tree under test. A rule that must look up another
	// command, such as the hint check, starts there.
	Root *cobra.Command
}

// Rule is one check that runs on each command.
type Rule struct {
	// Name starts each failure line and each entry of the known list. It must be
	// stable, because the list refers to it.
	Name string
	// Check returns nil when cmd follows the rule. Otherwise it returns the
	// reason.
	Check func(env Env, cmd *cobra.Command) error
	// Exceptions maps a command path, such as "ck aws ec2 proxy", to the
	// reason it may break this rule. The reason is required.
	Exceptions map[string]string
}

// Run applies each rule to each command under root and fails the test for
// each problem, as "<rule>: <command path>: <why>".
//
// known holds the failures that are allowed, as "<rule>: <command path>". A
// listed failure passes. A listed entry that no longer fails is an error, so
// the list can only shrink.
func Run(t *testing.T, root *cobra.Command, rules []Rule, known []string) {
	t.Helper()
	for _, f := range Failures(root, rules, known) {
		t.Error(f)
	}
}

// Failures returns the lines that Run reports. It exists so that a test can
// check the runner itself.
func Failures(root *cobra.Command, rules []Rule, known []string) []string {
	env := Env{Root: root}
	cmds := Walk(root)
	var out []string
	failing := map[string]bool{} // keys "<rule>: <path>" of the commands that break a rule
	for _, r := range rules {
		for _, c := range cmds {
			path := c.CommandPath()
			key := r.Name + ": " + path
			reason, excepted := r.Exceptions[path]
			err := r.Check(env, c)
			if err != nil {
				failing[key] = true
			}

			switch {
			case excepted && reason == "":
				out = append(out, key+": the exception has no reason: add one or remove it")
			case excepted && err == nil:
				out = append(out, key+": the exception is not needed, the command passes: remove it")
			case excepted || slices.Contains(known, key):
				// The exception or the known list covers this failure, so say nothing.
			case err != nil:
				out = append(out, fmt.Sprintf("%s: %v", key, err))
			}
		}
	}
	paths := map[string]bool{}
	for _, c := range cmds {
		paths[c.CommandPath()] = true
	}
	for _, r := range rules {
		for _, path := range slices.Sorted(maps.Keys(r.Exceptions)) {
			if !paths[path] {
				out = append(out, r.Name+": "+path+": the exception names no such command: remove it")
			}
		}
	}
	for _, key := range known {
		if !failing[key] {
			out = append(out, key+": listed as a known failure, but it passes or does not exist: remove it from the list")
		}
	}
	return out
}

// Walk returns root and the commands under it, parents first. It skips hidden
// and deprecated commands, and the help and completion commands that cobra
// adds, with all their children, because the contract does not cover them.
func Walk(root *cobra.Command) []*cobra.Command {
	var cmds []*cobra.Command
	var visit func(c *cobra.Command)
	visit = func(c *cobra.Command) {
		cmds = append(cmds, c)
		for _, child := range visibleChildren(c) {
			visit(child)
		}
	}
	visit(root)
	return cmds
}

// visibleChildren returns the children of c that a user can run and sees in
// the help.
func visibleChildren(c *cobra.Command) []*cobra.Command {
	var out []*cobra.Command
	for _, child := range c.Commands() {
		if child.Hidden || child.Deprecated != "" || child.Name() == "help" || child.Name() == "completion" {
			continue
		}
		out = append(out, child)
	}
	return out
}
