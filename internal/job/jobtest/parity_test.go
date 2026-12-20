package jobtest_test

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job/jobtest"
)

// cloudTree makes the subtree of one cloud. Two calls with different names give
// two subtrees that must match, so the parity check has a base to compare.
func cloudTree(name string) *cobra.Command {
	g := &cobra.Command{Use: name}
	start := &cobra.Command{Use: "start", Short: "Start an instance", Run: run}
	start.Flags().Bool("wait", false, "wait until it runs")
	start.Flags().StringSlice("tag", nil, "a tag")
	ls := &cobra.Command{Use: "ls", Short: "List instances", Run: run}
	g.AddCommand(start, ls)
	return g
}

func sub(g *cobra.Command, name string) *cobra.Command {
	c, _, _ := g.Find([]string{name})
	return c
}

func TestParity(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		damage  func(b *cobra.Command)
		allowed map[string]string
		want    []string // text that each failure line must hold, in order
	}{
		{name: "equal subtrees pass"},
		{
			name:   "a command on one side only",
			damage: func(b *cobra.Command) { b.AddCommand(&cobra.Command{Use: "proxy", Run: run}) },
			want:   []string{"proxy: only"},
		},
		{
			name:    "a command on one side only, with a reason in the table",
			damage:  func(b *cobra.Command) { b.AddCommand(&cobra.Command{Use: "proxy", Run: run}) },
			allowed: map[string]string{"proxy": "gcloud does it"},
		},
		{
			name: "a command on one side only, with the cloud only tag",
			damage: func(b *cobra.Command) {
				p := &cobra.Command{Use: "proxy", Run: run}
				job.MarkCloudOnly(p, "gcloud does it")
				b.AddCommand(p)
			},
		},
		{
			name: "a cloud only tag with no reason does not count",
			damage: func(b *cobra.Command) {
				p := &cobra.Command{Use: "proxy", Run: run}
				job.MarkCloudOnly(p, "")
				b.AddCommand(p)
			},
			want: []string{"proxy: only"},
		},
		{
			name: "the commands under a command on one side only are not listed again",
			damage: func(b *cobra.Command) {
				g := &cobra.Command{Use: "host"}
				g.AddCommand(&cobra.Command{Use: "add", Run: run})
				b.AddCommand(g)
			},
			want: []string{"host: only"},
		},
		{
			name:   "a flag on one side only",
			damage: func(b *cobra.Command) { sub(b, "start").Flags().Bool("iap", false, "use IAP") },
			want:   []string{"start --iap: only"},
		},
		{
			name:   "a flag of another type",
			damage: func(b *cobra.Command) { sub(b, "start").Flags().Lookup("tag").Value = strVal{} },
			want:   []string{"start --tag: type"},
		},
		{
			name:   "a flag of another default",
			damage: func(b *cobra.Command) { sub(b, "start").Flags().Lookup("wait").DefValue = "true" },
			want:   []string{"start --wait: default"},
		},
		{
			name:   "a flag of another help text",
			damage: func(b *cobra.Command) { sub(b, "start").Flags().Lookup("wait").Usage = "other" },
			want:   []string{"start --wait: help text"},
		},
		{
			name:   "a command of another help text",
			damage: func(b *cobra.Command) { sub(b, "ls").Short = "Other" },
			want:   []string{"ls: help text"},
		},
		{
			name:    "a table entry with no reason",
			damage:  func(b *cobra.Command) { sub(b, "ls").Short = "Other" },
			allowed: map[string]string{"ls": ""},
			want:    []string{"ls: the allowed difference has no reason"},
		},
		{
			name:    "a table entry for a difference that is gone",
			allowed: map[string]string{"ls": "it differed once"},
			want:    []string{"ls: the allowed difference is not needed"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			a, b := cloudTree("ec2"), cloudTree("gce")
			if tt.damage != nil {
				tt.damage(b)
			}

			got := jobtest.ParityFailures(a, b, tt.allowed)

			if len(got) != len(tt.want) {
				t.Fatalf("ParityFailures = %q, want %d lines", got, len(tt.want))
			}
			for i, w := range tt.want {
				if !strings.Contains(got[i], w) {
					t.Errorf("line %d = %q, want it to contain %q", i, got[i], w)
				}
			}
		})
	}
}

// strVal is a flag value of a different type from --tag. It lets a test show
// that the parity check compares flag types.
type strVal struct{}

func (strVal) String() string   { return "" }
func (strVal) Set(string) error { return nil }
func (strVal) Type() string     { return "string" }
