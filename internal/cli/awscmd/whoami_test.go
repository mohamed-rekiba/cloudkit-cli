package awscmd

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sts"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
)

// userSTS answers as an IAM user. An IAM user has no role to show.
type userSTS struct{}

func (userSTS) GetCallerIdentity(context.Context, *sts.GetCallerIdentityInput, ...func(*sts.Options)) (*sts.GetCallerIdentityOutput, error) {
	return &sts.GetCallerIdentityOutput{
		Account: sdk.String("111111111111"),
		Arn:     sdk.String("arn:aws:iam::111111111111:user/me"),
		UserId:  sdk.String("AIDAEXAMPLE"),
	}, nil
}

func userConnect(w *world) func(context.Context, aws.Target) (*aws.API, error) {
	return func(_ context.Context, tg aws.Target) (*aws.API, error) {
		return &aws.API{Region: tg.Region, STS: userSTS{}, Credentials: w}, nil
	}
}

func TestWhoamiShowsTheTable(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)
	w.env["AWS_PROFILE"] = "dev-sso"
	w.expires = w.now.Add(42 * time.Minute)

	code, out, errOut := w.run("aws", "whoami", "--region", "eu-west-1")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	want := map[string]string{
		"Account":      "1111-1111-1111",
		"Role":         "Admin",
		"Identity ARN": "arn:aws:sts::111111111111:assumed-role/Admin/me",
		"Profile":      "dev-sso",
		"Region":       "eu-west-1",
		"Time left":    "42 min (until 2026-12-19T09:42:00Z)",
	}
	for k, v := range want {
		if got := tableValue(out, k); got != v {
			t.Errorf("%s = %q, want %q\n%s", k, got, v, out)
		}
	}
	if strings.Contains(errOut, "expire") {
		t.Errorf("stderr = %q, want no warning with 42 minutes left", errOut)
	}
	if len(w.logins()) != 0 {
		t.Errorf("whoami ran a login: %v", w.logins())
	}
}

func TestWhoamiTakesTheProfileFromTheFlagThenTheEnvironmentThenDefault(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		env  string
		want string
	}{
		{"the flag wins", []string{"--profile", "prod-sso"}, "dev-sso", "prod-sso"},
		{"AWS_PROFILE", nil, "dev-sso", "dev-sso"},
		{"default", nil, "", "default"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, cfgDevSSO)
			if tt.env != "" {
				w.env["AWS_PROFILE"] = tt.env
			}

			code, out, errOut := w.run(append([]string{"aws", "whoami"}, tt.args...)...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			if got := tableValue(out, "Profile"); got != tt.want {
				t.Errorf("Profile = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestWhoamiWithCredentialsThatCannotExpire(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgKeys)

	code, out, errOut := w.run("aws", "whoami", "--profile", "static-keys")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if got := tableValue(out, "Time left"); got != "does not expire" {
		t.Errorf("Time left = %q", got)
	}
	if errOut != "" {
		t.Errorf("stderr = %q, want no warning", errOut)
	}
}

func TestWhoamiShowsNoRoleForAUser(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgKeys)
	w.deps.AWSConnect = userConnect(w)

	code, out, errOut := w.run("aws", "whoami")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if strings.Contains(out, "Role") || !strings.Contains(out, "user/me") {
		t.Errorf("stdout =\n%s\nwant the ARN of a user and no Role row", out)
	}
}

func TestWhoamiJSONHasRawAccountAndOnlyJSONOnStdout(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)
	w.env["AWS_PROFILE"] = "dev-sso"
	w.expires = w.now.Add(4 * time.Minute)

	code, out, errOut := w.run("aws", "whoami", "-o", "json", "--region", "us-east-1")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	if got["account"] != "111111111111" || got["role"] != "Admin" || got["profile"] != "dev-sso" || got["region"] != "us-east-1" || got["seconds_left"] != float64(240) || got["expires"] == nil {
		t.Errorf("JSON = %v", got)
	}
	if !strings.Contains(errOut, "CRITICAL") {
		t.Errorf("stderr = %q, want the warning on stderr", errOut)
	}
}

func TestWhoamiWarnsWhenTheCredentialsExpireSoon(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)
	w.env["AWS_PROFILE"] = "dev-sso"
	w.expires = w.now.Add(10 * time.Minute)

	_, _, errOut := w.run("aws", "whoami")

	if !strings.Contains(errOut, "expire in 10 minute(s)") || !strings.Contains(errOut, "ck aws login dev-sso") {
		t.Errorf("stderr = %q, want the warning and the login command", errOut)
	}
}

func TestWhoamiWithInvalidCredentialsFailsWithNoLogin(t *testing.T) {
	t.Parallel()
	for name, mutate := range map[string]func(*world){
		"expired SSO": func(w *world) { w.expired = true },
		"broken keys": func(w *world) { w.broken["dev-sso"] = true },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, cfgDevSSO)
			mutate(w)

			code, out, errOut := w.run("aws", "whoami", "--profile", "dev-sso")

			if code != 1 {
				t.Errorf("code = %d, want 1", code)
			}
			for _, want := range []string{"  try: ck aws login dev-sso\n", `"dev-sso"`} {
				if !strings.Contains(errOut, want) {
					t.Errorf("stderr = %q, want %q", errOut, want)
				}
			}
			if out != "" {
				t.Errorf("stdout = %q, want nothing", out)
			}
			if len(w.logins()) != 0 {
				t.Errorf("whoami ran a login: %v", w.logins())
			}
		})
	}
}

func TestWhoamiWithCredentialsThatCannotBeReadFails(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)
	w.expiryErr = errors.New("token expired")

	code, _, errOut := w.run("aws", "whoami")

	if code != 1 || !strings.Contains(errOut, "read the credentials") {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
}

func TestRegionWithExportSetsBothVariables(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)

	code, out, errOut := w.run("aws", "region", "eu-west-1", "--export")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	want := "export AWS_REGION='eu-west-1'\nexport AWS_DEFAULT_REGION='eu-west-1'\n"
	if out != want {
		t.Errorf("stdout = %q, want %q", out, want)
	}
	if !strings.Contains(errOut, "eu-west-1") {
		t.Errorf("stderr = %q, want a note", errOut)
	}
}

func TestRegionInAShellWithNoHookSaysTheShellIsUnchanged(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)

	code, out, errOut := w.run("aws", "region", "eu-west-1")

	if code != 0 || out != "" {
		t.Fatalf("code = %d, stdout = %q, stderr = %q; want 0 and no stdout", code, out, errOut)
	}
	if !strings.Contains(errOut, "The shell is unchanged") || !strings.Contains(errOut, app.ShellInstallHint) {
		t.Errorf("stderr = %q, want the note that the shell is unchanged and the hint", errOut)
	}
	if strings.Contains(errOut, "The region is now") {
		t.Errorf("stderr = %q, must not say that the region changed", errOut)
	}
}

func TestRegionChecksTheShapeOfTheName(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		arg  string
		ok   bool
	}{
		{"a common region", "us-east-1", true},
		{"a region with a double part", "us-gov-west-1", true},
		{"a long area", "ap-southeast-2", true},
		{"upper case", "US-EAST-1", false},
		{"no number", "us-east", false},
		{"a space", "us east 1", false},
		{"a quote", "us-east-1'; id", false},
		{"a command substitution", "$(id)", false},
		{"empty", "", false},
		{"a new line", "us-east-1\nunset PATH", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, cfgDevSSO)

			code, out, errOut := w.run("aws", "region", tt.arg, "--export")

			if tt.ok {
				if code != 0 {
					t.Errorf("code = %d\n%s", code, errOut)
				}
				return
			}
			if code != 1 || out != "" || !strings.Contains(errOut, "is not a region name") {
				t.Errorf("code = %d, stdout = %q, stderr = %q; want 1, no export, and a message", code, out, errOut)
			}
		})
	}
}

func TestRegionNeedsOneArgument(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)

	code, out, _ := w.run("aws", "region", "--export")

	if code != 1 || out != "" {
		t.Errorf("code = %d, stdout = %q; want 1 and nothing", code, out)
	}
}

func TestRegionExportFlagIsHidden(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)

	_, out, _ := w.run("aws", "region", "--help")

	if strings.Contains(out, "--export") {
		t.Errorf("help shows the hidden flag:\n%s", out)
	}
}
