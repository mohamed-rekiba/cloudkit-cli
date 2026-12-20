package awscmd

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/session"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/shellinit"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// regionName matches the form of a region name, such as us-gov-west-1. It
// cannot tell whether AWS has the region, so a typo in a valid form passes.
var regionName = regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-\d+$`)

// whoamiInfo is the data that whoami prints, as a table or as JSON.
type whoamiInfo struct {
	Account string `json:"account"`
	Role    string `json:"role,omitempty"`
	ARN     string `json:"arn"`
	Profile string `json:"profile"`
	Region  string `json:"region"`
	// Credentials that never expire have no Expires and no SecondsLeft.
	Expires     *time.Time `json:"expires,omitempty"`
	SecondsLeft *int64     `json:"seconds_left,omitempty"`
}

func newAWSWhoamiCmd(a *env, f *awsFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "whoami",
		Short: "Show the account, role, and time left",
		Long: `Show who the current AWS credentials belong to. It never logs in. When the
credentials are not valid, run "ck aws session" or "ck aws login".`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.awsWhoami(cmd.Context(), f)
		},
	}
	app.MarkCallsCloud(cmd)
	return cmd
}

func (a *env) awsWhoami(ctx context.Context, f *awsFlags) error {
	u := a.UI()
	a.open(u, "whoami")
	profile := app.FirstOf(aws.ProfileOf(f.profile, a.Getenv), "default")
	if a.G.Explain {
		return app.Explain(u, app.NoteStep("would check the credentials of profile %s with sts GetCallerIdentity", profile))
	}
	var who aws.Who
	err := u.Wait(ctx, "Checking the credentials", func(ctx context.Context, p *ui.Progress) error {
		var err error
		if who, err = a.awsCloud(f).Whoami(ctx, f.target()); err != nil {
			return err
		}
		p.Result("Checked the credentials  " + profile + " · " + app.FirstOf(who.Region, "N/A"))
		return nil
	})
	if err != nil {
		return ui.Hint(fmt.Errorf("the AWS credentials are not valid for profile %q: %w", profile, a.TimedOut(err)), "ck aws login "+profile)
	}
	info := whoamiInfo{
		Account: who.Account,
		Role:    aws.Role(who.ARN),
		ARN:     who.ARN,
		Profile: profile,
		Region:  who.Region,
	}
	now := a.Now()
	if !who.Expires.IsZero() {
		left := int64(who.Expires.Sub(now) / time.Second)
		info.Expires, info.SecondsLeft = &who.Expires, &left
	}
	_ = u.Gap()
	rows := info.rows(u, now)
	if err := u.Result("Identity", fieldsOf(rows), ui.Table{Header: []string{"INFO", "VALUE"}, Rows: rows}, info); err != nil {
		return err
	}
	a.warnExpiry(u, profile, who.Expires)
	return app.EndRail(u)
}

// rows returns the rows of the table and of the closing box. Only an assumed
// role has a Role row.
func (w whoamiInfo) rows(u *ui.UI, now time.Time) [][]string {
	rows := [][]string{{"Account", formatAccount(w.Account)}}
	if w.Role != "" {
		rows = append(rows, []string{"Role", w.Role})
	}
	rows = append(rows,
		[]string{"Identity ARN", w.ARN},
		[]string{"Profile", w.Profile},
		[]string{"Region", app.FirstOf(w.Region, "N/A")},
	)
	timeLeft := "does not expire"
	if w.Expires != nil {
		left := w.Expires.Sub(now)
		minutes := fmt.Sprintf("%d min", int(max(left, 0)/time.Minute))
		timeLeft = fmt.Sprintf("%s (until %s)", u.Paint(leftTone(left), minutes), w.Expires.UTC().Format(time.RFC3339))
	}
	return append(rows, []string{"Time left", timeLeft})
}

func newAWSRegionCmd(a *env) *cobra.Command {
	var export bool
	cmd := &cobra.Command{
		Use:   "region <name>",
		Short: "Change the region of this shell",
		Long: `Change AWS_REGION and AWS_DEFAULT_REGION in the current terminal, and
update the prompt. In a shell with no prompt hook, it changes nothing and
says so (see "ck shell install").`,
		Example: "  ck aws region eu-west-1",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			// Fail before the rail opens, so a typo leaves no rail behind.
			if !regionName.MatchString(name) {
				return fmt.Errorf("%q is not a region name. Use a name such as us-east-1 or eu-west-2", name)
			}
			sess, err := a.Sessions.Store().Load(cmd.Context(), session.AWS)
			if err != nil {
				return err
			}
			sess.Region = name
			vars := []shellinit.Var{{Name: "AWS_REGION", Value: name}, {Name: "AWS_DEFAULT_REGION", Value: name}}
			u := a.ScreenUI(export)
			a.open(u, "region", name)
			if err := a.Sessions.Finish(cmd.Context(), u, export, sess, vars); err != nil || a.G.Explain {
				return err
			}
			// Without the prompt hook the shell stays as it was, and Finish already
			// printed the hint, so say nothing more.
			if export || a.Sessions.Store().Tracked() {
				app.Note(u, "The region is now "+name, "The region is now "+name+".")
			}
			return app.EndRail(u)
		},
	}
	a.regionLookup().Arg(cmd)
	app.AddExportFlag(cmd, &export)
	return cmd
}
