package gcpcmd

import (
	"context"
	"testing"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/app/apptest"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/gcp/gcptest"
)

// Deps shortens app.Deps in the test code.
type Deps = app.Deps

// runCLI runs ck gcp with fakes, and returns the exit code, stdout, and
// stderr.
func runCLI(t *testing.T, deps Deps, args ...string) (int, string, string) {
	t.Helper()
	return apptest.Run(t, deps, func(f *app.Factory) *cobra.Command {
		return command(f)
	}, args...)
}

var (
	callsStarting = apptest.CallsStarting
	tableValue    = apptest.TableValue
)

// execute is like runCLI, but it takes the context, and it leaves the
// writers of deps as they are.
func execute(ctx context.Context, deps Deps, args []string) int {
	return apptest.Execute(ctx, deps, func(f *app.Factory) *cobra.Command {
		return command(f)
	}, args)
}

var (
	instanceJSON = gcptest.InstanceJSON
	jsonList     = gcptest.JSONList
	groupJSON    = gcptest.GroupJSON
)

// complete runs the hidden __complete command, as a shell does on Tab.
func complete(t *testing.T, deps Deps, words ...string) (values []string, directive string, stdout string) {
	t.Helper()
	return apptest.Complete(t, func(args ...string) (int, string, string) { return runCLI(t, deps, args...) }, words...)
}

const noFileComp = apptest.NoFileComp

var assertValues = apptest.AssertValues

// command builds ck gcp, and gives the Factory the rule of the registry that
// names the cloud of a ProxyCommand: the root does this in a real run.
func command(f *app.Factory) *cobra.Command {
	c := New(f)
	f.CloudOf = func(proxy string) string {
		if c.OwnsProxy(proxy) {
			return c.Key()
		}
		return ""
	}
	return c.Command()
}
