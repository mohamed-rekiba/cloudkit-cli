package aws

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	sdk "github.com/aws/aws-sdk-go-v2/aws"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

func TestLoginWithNoLoginNamesTheCommandAndRunsNothing(t *testing.T) {
	t.Parallel()
	h := newCloudHarness(t, ssoConfig, true)
	h.cloud.NoLogin = true

	_, err := h.cloud.Login(context.Background(), Target{Profile: "role-on-sso"})

	if err == nil || ui.HintOf(err) != "aws sso login --profile my-profile" {
		t.Errorf("err = %v, hint = %q, want the login command of the root profile", err, ui.HintOf(err))
	}
	if len(h.runner.Calls()) != 0 {
		t.Errorf("ran %v, want no login", h.runner.Names())
	}
}

func TestLoginReturnsTheIdentityWithNoSSOLogin(t *testing.T) {
	t.Parallel()
	h := newCloudHarness(t, ssoConfig, true)
	h.sts.valid = true

	id, err := h.cloud.Login(context.Background(), Target{Profile: "my-profile"})

	if err != nil {
		t.Fatal(err)
	}
	if id.Account != "111111111111" || !strings.HasSuffix(id.ARN, "assumed-role/Admin/me") {
		t.Errorf("identity = %+v", id)
	}
	if len(h.runner.Calls()) != 0 {
		t.Errorf("valid credentials ran %v", h.runner.Names())
	}
}

func TestLoginRunsSSOLoginForTheRootOfAChain(t *testing.T) {
	t.Parallel()
	h := newCloudHarness(t, ssoConfig, true)

	id, err := h.cloud.Login(context.Background(), Target{Profile: "role-on-sso"})

	if err != nil {
		t.Fatal(err)
	}
	if id.Account == "" {
		t.Error("no identity after the login")
	}
	calls := h.runner.Calls()
	if len(calls) != 1 || calls[0].String() != "aws sso login --profile my-profile" || !calls[0].Foreground {
		t.Errorf("calls = %v, want one foreground login of the root profile", calls)
	}
}

func TestLoginDoesNotRunSSOLoginForKeys(t *testing.T) {
	t.Parallel()
	h := newCloudHarness(t, ssoConfig, true)

	_, err := h.cloud.Login(context.Background(), Target{Profile: "keys"})

	if err == nil || !strings.Contains(err.Error(), "not valid for profile 'keys'") {
		t.Errorf("err = %v, want not valid", err)
	}
	if len(h.runner.Calls()) != 0 {
		t.Errorf("ran %v for a profile that is not SSO", h.runner.Names())
	}
}

type fixedCreds struct {
	creds sdk.Credentials
	err   error
}

func (f fixedCreds) Retrieve(context.Context) (sdk.Credentials, error) { return f.creds, f.err }

func TestExpiry(t *testing.T) {
	t.Parallel()
	end := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		creds   sdk.CredentialsProvider
		want    time.Time
		wantErr bool
	}{
		{"no provider", nil, time.Time{}, false},
		{"credentials that cannot expire", fixedCreds{creds: sdk.Credentials{CanExpire: false, Expires: end}}, time.Time{}, false},
		{"credentials that expire", fixedCreds{creds: sdk.Credentials{CanExpire: true, Expires: end}}, end, false},
		{"a provider that fails", fixedCreds{err: errors.New("token expired")}, time.Time{}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newCloudHarness(t, ssoConfig, true)
			h.cloud.Connect = func(context.Context, Target) (*API, error) {
				return &API{Credentials: tt.creds}, nil
			}

			got, err := h.cloud.Expiry(context.Background(), Target{Profile: "my-profile"})

			if (err != nil) != tt.wantErr || !got.Equal(tt.want) {
				t.Errorf("Expiry = %v, %v; want %v, error=%v", got, err, tt.want, tt.wantErr)
			}
		})
	}
}
