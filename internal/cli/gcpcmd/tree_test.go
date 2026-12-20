package gcpcmd

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job/jobtest"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

// knownTreeFailures are the failures of the tree rules in the commands that
// this package owns (mig, session, switch, logout). The list may only shrink.
// It is empty: every command of these follows the rules.
var knownTreeFailures = []string{}

// ownTree builds ck with the gcp command, without the gce commands: the
// builder owns those, and it keeps its own list.
func ownTree() *cobra.Command {
	f := app.New(Deps{Runner: &run.Fake{}})
	gcp := New(f).Command()
	for _, c := range gcp.Commands() {
		if c.Name() == "gce" {
			gcp.RemoveCommand(c)
		}
	}
	root := &cobra.Command{Use: "ck"}
	f.BindFlags(root)
	root.AddCommand(gcp)
	return root
}

// lookupHints are the hints that the lookups of a command carry. The hint of
// the configuration lookup is a gcloud command, so it is not here: no ck
// command lists the configurations.
func lookupHints(c *cobra.Command) []string {
	switch c.CommandPath() {
	case "ck gcp mig describe", "ck gcp mig recreate", "ck gcp mig restart", "ck gcp mig instances", "ck gcp mig resize":
		return []string{groupListHint}
	}
	return nil
}

func TestTreeRules(t *testing.T) {
	t.Parallel()
	rules := append(jobtest.ContractRules(), jobtest.HintsNameACommand(lookupHints))
	jobtest.Run(t, ownTree(), rules, knownTreeFailures)
}

func TestTreeGivesEachNameArgumentACompletion(t *testing.T) {
	t.Parallel()
	root := ownTree()
	for _, path := range []string{"mig describe", "mig recreate", "mig restart", "mig instances", "mig resize", "session", "switch"} {
		c, _, err := root.Find(append([]string{"gcp"}, strings.Fields(path)...))
		if err != nil || c.ValidArgsFunction == nil {
			t.Errorf("%s: err = %v, want a command with a completion of its argument", path, err)
		}
	}
}

func TestTheGCEPartPassesRunCloud(t *testing.T) {
	t.Parallel()
	jobtest.RunCloud(t, newGCEPart(&env{app.New(app.Deps{Runner: &run.Fake{}})}, &gcpFlags{}))
}
