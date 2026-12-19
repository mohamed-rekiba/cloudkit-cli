package jobtest_test

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/job/jobtest"
)

func TestHintNamesACommand(t *testing.T) {
	t.Parallel()
	root, stop, _ := contractTree()
	stop.Flags().String("region", "", "the region")
	stop.Flags().StringP("zone", "z", "", "the zone")

	tests := []struct {
		hint string
		want string // text that the error must hold, or "" when the hint is valid
	}{
		{hint: "ck aws ls"},
		{hint: "ck aws stop my-instance"},
		{hint: "ck aws stop <instance>"},
		{hint: "ck aws stop i-0123 --region us-east-1"},
		{hint: "ck aws stop i-0123 --region=us-east-1 -z a"},
		{hint: "ck aws stop --yes"},
		{hint: "ck aws ls -o json"},
		{hint: "  ck aws ls  "},
		{hint: "ck aws start", want: `no command "start"`},
		{hint: "ck gcp ls", want: `unknown command "gcp"`},
		{hint: "ck aws stop --nope", want: "--nope"},
		{hint: "ck aws stop -q", want: "-q"},
		{hint: "ck aws ls --zone a", want: "--zone"},
		{hint: "aws ls", want: `start with "ck"`},
		{hint: "", want: `start with "ck"`},
	}
	for _, tt := range tests {
		// No t.Parallel. Cobra writes to the flag sets of a command during a
		// flag lookup, so parallel subtests would race on the shared tree.
		t.Run(tt.hint, func(t *testing.T) {
			err := jobtest.HintNamesACommand(root, tt.hint)

			switch {
			case tt.want == "" && err != nil:
				t.Errorf("HintNamesACommand(%q) = %v, want nil", tt.hint, err)
			case tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)):
				t.Errorf("HintNamesACommand(%q) = %v, want an error with %q", tt.hint, err, tt.want)
			}
		})
	}
}

func TestHintsRule(t *testing.T) {
	t.Parallel()
	root, stop, _ := contractTree()
	hints := func(c *cobra.Command) []string {
		if c == stop {
			return []string{"ck aws ls", "ck aws start"}
		}
		return nil
	}

	got := jobtest.Failures(root, []jobtest.Rule{jobtest.HintsNameACommand(hints)}, nil)

	if len(got) != 1 || !strings.HasPrefix(got[0], "hints-name-a-command: ck aws stop: ") || !strings.Contains(got[0], "ck aws start") {
		t.Errorf("Failures = %q, want one line for the bad hint of stop", got)
	}
}
