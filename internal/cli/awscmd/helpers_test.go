package awscmd

import (
	"context"

	"testing"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/app/apptest"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws/awstest"
)

// Deps are the shared parts plus the function that connects to AWS.
type Deps struct {
	app.Deps
	AWSConnect ConnectFunc
}

// runCLI runs ck aws with the fakes of deps. It returns the exit code, stdout,
// and stderr.
func runCLI(t *testing.T, deps Deps, args ...string) (int, string, string) {
	t.Helper()
	return apptest.Run(t, deps.Deps, func(f *app.Factory) *cobra.Command {
		return command(f, deps.AWSConnect)
	}, args...)
}

// execute runs ck aws with ctx. It leaves the writers of deps alone, so the
// caller owns the output.
func execute(ctx context.Context, deps Deps, args []string) int {
	return apptest.Execute(ctx, deps.Deps, func(f *app.Factory) *cobra.Command {
		return command(f, deps.AWSConnect)
	}, args)
}

var escapeCodes = apptest.EscapeCodes

// colorDeps makes both streams a color terminal of cols columns.
func colorDeps(d Deps, cols int) Deps {
	d.Deps = apptest.ColorDeps(d.Deps, cols)
	return d
}

// railDeps makes both streams a color terminal of cols columns where the rail shows.
func railDeps(d Deps, cols int) Deps {
	d.Deps = apptest.RailDeps(d.Deps, cols)
	return d
}

type (
	okSTS   = awstest.STS
	badSTS  = awstest.ExpiredSTS
	fakeEC2 = awstest.EC2
)

var instance = awstest.Instance

var (
	callsStarting = apptest.CallsStarting
	tableValue    = apptest.TableValue
)

// complete asks the hidden __complete command for the choices at the last word,
// as a shell does on Tab.
func complete(t *testing.T, deps Deps, words ...string) (values []string, directive string, stdout string) {
	t.Helper()
	return apptest.Complete(t, func(args ...string) (int, string, string) { return runCLI(t, deps, args...) }, words...)
}

const noFileComp = apptest.NoFileComp

var assertValues = apptest.AssertValues

// command builds ck aws. It also gives the Factory the rule that names the cloud
// of a ProxyCommand. The root does this in a real run.
func command(f *app.Factory, connect ConnectFunc) *cobra.Command {
	c := New(f, connect)
	f.CloudOf = func(proxy string) string {
		if c.OwnsProxy(proxy) {
			return c.Key()
		}
		return ""
	}
	return c.Command()
}
