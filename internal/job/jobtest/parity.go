package jobtest

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
)

// Parity fails the test when two cloud subtrees, such as "ck aws ec2" and
// "ck gcp gce", differ. They must hold the same commands, and each command
// must have the same short help and the same flags (type, default, and help
// text). Then a user who knows one cloud finds the other the same. The
// allowed table lists the differences that are on purpose. ParityFailures
// explains its keys.
func Parity(t *testing.T, a, b *cobra.Command, allowed map[string]string) {
	t.Helper()
	for _, f := range ParityFailures(a, b, allowed) {
		t.Error(f)
	}
}

// ParityFailures returns the failure lines of Parity, so a test can check the
// check itself.
//
// Each key of allowed names one difference, and the value gives the reason.
// A command that exists on one side only, or has a different short help, has
// the path under a and b as key, such as "restart". A flag adds its name:
// "restart --wait". A flag of the group itself has the key "--flag". The
// reason is required. An entry whose difference is gone is a failure, so the
// table can only shrink.
//
// A command with a job.MarkCloudOnly tag and a reason may exist on one side
// without an entry.
func ParityFailures(a, b *cobra.Command, allowed map[string]string) []string {
	diffs := map[string]string{} // difference key to the failure text

	pathsA, pathsB := subtree(a), subtree(b)
	var oneSided []string // commands that exist on one side only
	for _, key := range unionKeys(pathsA, pathsB) {
		if slices.ContainsFunc(oneSided, func(p string) bool { return strings.HasPrefix(key, p+" ") }) {
			continue // the parent command already reports the difference
		}
		ca, cb := pathsA[key], pathsB[key]
		switch {
		case ca == nil || cb == nil:
			have := ca
			if have == nil {
				have = cb
			}
			oneSided = append(oneSided, key)
			if reason, ok := job.CloudOnly(have); ok && reason != "" {
				continue
			}
			diffs[key] = "only " + have.CommandPath() + " has it"
		default:
			if ca.Short != cb.Short {
				diffs[key] = fmt.Sprintf("help text differs: %q and %q", ca.Short, cb.Short)
			}
			compareFlags(diffs, key, ca, cb)
		}
	}

	var out []string
	for _, key := range slices.Sorted(maps.Keys(diffs)) {
		reason, ok := allowed[key]
		switch {
		case !ok:
			out = append(out, fmt.Sprintf("parity: %s: %s", label(key), diffs[key]))
		case reason == "":
			out = append(out, fmt.Sprintf("parity: %s: the allowed difference has no reason: add one or remove it", label(key)))
		}
	}
	for _, key := range slices.Sorted(maps.Keys(allowed)) {
		if _, ok := diffs[key]; !ok {
			out = append(out, fmt.Sprintf("parity: %s: the allowed difference is not needed, there is no difference: remove it", label(key)))
		}
	}
	return out
}

// label turns a key into text for a failure line. The top of the subtree has
// the key "", which needs a name.
func label(key string) string {
	if key == "" {
		return "(top)"
	}
	return key
}

// subtree indexes the visible commands under root. The key is the path
// without root, joined with spaces. root itself has the key "".
func subtree(root *cobra.Command) map[string]*cobra.Command {
	out := map[string]*cobra.Command{}
	var visit func(c *cobra.Command, path string)
	visit = func(c *cobra.Command, path string) {
		out[path] = c
		for _, child := range visibleChildren(c) {
			visit(child, strings.TrimSpace(path+" "+child.Name()))
		}
	}
	visit(root, "")
	return out
}

// unionKeys returns each key of a and b once, sorted, so the failure lines
// come out in a stable order.
func unionKeys[V any](a, b map[string]V) []string {
	keys := slices.Collect(maps.Keys(a))
	for k := range b {
		if _, ok := a[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}

// compareFlags records each flag that differs between a and b. It looks only
// at flags that the command defines, because the parent commands are
// compared on their own.
func compareFlags(diffs map[string]string, path string, a, b *cobra.Command) {
	fa, fb := flagMap(a), flagMap(b)
	for _, name := range unionKeys(fa, fb) {
		key := strings.TrimSpace(path + " --" + name)
		x, y := fa[name], fb[name]
		switch {
		case x == nil || y == nil:
			owner := a
			if x == nil {
				owner = b
			}
			diffs[key] = "only " + owner.CommandPath() + " has the flag"
		case x.Value.Type() != y.Value.Type() || x.Shorthand != y.Shorthand:
			diffs[key] = fmt.Sprintf("type differs: %s -%s and %s -%s", x.Value.Type(), x.Shorthand, y.Value.Type(), y.Shorthand)
		case x.DefValue != y.DefValue:
			diffs[key] = fmt.Sprintf("default differs: %q and %q", x.DefValue, y.DefValue)
		case x.Usage != y.Usage:
			diffs[key] = fmt.Sprintf("help text differs: %q and %q", x.Usage, y.Usage)
		}
	}
}

// flagMap indexes the visible flags that c defines, by name.
func flagMap(c *cobra.Command) map[string]*pflag.Flag {
	out := map[string]*pflag.Flag{}
	c.NonInheritedFlags().VisitAll(func(f *pflag.Flag) {
		if !f.Hidden {
			out[f.Name] = f
		}
	})
	return out
}
