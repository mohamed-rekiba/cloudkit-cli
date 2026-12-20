package awscmd

import (
	"testing"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job/jobtest"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

// knownFailures lists the rules that this package breaks, as "<rule>: <command
// path>". It is empty and may only shrink: an entry that passes must leave it.
// The builder owns the ec2 commands and keeps its own list.
var knownFailures = []string{}

// awsTree puts ck aws under a root with the global flags, as the real root does.
func awsTree() *cobra.Command {
	f := app.New(app.Deps{Runner: &run.Fake{}})
	root := &cobra.Command{Use: "ck"}
	f.BindFlags(root)
	root.AddCommand(New(f, nil).Command())
	return root
}

func TestTreeFollowsTheContractRules(t *testing.T) {
	t.Parallel()
	jobtest.Run(t, awsTree(), jobtest.ContractRules(), knownFailures)
}

func TestTheHintsOfTheLookupsNameCommandsThatExist(t *testing.T) {
	t.Parallel()
	a := &env{Factory: app.New(app.Deps{Runner: &run.Fake{}})}
	finder := a.completionFinder(&awsFlags{})
	lookups := map[string]string{
		"profile": a.profileLookup().Hint,
		"region":  a.regionLookup().Hint,
		"cluster": finder.clusters().Hint,
		"service": finder.services(func() string { return "" }).Hint,
		"task":    finder.tasks(func() string { return "" }, func() string { return "" }, nil).Hint,
	}
	root := awsTree()
	for name, hint := range lookups {
		t.Run(name, func(t *testing.T) {
			if err := jobtest.HintNamesACommand(root, hint); err != nil {
				t.Errorf("%v", err)
			}
		})
	}
}

func TestTheCommandsThatTakeANameAreTagged(t *testing.T) {
	t.Parallel()
	want := map[string]job.Kind{
		"ck aws session": job.KindProfile, "ck aws switch": job.KindProfile, "ck aws login": job.KindProfile,
		"ck aws region": job.KindRegion, "ck aws ecs use": job.KindECSCluster,
	}
	for _, c := range jobtest.Walk(awsTree()) {
		if kind, ok := want[c.CommandPath()]; ok {
			if got, _ := job.ArgKind(c); got != kind {
				t.Errorf("%s: argument kind = %q, want %q", c.CommandPath(), got, kind)
			}
			delete(want, c.CommandPath())
		}
	}
	for path := range want {
		t.Errorf("%s is not in the tree", path)
	}
}

func TestTheEcsCommandsCarryTheirTags(t *testing.T) {
	t.Parallel()
	for _, c := range jobtest.Walk(awsTree()) {
		switch c.CommandPath() {
		case "ck aws ecs clusters", "ck aws ecs services", "ck aws ecs tasks":
			if !job.Lists(c) {
				t.Errorf("%s: not tagged as a list", c.CommandPath())
			}
		case "ck aws ecs stop":
			if !job.Writes(c) {
				t.Errorf("%s: not tagged as a write", c.CommandPath())
			}
		case "ck aws ecs exec", "ck aws ecs logs", "ck aws ecs port-forward":
			if !job.Interactive(c) {
				t.Errorf("%s: not tagged as interactive", c.CommandPath())
			}
		case "ck aws whoami", "ck aws ecs describe", "ck aws ecs task":
			if !app.CallsCloud(c) {
				t.Errorf("%s: not tagged as a call to the cloud", c.CommandPath())
			}
		}
	}
}

func TestTheEC2PartPassesRunCloud(t *testing.T) {
	t.Parallel()
	jobtest.RunCloud(t, newEC2Part(&env{Factory: app.New(app.Deps{Runner: &run.Fake{}})}, &awsFlags{}))
}
