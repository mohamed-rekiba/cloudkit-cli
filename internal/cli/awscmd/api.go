package awscmd

import (
	"context"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
)

// awsAPI connects for the target of the flags. --timeout limits the call.
func (a *env) awsAPI(ctx context.Context, f *awsFlags) (*aws.API, error) {
	return app.Call(ctx, a.Factory, func(ctx context.Context) (*aws.API, error) {
		return a.connect(ctx, f.target())
	})
}
