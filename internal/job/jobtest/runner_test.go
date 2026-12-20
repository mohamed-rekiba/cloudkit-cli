package jobtest

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// tree makes a small command tree. Next to the normal commands it holds a
// hidden, a deprecated, a help, and a completion command, because Walk must
// skip those four.
func tree() (root, stop, ls *cobra.Command) {
	root = &cobra.Command{Use: "ck"}
	aws := &cobra.Command{Use: "aws"}
	stop = &cobra.Command{Use: "stop <instance>", Run: func(*cobra.Command, []string) {}}
	ls = &cobra.Command{Use: "ls", Run: func(*cobra.Command, []string) {}}
	aws.AddCommand(stop, ls,
		&cobra.Command{Use: "secret", Hidden: true},
		&cobra.Command{Use: "old", Deprecated: "use ls"},
	)
	root.AddCommand(aws,
		&cobra.Command{Use: "help"},
		&cobra.Command{Use: "completion"},
	)
	return root, stop, ls
}

func TestWalkListsVisibleCommands(t *testing.T) {
	t.Parallel()
	root, _, _ := tree()

	var got []string
	for _, c := range Walk(root) {
		got = append(got, c.CommandPath())
	}

	want := []string{"ck", "ck aws", "ck aws ls", "ck aws stop"}
	if !slices.Equal(got, want) {
		t.Errorf("Walk = %v, want %v", got, want)
	}
}

// noWrites is a rule that fails on every command that carries the writes tag.
// It gives the runner tests a rule that fails on a known set of commands.
func noWrites() Rule {
	return Rule{
		Name: "no-writes",
		Check: func(_ Env, c *cobra.Command) error {
			if _, ok := c.Annotations["w"]; ok {
				return errors.New("it writes")
			}
			return nil
		},
	}
}

func TestRuleFailures(t *testing.T) {
	t.Parallel()

	t.Run("a passing tree has no failures", func(t *testing.T) {
		t.Parallel()
		root, _, _ := tree()

		if got := Failures(root, []Rule{noWrites()}, nil); len(got) != 0 {
			t.Errorf("Failures = %q, want none", got)
		}
	})

	t.Run("a failing tree names the rule, the command, and the reason", func(t *testing.T) {
		t.Parallel()
		root, stop, _ := tree()
		stop.Annotations = map[string]string{"w": "1"}

		got := Failures(root, []Rule{noWrites()}, nil)

		want := []string{"no-writes: ck aws stop: it writes"}
		if !slices.Equal(got, want) {
			t.Errorf("Failures = %q, want %q", got, want)
		}
	})

	t.Run("a known failure passes", func(t *testing.T) {
		t.Parallel()
		root, stop, _ := tree()
		stop.Annotations = map[string]string{"w": "1"}

		got := Failures(root, []Rule{noWrites()}, []string{"no-writes: ck aws stop"})

		if len(got) != 0 {
			t.Errorf("Failures = %q, want none", got)
		}
	})

	t.Run("a known failure that now passes is a failure", func(t *testing.T) {
		t.Parallel()
		root, _, _ := tree()

		got := Failures(root, []Rule{noWrites()}, []string{"no-writes: ck aws stop"})

		if len(got) != 1 || !strings.HasPrefix(got[0], "no-writes: ck aws stop: ") || !strings.Contains(got[0], "remove it from the list") {
			t.Errorf("Failures = %q, want one line that says to remove the entry", got)
		}
	})

	t.Run("a known failure for a command that is gone is a failure", func(t *testing.T) {
		t.Parallel()
		root, _, _ := tree()

		got := Failures(root, []Rule{noWrites()}, []string{"no-writes: ck aws gone"})

		if len(got) != 1 || !strings.Contains(got[0], "remove it from the list") {
			t.Errorf("Failures = %q, want one line that says to remove the entry", got)
		}
	})

	t.Run("an exception with a reason passes", func(t *testing.T) {
		t.Parallel()
		root, stop, _ := tree()
		stop.Annotations = map[string]string{"w": "1"}
		r := noWrites()
		r.Exceptions = map[string]string{"ck aws stop": "it must write"}

		if got := Failures(root, []Rule{r}, nil); len(got) != 0 {
			t.Errorf("Failures = %q, want none", got)
		}
	})

	t.Run("an exception with no reason fails", func(t *testing.T) {
		t.Parallel()
		root, stop, _ := tree()
		stop.Annotations = map[string]string{"w": "1"}
		r := noWrites()
		r.Exceptions = map[string]string{"ck aws stop": ""}

		got := Failures(root, []Rule{r}, nil)

		if len(got) != 1 || !strings.Contains(got[0], "no reason") {
			t.Errorf("Failures = %q, want one line about the missing reason", got)
		}
	})

	for _, tt := range []struct{ name, command, reason, want string }{
		{"an exception for a command that passes fails", "ck aws ls", "it used to write", "remove it"},
		{"an exception for a command that is gone fails", "ck aws gone", "a typo", "no such command"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root, _, _ := tree()
			r := noWrites()
			r.Exceptions = map[string]string{tt.command: tt.reason}

			got := Failures(root, []Rule{r}, nil)

			if len(got) != 1 || !strings.Contains(got[0], tt.want) {
				t.Errorf("Failures = %q, want one line with %q", got, tt.want)
			}
		})
	}
}
