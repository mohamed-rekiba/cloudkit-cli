package awscmd

import (
	"strings"
	"testing"
)

func TestLoginExplainPrintsTheSSOLoginAndRunsNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO, cfgAdminRole)

	code, out, errOut := w.run("aws", "login", "dev-admin", "--explain")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if out != "aws sso login --profile dev-sso\n" {
		t.Errorf("stdout = %q, want the login of the root profile", out)
	}
	if got := w.logins(); len(got) != 0 {
		t.Errorf("logins = %v, want none", got)
	}
}

func TestSessionExplainWithAnExpiredSessionPrintsTheLoginAndRunsNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)
	w.expired = true

	code, out, errOut := w.run("aws", "session", "dev-sso", "--explain")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if out != "aws sso login --profile dev-sso\n" {
		t.Errorf("stdout = %q, want the login", out)
	}
	if got := w.logins(); len(got) != 0 {
		t.Errorf("logins = %v, want none", got)
	}
}

func TestSessionExplainWithAValidSessionNamesTheVariablesAndSavesNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)

	code, _, errOut := w.run("aws", "session", "dev-sso", "--region", "eu-west-1", "--explain")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	want := "would set AWS_PROFILE=dev-sso, AWS_DEFAULT_PROFILE=dev-sso, AWS_REGION=eu-west-1, AWS_DEFAULT_REGION=eu-west-1, AWS_ACCOUNT_ID=111111111111 in this terminal"
	if !strings.Contains(errOut, want) {
		t.Errorf("stderr = %q, want %q", errOut, want)
	}
	// With no prompt hook, a real session prints the hint of ck shell install.
	// The explain stops before that step.
	if strings.Contains(errOut, "The shell is unchanged") {
		t.Errorf("stderr = %q, want no step after the note", errOut)
	}
}

func TestExplainWithExportFails(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"aws", "session", "dev-sso", "--explain", "--export"},
		{"aws", "logout", "--explain", "--export"},
		{"aws", "region", "eu-west-1", "--explain", "--export"},
	} {
		t.Run(strings.Join(args[:2], " "), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, cfgDevSSO)

			code, out, errOut := w.run(args...)

			if code == 0 || !strings.Contains(errOut, "--explain and --export do not work together") {
				t.Errorf("code = %d, stderr = %q; want the error", code, errOut)
			}
			if out != "" {
				t.Errorf("stdout = %q, want no shell code", out)
			}
		})
	}
}

func TestLogoutAndRegionExplainNameTheVariables(t *testing.T) {
	t.Parallel()
	tests := []struct {
		args []string
		want string
	}{
		{[]string{"aws", "logout", "--explain"}, "would clear AWS_PROFILE, AWS_DEFAULT_PROFILE, AWS_REGION, AWS_DEFAULT_REGION, AWS_ACCOUNT_ID in this terminal"},
		{[]string{"aws", "region", "eu-west-1", "--explain"}, "would set AWS_REGION=eu-west-1, AWS_DEFAULT_REGION=eu-west-1 in this terminal"},
	}
	for _, tt := range tests {
		t.Run(tt.args[1], func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, cfgDevSSO)

			code, out, errOut := w.run(tt.args...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			if !strings.Contains(errOut, tt.want) {
				t.Errorf("stderr = %q, want %q", errOut, tt.want)
			}
			for _, claim := range []string{"cleared.", "The region is now", "The shell is unchanged"} {
				if strings.Contains(errOut, claim) {
					t.Errorf("stderr = %q, want no %q", errOut, claim)
				}
			}
			if out != "" {
				t.Errorf("stdout = %q, want nothing", out)
			}
		})
	}
}

func TestWhoamiExplainNamesTheSDKCall(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)

	code, out, errOut := w.run("aws", "whoami", "--profile", "dev-sso", "--explain")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if want := "would check the credentials of profile dev-sso with sts GetCallerIdentity"; !strings.Contains(errOut, want) {
		t.Errorf("stderr = %q, want %q", errOut, want)
	}
	if out != "" {
		t.Errorf("stdout = %q, want no table", out)
	}
}
