package awscmd

import (
	"errors"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/app/apptest"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job/jobtest"
)

// knownTreeFailures lists the rules that the ec2 tree breaks. It is empty, and
// may only shrink: jobtest fails on an entry that now passes.
var knownTreeFailures = []string{}

func awsRoot(t *testing.T) *cobra.Command {
	t.Helper()
	e := newEC2Env(t, web1)
	root, _ := apptest.Root(e.deps.Deps, func(f *app.Factory) *cobra.Command { return command(f, e.deps.AWSConnect) })
	return root
}

func TestEC2TreeFollowsTheContractRules(t *testing.T) {
	t.Parallel()
	root := awsRoot(t)

	rules := append(jobtest.ContractRules(), instanceArgumentsAreTagged())
	jobtest.Run(t, root, rules, knownTreeFailures)
}

// instanceArgumentsAreTagged is a jobtest rule: a command with an optional
// [instance] argument must carry the tag of the instance lookup.
func instanceArgumentsAreTagged() jobtest.Rule {
	return jobtest.Rule{
		Name: "instance-arguments-are-tagged",
		Check: func(_ jobtest.Env, c *cobra.Command) error {
			if !strings.Contains(c.Use, "[instance]") {
				return nil
			}
			if k, ok := job.ArgKind(c); !ok || k != job.KindInstance {
				return errNotTagged
			}
			return nil
		},
	}
}

var errNotTagged = errors.New("the command takes [instance], but its argument has no instance tag")

func TestEC2TagsEachCommandByWhatItDoes(t *testing.T) {
	t.Parallel()
	root := awsRoot(t)
	tests := []struct {
		path     []string
		writes   bool
		lists    bool
		interact bool
		only     bool
	}{
		{[]string{"aws", "ec2", "ls"}, false, true, false, false},
		{[]string{"aws", "ec2", "start"}, false, false, false, false},
		{[]string{"aws", "ec2", "stop"}, true, false, false, false},
		{[]string{"aws", "ec2", "restart"}, true, false, false, false},
		{[]string{"aws", "ec2", "ssh"}, false, false, true, false},
		{[]string{"aws", "ec2", "host", "add"}, true, false, false, false},
		{[]string{"aws", "ec2", "host", "rm"}, true, false, false, false},
		{[]string{"aws", "ec2", "host", "ls"}, false, true, false, false},
		{[]string{"aws", "ec2", "prepare"}, true, false, false, true},
		{[]string{"aws", "ec2", "proxy"}, false, false, false, true},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.path, " "), func(t *testing.T) {
			c, _, err := root.Find(tt.path)
			if err != nil || c.Name() != tt.path[len(tt.path)-1] {
				t.Fatalf("no command %v: %v", tt.path, err)
			}
			_, only := job.CloudOnly(c)
			if job.Writes(c) != tt.writes || job.Lists(c) != tt.lists || job.Interactive(c) != tt.interact || only != tt.only {
				t.Errorf("%s: writes=%v lists=%v interactive=%v cloud-only=%v, want %v %v %v %v", c.CommandPath(), job.Writes(c), job.Lists(c), job.Interactive(c), only, tt.writes, tt.lists, tt.interact, tt.only)
			}
		})
	}
}

func TestEC2HintsNameCommandsThatExist(t *testing.T) {
	t.Parallel()
	root := awsRoot(t)

	for _, hint := range []string{"ck aws ec2 ls", "ck aws ec2 start", "ck aws ec2 host ls", "ck aws ec2 host add", "ck aws ec2 ssh", "ck aws ec2 prepare"} {
		if err := jobtest.HintNamesACommand(root, hint); err != nil {
			t.Error(err)
		}
	}
}
