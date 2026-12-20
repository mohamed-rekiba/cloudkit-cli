package awscmd

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/session"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/shellinit"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// expiryCritical and expiryWarning set when warnExpiry speaks up: the time
// left on the credentials at which the warning turns critical, and at which
// it starts.
const (
	expiryCritical = 300 * time.Second
	expiryWarning  = 900 * time.Second
)

// sessionInfo is the data that a session command prints, as a table or as
// JSON.
type sessionInfo struct {
	Account string     `json:"account"`
	Profile string     `json:"profile"`
	Region  string     `json:"region"`
	ARN     string     `json:"arn"`
	UserID  string     `json:"user_id"`
	Expires *time.Time `json:"expires,omitempty"`
}

func newAWSSessionCmd(a *env, f *awsFlags) *cobra.Command {
	cmd := newAWSPickCmd(a, f, pickText{
		use: "session [profile]", short: "Pick an SSO profile and log in",
		long: `Pick an SSO profile from a list, log in when the session has expired, and
show the account. When other profiles use the chosen one as their
source_profile, pick one of them too.

`,
		example: `  # Pick a profile from a list
  ck aws session
  # Use one profile
  ck aws session my-profile --region us-east-1`,
	}, false)
	return cmd
}

func newAWSSwitchCmd(a *env, f *awsFlags) *cobra.Command {
	return newAWSPickCmd(a, f, pickText{
		use: "switch [profile]", short: "Change to another profile",
		long: "Pick any profile from a list, log in when needed, and show the account.\n",
		example: `  # Pick a profile from a list
  ck aws switch
  # Use one profile
  ck aws switch my-profile`,
	}, true)
}

// pickText is the help text that session and switch do not share.
type pickText struct{ use, short, long, example string }

// newAWSPickCmd builds session and switch. Both pick a profile. Only switch
// offers profiles that session hides, which anyProfile turns on.
func newAWSPickCmd(a *env, f *awsFlags, t pickText, anyProfile bool) *cobra.Command {
	var export bool
	cmd := &cobra.Command{
		Use:   t.use,
		Short: t.short,
		Long: t.long + `Run "ck shell install" once. Then this command sets the variables and the
prompt of the current terminal, before the next prompt.`,
		Example: t.example,
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.awsSession(cmd.Context(), f, export, anyProfile, args)
		},
	}
	a.profileLookup().Arg(cmd)
	app.AddExportFlag(cmd, &export)
	return cmd
}

func newAWSLogoutCmd(a *env) *cobra.Command {
	var export bool
	cmd := &cobra.Command{
		Use:   "logout",
		Short: "Clear the AWS variables",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			u := a.UI()
			a.open(u, "logout")
			changed, err := a.Sessions.FinishLogout(cmd.Context(), u, session.AWS, export, awsVars(aws.Target{}, "", ""))
			if err != nil {
				return err
			}
			if changed {
				app.Note(u, "The AWS variables are cleared", "Logged out. The AWS variables are cleared.")
			}
			return app.EndRail(u)
		},
	}
	app.AddExportFlag(cmd, &export)
	return cmd
}

func newAWSLoginCmd(a *env, f *awsFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "login [profile]",
		Short: "Run aws sso login for a profile",
		Long: `Run "aws sso login" for the SSO profile at the root of the chain. The
profile comes from the argument, --profile, AWS_PROFILE, or a list.`,
		Example: `  # Pick a profile from a list
  ck aws login
  # Log in with one profile
  ck aws login my-profile`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.awsLogin(cmd.Context(), f, args)
		},
	}
	a.profileLookup().Arg(cmd)
	return cmd
}

// awsVars returns the variables that make a shell use the session. Empty
// values clear them, which a logout needs.
func awsVars(t aws.Target, region, account string) []shellinit.Var {
	return []shellinit.Var{
		{Name: "AWS_PROFILE", Value: t.Profile},
		{Name: "AWS_DEFAULT_PROFILE", Value: t.Profile},
		{Name: "AWS_REGION", Value: region},
		{Name: "AWS_DEFAULT_REGION", Value: region},
		{Name: "AWS_ACCOUNT_ID", Value: account},
	}
}

func (a *env) loadProfiles() (profiles aws.Profiles, configPath string, err error) {
	configPath, credentialsPath, err := aws.DefaultFiles(a.Getenv)
	if err != nil {
		return aws.Profiles{}, "", err
	}
	profiles, err = aws.LoadProfiles(configPath, credentialsPath)
	return profiles, configPath, err
}

// awsSession is the shared run of session and switch. Switching offers every
// profile and skips the question for profiles that chain from the one
// picked.
func (a *env) awsSession(ctx context.Context, f *awsFlags, export, switching bool, args []string) error {
	if export && a.G.Explain {
		return app.ErrExplainExport
	}
	profiles, configPath, err := a.loadProfiles()
	if err != nil {
		return err
	}
	u := a.ScreenUI(export)
	title := "session"
	if switching {
		title = "switch"
	}
	a.open(u, title, args...)

	name := f.profile
	if len(args) == 1 {
		name = args[0]
	}
	var chosen aws.Profile
	switch {
	case name != "":
		var ok bool
		if chosen, ok = profiles.Get(name); !ok {
			return fmt.Errorf("no profile %q in %s", name, configPath)
		}
	case switching:
		if chosen, err = a.chooseProfile(ctx, u, a.profileLookup(), profiles); err != nil {
			return err
		}
	default:
		if chosen, err = a.chooseProfile(ctx, u, a.ssoProfileLookup(), profiles); err != nil {
			return err
		}
	}

	target := aws.Target{Profile: chosen.Name, Region: f.region}
	in, printed, err := a.signIn(ctx, u, f, profiles, target, app.FirstOf(f.region, chosen.Region))
	if printed || err != nil {
		return err
	}
	app.PlainOnly(u, "Logged in with profile %s.", chosen.Name)
	region := app.FirstOf(f.region, chosen.Region)

	if !switching {
		if chained := chainedProfiles(profiles, chosen.Name); len(chained) > 0 {
			next, err := a.chooseChained(ctx, u, chosen.Name, chained)
			if err != nil {
				return err
			}
			nextTarget := aws.Target{Profile: next.Name, Region: f.region}
			nextIn, printed, err := a.signIn(ctx, u, f, profiles, nextTarget, app.FirstOf(f.region, next.Region, region))
			if printed {
				return err
			}
			if err != nil {
				u.Warn("Login with the chained profile %s failed: %v", next.Name, err)
				u.Warn("Using the base profile %s.", chosen.Name)
			} else {
				chosen, in = next, nextIn
				region = app.FirstOf(f.region, next.Region, region)
			}
		}
	}

	id := in.id
	info := sessionInfo{Account: id.Account, Profile: chosen.Name, Region: region, ARN: id.ARN, UserID: id.UserID}
	if in.expiryErr != nil {
		u.Warn("Cannot read when the credentials expire: %v", in.expiryErr)
	}
	if !in.expiry.IsZero() {
		info.Expires = &in.expiry
	}
	_ = u.Gap()
	rows := info.rows(u, a.Now())
	if err := u.Result("Session", fieldsOf(rows, "User ID"), ui.Table{Header: []string{"INFO", "VALUE"}, Rows: rows}, info); err != nil {
		return err
	}
	a.warnExpiry(u, chosen.Name, in.expiry)

	sess := session.Session{Cloud: session.AWS, Name: chosen.Name, Region: region, Account: id.Account}
	if err := a.Sessions.Finish(ctx, u, export, sess, awsVars(aws.Target{Profile: chosen.Name}, region, id.Account)); err != nil {
		return err
	}
	return app.EndRail(u)
}

// signedIn holds what the credentials check found. expiryErr is kept apart,
// so an unreadable expiry shows as a warning and does not fail the login.
type signedIn struct {
	id        aws.Identity
	expiry    time.Time
	expiryErr error
}

// signIn checks the credentials of t. A failure triggers a login only when
// the root of the profile chain is SSO, since no other kind can log in. Then
// it checks once more. region only adds to the place in the done line.
func (a *env) signIn(ctx context.Context, u *ui.UI, f *awsFlags, profiles aws.Profiles, t aws.Target, region string) (in signedIn, printed bool, err error) {
	cloud := a.awsCloud(f)
	place := t.Profile
	if region != "" {
		place += " · " + region
	}
	check := func() error {
		return u.Wait(ctx, "Checking the credentials", func(ctx context.Context, p *ui.Progress) error {
			id, err := cloud.Identity(ctx, t)
			if err != nil {
				return err
			}
			in = signedIn{id: id}
			in.expiry, in.expiryErr = cloud.Expiry(ctx, t)
			p.Result("Checked the credentials  " + place)
			return nil
		})
	}
	err = check()
	if err == nil {
		return in, false, nil
	}
	name := app.FirstOf(aws.ProfileOf(t.Profile, a.Getenv), "default")
	root, rerr := profiles.Root(name)
	if rerr != nil || root.Kind != aws.KindSSO {
		return in, false, ui.Hint(fmt.Errorf("AWS credentials are not valid for profile '%s': %w", name, err), "aws configure list --profile "+name)
	}
	if a.G.Explain {
		// The command ends here: the login is the step that --explain shows.
		return in, true, app.Explain(u, app.CmdStep(ssoLoginCmd(root.Name)),
			app.NoteStep("then would check the credentials of %s again and set the session", name))
	}
	if err := a.ssoLogin(ctx, u, root.Name, fmt.Sprintf("The AWS SSO session has expired. Logging in with profile %s...", root.Name)); err != nil {
		return in, false, err
	}
	if err := check(); err != nil {
		return in, false, fmt.Errorf("failed to authenticate with profile '%s' after the SSO login: %w", name, err)
	}
	return in, false, nil
}

// ssoLoginCmd is the command that logs in the SSO profile.
func ssoLoginCmd(profile string) run.Cmd {
	return run.Cmd{Name: run.AWS.Name, Args: []string{"sso", "login", "--profile", profile}}
}

// ssoLogin runs aws sso login for profile. The tool prints a URL and a code
// that the user needs, so its output stays visible: under the rail line when
// there is a rail, else on stderr after the line plain.
func (a *env) ssoLogin(ctx context.Context, u *ui.UI, profile, plain string) error {
	if u.RailOpen() {
		u.Info("Opening the browser to log in with `%s`", profile)
	} else {
		u.Info("%s", plain)
	}
	return u.Wait(ctx, "Logging in with "+profile, func(ctx context.Context, p *ui.Progress) error {
		out := u.Err
		if p != nil {
			out = p.Output(true)
		}
		c := ssoLoginCmd(profile)
		c.Foreground, c.Stdin, c.Stdout, c.Stderr = true, u.In, out, out
		err := a.Runner().Run(ctx, c)
		if err != nil {
			return fmt.Errorf("aws sso login --profile %s failed: %w", profile, err)
		}
		p.Result("Logged in with " + profile)
		return nil
	})
}

// awsLogin logs in the root of the profile chain, since the root holds the
// SSO settings.
func (a *env) awsLogin(ctx context.Context, f *awsFlags, args []string) error {
	if err := run.Need(a.Runner(), run.AWS); err != nil {
		return err
	}
	profiles, _, err := a.loadProfiles()
	if err != nil {
		return err
	}
	name := f.profile
	if len(args) == 1 {
		name = args[0]
	}
	u := a.UI()
	a.open(u, "login", args...)
	name = aws.ProfileOf(name, a.Getenv)
	if name == "" {
		p, err := a.chooseProfile(ctx, u, a.ssoProfileLookup(), profiles)
		if err != nil {
			return err
		}
		name = p.Name
	}
	root, err := profiles.Root(name)
	if err != nil {
		return err
	}
	if root.Kind != aws.KindSSO {
		return fmt.Errorf("profile %q does not use SSO: its credentials come from the %s profile %q. Nothing to log in to", name, root.Kind, root.Name)
	}
	if a.G.Explain {
		return app.Explain(u, app.CmdStep(ssoLoginCmd(root.Name)))
	}
	if err := a.ssoLogin(ctx, u, root.Name, fmt.Sprintf("Logging in with profile %s...", root.Name)); err != nil {
		return err
	}
	return app.EndRail(u)
}

func allProfiles(p aws.Profiles) []aws.Profile {
	var out []aws.Profile
	for _, n := range p.Names() {
		pr, _ := p.Get(n)
		out = append(out, pr)
	}
	return out
}

func ssoProfiles(p aws.Profiles) []aws.Profile {
	var out []aws.Profile
	for _, pr := range allProfiles(p) {
		if pr.Kind == aws.KindSSO {
			out = append(out, pr)
		}
	}
	return out
}

// chainedProfiles returns the profiles that take their credentials from the
// profile name, through source_profile.
func chainedProfiles(p aws.Profiles, name string) []aws.Profile {
	var out []aws.Profile
	for _, pr := range allProfiles(p) {
		if pr.SourceProfile == name {
			out = append(out, pr)
		}
	}
	return out
}

// chooseProfile picks one profile from lk. A lone profile needs no question,
// and a note says it was taken. profiles must be the set that lk read.
func (a *env) chooseProfile(ctx context.Context, u *ui.UI, lk job.Lookup, profiles aws.Profiles) (aws.Profile, error) {
	c, only, err := a.autoPick(ctx, u, lk, nil)
	if err != nil {
		return aws.Profile{}, err
	}
	if only {
		u.Info("Using the only %s: %s", lk.What, c.Value)
	}
	p, ok := profiles.Get(c.Value)
	if !ok {
		return aws.Profile{}, fmt.Errorf("no profile %q", c.Value)
	}
	return p, nil
}

// chainedLookup covers list, the profiles that chain from base. The current
// profile is marked in the pick list.
func (a *env) chainedLookup(base string, list []aws.Profile) job.Lookup {
	return job.Lookup{
		Kind:    job.KindProfile,
		What:    "chained profile",
		Title:   "Pick a chained profile of " + base,
		Hint:    "ck aws switch",
		Header:  []string{"PROFILE", "REGION", "ROLE"},
		Current: func() string { return a.Getenv("AWS_PROFILE") },
		Find: func(_ context.Context, ref string) ([]job.Choice, error) {
			found := make([]job.Choice, len(list))
			for i, p := range list {
				found[i] = job.Choice{
					Value: p.Name,
					Label: p.Name,
					Cells: []string{p.Name, app.FirstOf(p.Region, "N/A"), app.FirstOf(p.RoleARN, "N/A")},
				}
			}
			return job.Match(found, ref), nil
		},
	}
}

// chooseChained picks among the profiles that chain from base. One profile
// is taken without a question.
func (a *env) chooseChained(ctx context.Context, u *ui.UI, base string, list []aws.Profile) (aws.Profile, error) {
	if len(list) > 1 {
		app.RailOnly(u, "The profile `%s` uses `%s` as its source. Pick the one to use.", list[0].Name, base)
	}
	c, only, err := a.autoPick(ctx, u, a.chainedLookup(base, list), nil)
	if err != nil {
		return aws.Profile{}, err
	}
	if only {
		u.Info("Found the chained profile %s.", c.Value)
	}
	i := slices.IndexFunc(list, func(p aws.Profile) bool { return p.Name == c.Value })
	return list[i], nil
}

// accountLabel gives the account ID when the profile has one. Else it gives
// the kind of profile, so the cell is never empty.
func accountLabel(p aws.Profile) string {
	if p.AccountID != "" {
		return formatAccount(p.AccountID)
	}
	return "(" + string(p.Kind) + ")"
}

// leftTone picks the color for the time left. It follows the same limits as
// warnExpiry, and red means expired.
func leftTone(left time.Duration) ui.Tone {
	switch {
	case left <= 0:
		return ui.ToneFail
	case left < expiryWarning:
		return ui.ToneWarn
	}
	return ui.ToneOK
}

// rows returns the rows of the table and of the closing box. now sets the
// time left shown next to the expiry.
func (s sessionInfo) rows(u *ui.UI, now time.Time) [][]string {
	rows := [][]string{
		{"Account", formatAccount(s.Account)},
		{"Profile", s.Profile},
		{"Region", app.FirstOf(s.Region, "N/A")},
		{"Identity ARN", s.ARN},
		{"User ID", s.UserID},
	}
	if s.Expires != nil {
		left := s.Expires.Sub(now)
		minutes := fmt.Sprintf("in %d min", int(max(left, 0)/time.Minute))
		rows = append(rows, []string{"Expires", fmt.Sprintf("%s (%s)", s.Expires.UTC().Format(time.RFC3339), u.Paint(leftTone(left), minutes))})
	}
	return rows
}

// fieldsOf converts label and value rows to box fields. The labels in skip
// stay out of the box, which the table keeps.
func fieldsOf(rows [][]string, skip ...string) []ui.Field {
	var out []ui.Field
	for _, r := range rows {
		if !slices.Contains(skip, r[0]) {
			out = append(out, ui.Field{Label: r[0], Value: r[1]})
		}
	}
	return out
}

// formatAccount splits a 12 digit account ID in groups of four, for the eye.
// Any other text stays as it is.
func formatAccount(id string) string {
	if len(id) != 12 {
		return id
	}
	return id[0:4] + "-" + id[4:8] + "-" + id[8:12]
}

// warnExpiry warns on stderr when the credentials end soon, with a stronger
// word in the last five minutes. The text names the command that logs in
// again. A zero expiry means the credentials never end.
func (a *env) warnExpiry(u *ui.UI, profile string, expiry time.Time) {
	if expiry.IsZero() {
		return
	}
	left := expiry.Sub(a.Now())
	minutes := int(max(left, 0) / time.Minute)
	switch {
	case left <= expiryCritical:
		u.Warn("CRITICAL: the AWS credentials expire in %d minute(s). Log in again now: ck aws login %s", minutes, profile)
	case left <= expiryWarning:
		u.Warn("The AWS credentials expire in %d minute(s). Log in again soon: ck aws login %s", minutes, profile)
	}
}
