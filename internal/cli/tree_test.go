package cli

import (
	"testing"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job/jobtest"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

// knownTreeFailures lists the tree rules that a command may still break. The list
// can only shrink, because jobtest fails on an entry that passes. It is empty now.
var knownTreeFailures = []string{}

func TestWholeTreeFollowsTheContractRules(t *testing.T) {
	t.Parallel()
	root, _ := newRootCmd(Deps{Deps: app.Deps{Runner: &run.Fake{}}})

	jobtest.Run(t, root, jobtest.ContractRules(), knownTreeFailures)
}

// parityDifferences lists the allowed differences between aws ec2 and gcp gce, each
// with its reason. A command with a cloud-only tag needs no entry.
var parityDifferences = map[string]string{
	"":                      "the help text names the way in: SSM or IAP",
	"host add --host":       "an EC2 host entry names its key by the host, and GCE uses the gcloud key",
	"host add --user":       "EC2 defaults to ec2-user, and GCE to the local user for OS Login",
	"host rm":               "EC2 deletes the key that host add made, and GCE has no key of its own",
	"ls --label":            "GCE has labels, and EC2 has tags",
	"ls --name":             "EC2 matches a Name tag with a glob, and GCE matches the name with a regular expression",
	"ls --tag":              "EC2 has tags, and GCE has labels",
	"port-forward":          "the help text names the way in: SSM or IAP",
	"port-forward --cache":  "only AWS has ElastiCache",
	"port-forward --host":   "only SSM can forward to a host behind the instance",
	"port-forward --local":  "the default of --local follows --rds and --cache on EC2 only",
	"port-forward --rds":    "only AWS has RDS",
	"port-forward --remote": "--remote is optional on EC2 with --rds or --cache",
	"restart":               "EC2 reboots the OS, and GCE does a hard reset",
	"restart --wait":        "a GCE restart always waits, so the flag only keeps the form",
	"ssh":                   "the help text names the way in: SSM or IAP",
	"ssh --iap":             "only GCE can connect with or without IAP",
	"sync":                  "the help text names the way in: SSM or IAP",
	"tunnel":                "the help text names the way in: SSM or IAP",
}

func TestEC2AndGCEHaveTheSameCommands(t *testing.T) {
	t.Parallel()
	root, _ := newRootCmd(Deps{Deps: app.Deps{Runner: &run.Fake{}}})
	sub := func(cloud, group string) *cobra.Command {
		cmd, _, err := root.Find([]string{cloud, group})
		if err != nil || cmd.Name() != group {
			t.Fatalf("no command %s %s: %v", cloud, group, err)
		}
		return cmd
	}

	jobtest.Parity(t, sub("aws", "ec2"), sub("gcp", "gce"), parityDifferences)
}
