package aws

import (
	"context"
	"fmt"
	"strings"
	"time"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sts"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

// Who is the data behind `ck aws whoami`.
type Who struct {
	Identity
	Region string
	// Expires is the zero time when the credentials never expire, as with a
	// static access key.
	Expires time.Time
}

// Whoami checks the credentials for t with one STS call. It never starts a
// login. A dead session is an error, and the caller turns it into advice.
func (c *Cloud) Whoami(ctx context.Context, t Target) (Who, error) {
	ctx, cancel := run.WithTimeout(ctx, c.Timeout)
	defer cancel()
	api, err := c.Connect(ctx, t)
	if err != nil {
		return Who{}, err
	}
	out, err := api.STS.GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil {
		return Who{}, err
	}
	w := Who{
		Identity: Identity{Account: sdk.ToString(out.Account), ARN: sdk.ToString(out.Arn), UserID: sdk.ToString(out.UserId)},
		Region:   api.Region,
	}
	if api.Credentials == nil {
		return w, nil
	}
	creds, err := api.Credentials.Retrieve(ctx)
	if err != nil {
		return Who{}, fmt.Errorf("read the credentials: %w", err)
	}
	if creds.CanExpire {
		w.Expires = creds.Expires
	}
	return w, nil
}

// Role returns the role name inside an assumed-role ARN, such as
// arn:aws:sts::111111111111:assumed-role/Admin/my-session. Any other ARN, such
// as one of an IAM user, has no role, so the result is empty.
func Role(arn string) string {
	_, rest, ok := strings.Cut(arn, ":assumed-role/")
	if !ok {
		return ""
	}
	role, _, _ := strings.Cut(rest, "/")
	return role
}

// AccountID asks STS which account the clients of api act in. The account
// can differ from the one in the profile name.
func AccountID(ctx context.Context, api *API) (string, error) {
	out, err := api.STS.GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil {
		return "", err
	}
	return sdk.ToString(out.Account), nil
}
