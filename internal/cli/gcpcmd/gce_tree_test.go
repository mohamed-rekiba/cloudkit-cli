package gcpcmd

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

// knownGCETreeFailures lists the failures of the tree rules for gce. The
// list may only shrink: jobtest fails on an entry that passes.
var knownGCETreeFailures = []string{}

func gcpRoot(t *testing.T) *cobra.Command {
	t.Helper()
	root, _ := apptest.Root(Deps{}, func(f *app.Factory) *cobra.Command { return command(f) })
	return root
}

func TestGCETreeFollowsTheContractRules(t *testing.T) {
	t.Parallel()
	rules := append(jobtest.ContractRules(), jobtest.Rule{
		Name: "instance-arguments-are-tagged",
		Check: func(_ jobtest.Env, c *cobra.Command) error {
			if !strings.Contains(c.Use, "[instance]") {
				return nil
			}
			if k, ok := job.ArgKind(c); !ok || k != job.KindInstance {
				return errors.New("the command takes [instance], but its argument has no instance tag")
			}
			return nil
		},
	})

	jobtest.Run(t, gcpRoot(t), rules, knownGCETreeFailures)
}

func TestGCETagsEachCommandByWhatItDoes(t *testing.T) {
	t.Parallel()
	root := gcpRoot(t)
	tests := []struct {
		path               []string
		writes, lists, tty bool
	}{
		{[]string{"gcp", "gce", "ls"}, false, true, false},
		{[]string{"gcp", "gce", "start"}, false, false, false},
		{[]string{"gcp", "gce", "stop"}, true, false, false},
		{[]string{"gcp", "gce", "restart"}, true, false, false},
		{[]string{"gcp", "gce", "ssh"}, false, false, true},
		{[]string{"gcp", "gce", "host", "add"}, true, false, false},
		{[]string{"gcp", "gce", "host", "rm"}, true, false, false},
		{[]string{"gcp", "gce", "host", "ls"}, false, true, false},
	}
	for _, tt := range tests {
		c, _, err := root.Find(tt.path)
		if err != nil || c.Name() != tt.path[len(tt.path)-1] {
			t.Fatalf("no command %v: %v", tt.path, err)
		}
		if job.Writes(c) != tt.writes || job.Lists(c) != tt.lists || job.Interactive(c) != tt.tty {
			t.Errorf("%s: writes=%v lists=%v interactive=%v, want %v %v %v", c.CommandPath(), job.Writes(c), job.Lists(c), job.Interactive(c), tt.writes, tt.lists, tt.tty)
		}
	}
}

func TestGCEHintsNameCommandsThatExist(t *testing.T) {
	t.Parallel()
	root := gcpRoot(t)

	for _, hint := range []string{"ck gcp gce ls", "ck gcp gce start", "ck gcp gce host ls", "ck gcp gce host add", "ck gcp gce ssh"} {
		if err := jobtest.HintNamesACommand(root, hint); err != nil {
			t.Error(err)
		}
	}
}
