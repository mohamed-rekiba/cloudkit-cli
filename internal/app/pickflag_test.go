package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// pickTree is ck aws ec2 port-forward with a pick flag --rds, and ck aws ecs
// exec with the pick flags -c and --task.
func pickTree() *cobra.Command {
	root := &cobra.Command{Use: "ck"}
	root.PersistentFlags().StringP("output", "o", "text", "")
	root.PersistentFlags().Bool("explain", false, "")
	aws := &cobra.Command{Use: "aws"}
	ec2 := &cobra.Command{Use: "ec2"}
	pf := &cobra.Command{Use: "port-forward", RunE: func(*cobra.Command, []string) error { return nil }}
	pf.Flags().String("rds", "", "")
	pf.Flags().Int("local", 0, "")
	MarkPick(pf, "rds")
	ecs := &cobra.Command{Use: "ecs"}
	exec := &cobra.Command{Use: "exec", RunE: func(*cobra.Command, []string) error { return nil }}
	exec.Flags().StringP("cluster", "c", "", "")
	exec.Flags().String("task", "", "")
	MarkPick(exec, "cluster")
	MarkPick(exec, "task")
	ec2.AddCommand(pf)
	ecs.AddCommand(exec)
	aws.AddCommand(ec2, ecs)
	root.AddCommand(aws)
	return root
}

func TestRewriteBarePicksChangesABareFlagOnly(t *testing.T) {
	t.Parallel()
	tests := []struct {
		args string
		want string
	}{
		{"aws ec2 port-forward i-1 --rds", "aws ec2 port-forward i-1 --rds="},
		{"aws ec2 port-forward --rds --local 15432", "aws ec2 port-forward --rds= --local 15432"},
		{"aws ec2 port-forward --rds my-db --local 15432", "aws ec2 port-forward --rds my-db --local 15432"},
		{"aws ec2 port-forward --rds=my-db", "aws ec2 port-forward --rds=my-db"},
		{"--explain aws ec2 port-forward -o json --rds", "--explain aws ec2 port-forward -o json --rds="},
		{"aws ecs exec -c --task", "aws ecs exec --cluster= --task="},
		{"aws ecs exec -c my-cluster --task", "aws ecs exec -c my-cluster --task="},
		// The words after -- go to the remote command.
		{"aws ecs exec -c x -- ls --task", "aws ecs exec -c x -- ls --task"},
		// --local is no pick flag, so the next word stays its value.
		{"aws ec2 port-forward --local --rds", "aws ec2 port-forward --local --rds"},
		{"__complete aws ec2 port-forward --rds", "__complete aws ec2 port-forward --rds"},
	}
	for _, tt := range tests {
		t.Run(tt.args, func(t *testing.T) {
			t.Parallel()
			got := RewriteBarePicks(pickTree(), strings.Fields(tt.args))
			if want := strings.Fields(tt.want); !slices.Equal(got, want) {
				t.Errorf("RewriteBarePicks = %q, want %q", got, want)
			}
		})
	}
}

func TestNoValueSaysWhetherAPickFlagHadNoValue(t *testing.T) {
	t.Parallel()
	tests := []struct {
		args string
		want bool
	}{
		{"aws ec2 port-forward --rds", true},
		{"aws ec2 port-forward --rds my-db", false},
		{"aws ec2 port-forward", false},
	}
	for _, tt := range tests {
		t.Run(tt.args, func(t *testing.T) {
			t.Parallel()
			root := pickTree()
			var got bool
			pf, _, _ := root.Find([]string{"aws", "ec2", "port-forward"})
			pf.RunE = func(cmd *cobra.Command, _ []string) error {
				got = NoValue(cmd, "rds")
				return nil
			}
			root.SetArgs(RewriteBarePicks(root, strings.Fields(tt.args)))
			if err := root.Execute(); err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("NoValue = %v, want %v", got, tt.want)
			}
		})
	}
}
