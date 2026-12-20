package cli

import (
	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
)

// guarded is a Cloud that stops a command before its first call to the cloud
// when the terminal has no session for that cloud. The person then gets the
// session hint, not a raw credential error.
type guarded struct {
	Cloud
	f *app.Factory
}

// guard wraps c, so each cloud gets the check without its own code.
func guard(f *app.Factory, c Cloud) Cloud { return guarded{Cloud: c, f: f} }

// Command returns the command of the cloud, with the session check in front of
// each command that calls the cloud. Under --explain the check is skipped.
func (g guarded) Command() *cobra.Command {
	cmd := g.Cloud.Command()
	p := g.PassThrough()
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		if inner := c.RunE; inner != nil && callsCloud(c) {
			c.RunE = func(cmd *cobra.Command, args []string) error {
				// Explain only prints the command, so it needs no session.
				if g.f.G.Explain {
					return inner(cmd, args)
				}
				if err := g.f.PassThrough.RequireSession(cmd.Context(), p); err != nil {
					return err
				}
				return inner(cmd, args)
			}
		}
		for _, child := range c.Commands() {
			walk(child)
		}
	}
	walk(cmd)
	return cmd
}

// callsCloud decides from the tags of package job. A command that lists,
// writes, hands the terminal to a tool, or takes the name of a cloud object
// calls the cloud. Pass-through commands are not guarded here: they check the
// session themselves.
func callsCloud(c *cobra.Command) bool {
	kind, hasArg := job.ArgKind(c)
	if p := c.Parent(); p != nil && p.Name() == "host" && kind != job.KindInstance {
		// host ls and host rm read local host entries only.
		return false
	}
	if hasArg {
		switch kind {
		case job.KindInstance, job.KindECSCluster, job.KindECSService, job.KindECSTask, job.KindECSContainer, job.KindMIGGroup:
			return true
		}
	}
	return job.Lists(c) || job.Writes(c) || job.Interactive(c) || app.CallsCloud(c)
}
