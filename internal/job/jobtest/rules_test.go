package jobtest_test

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job/jobtest"
)

func run(*cobra.Command, []string) {}

// contractTree is a tree that passes every rule: ck, then aws, then stop and
// ls. A test changes one command to break one rule.
func contractTree() (root, stop, ls *cobra.Command) {
	root = &cobra.Command{Use: "ck"}
	root.PersistentFlags().BoolP("yes", "y", false, "skip the question")
	aws := &cobra.Command{Use: "aws"}
	stop = &cobra.Command{Use: "stop <instance>", Example: "  ck aws stop my-instance", Run: run}
	job.MarkArg(stop, job.KindInstance)
	job.MarkWrites(stop)
	stop.ValidArgsFunction = func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	ls = &cobra.Command{Use: "ls", Run: run}
	job.MarkLists(ls)
	ls.Flags().StringP("output", "o", "table", "table or json")
	app.MarkExplain(stop, app.ExplainShows)
	app.MarkExplain(ls, app.ExplainShows)
	aws.AddCommand(stop, ls)
	root.AddCommand(aws)
	return root, stop, ls
}

func TestContractRules(t *testing.T) {
	t.Parallel()

	t.Run("a tree that follows the rules passes", func(t *testing.T) {
		t.Parallel()
		root, _, _ := contractTree()

		jobtest.Run(t, root, jobtest.ContractRules(), nil)
	})

	tests := []struct {
		name   string
		damage func(root, stop, ls *cobra.Command)
		want   string
	}{
		{
			name:   "an argument with no lookup",
			damage: func(_, stop, _ *cobra.Command) { stop.ValidArgsFunction = nil },
			want:   "arguments-have-a-lookup: ck aws stop: ",
		},
		{
			name:   "an argument with no example",
			damage: func(_, stop, _ *cobra.Command) { stop.Example = "" },
			want:   "arguments-have-an-example: ck aws stop: ",
		},
		{
			name:   "a writes command with no --yes",
			damage: func(root, _, _ *cobra.Command) { root.ResetFlags() },
			want:   "writes-take-yes: ck aws stop: ",
		},
		{
			name:   "a list command with no -o",
			damage: func(_, _, ls *cobra.Command) { ls.ResetFlags() },
			want:   "lists-take-output: ck aws ls: ",
		},
		{
			name: "a pick flag with no lookup",
			damage: func(_, stop, _ *cobra.Command) {
				stop.Flags().String("rds", "", "")
				app.MarkPick(stop, "rds")
			},
			want: "pick-flags-have-a-lookup: ck aws stop: ",
		},
		{
			name: "a pick flag that is no string",
			damage: func(_, stop, _ *cobra.Command) {
				stop.Flags().Int("rds", 0, "")
				app.MarkPick(stop, "rds")
				_ = stop.RegisterFlagCompletionFunc("rds", cobra.NoFileCompletions)
			},
			want: "pick-flags-have-a-lookup: ck aws stop: ",
		},
		{
			name:   "a command with no explain mark",
			damage: func(_, _, ls *cobra.Command) { delete(ls.Annotations, "ck/explain") },
			want:   "commands-declare-explain: ck aws ls: ",
		},
		{
			name:   "a writes command that runs under --explain",
			damage: func(_, stop, _ *cobra.Command) { app.MarkExplain(stop, app.ExplainRuns) },
			want:   "commands-declare-explain: ck aws stop: ",
		},
		{
			name:   "a list command with --output but no -o",
			damage: func(_, _, ls *cobra.Command) { ls.ResetFlags(); ls.Flags().String("output", "table", "") },
			want:   "lists-take-output: ck aws ls: ",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root, stop, ls := contractTree()
			tt.damage(root, stop, ls)

			got := jobtest.Failures(root, jobtest.ContractRules(), nil)

			if len(got) != 1 || !strings.HasPrefix(got[0], tt.want) {
				t.Errorf("Failures = %q, want one line that starts with %q", got, tt.want)
			}
		})
	}
}
