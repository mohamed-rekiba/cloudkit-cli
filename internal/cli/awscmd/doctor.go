package awscmd

import (
	"bytes"
	"context"
	"fmt"
	"strings"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/doctor"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

func awsVersionCheck(ctx context.Context, a *env, r run.Runner) doctor.Check {
	const name = "aws version"
	if _, err := r.LookPath("aws"); err != nil {
		return doctor.Fail(name, "aws is not installed")
	}
	ctx, cancel := a.Short(ctx)
	defer cancel()
	// The AWS CLI v1 prints its version on stderr and v2 on stdout, so read both.
	var buf bytes.Buffer
	if err := r.Run(ctx, run.Cmd{Name: "aws", Args: []string{"--version"}, Stdout: &buf, Stderr: &buf}); err != nil {
		return doctor.Fail(name, fmt.Sprintf("aws --version failed: %v", err))
	}
	version, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(buf.String()), "aws-cli/"), " ")
	if !strings.HasPrefix(version, "2.") {
		return doctor.Fail(name, fmt.Sprintf("found %q. Cloud Kit needs AWS CLI v2. %s", version, run.AWS.Hint))
	}
	return doctor.OK(name, version)
}

// awsCredentialsCheck asks sts who t is, and never logs in. bad sets how a
// failure shows: doctor.Fail when the target matters, doctor.Warn when it is
// only the default.
func awsCredentialsCheck(ctx context.Context, a *env, t aws.Target, bad func(string, string) doctor.Check) doctor.Check {
	name := "AWS credentials"
	if t.Profile != "" {
		name += " (" + t.Profile + ")"
	}
	id, err := a.awsCloud(&awsFlags{}).Identity(ctx, t)
	if err != nil {
		hint := "ck aws login"
		if t.Profile != "" {
			hint += " " + t.Profile
		}
		c := bad(name, fmt.Sprintf("not valid: %v. Run: %s", err, hint))
		c.Cloud, c.Hint = "AWS", hint
		return c
	}
	c := doctor.OK(name, id.ARN)
	c.Cloud = "AWS"
	c.Info = app.JoinDots(app.FirstOf(aws.ProfileOf(t.Profile, a.Getenv), "default"), aws.RegionOf("", a.Getenv))
	return c
}
