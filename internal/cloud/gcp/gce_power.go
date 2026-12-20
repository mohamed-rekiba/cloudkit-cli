package gcp

import (
	"context"
	"fmt"
	"io"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

// powerCommands maps a Cloud Kit action to the gcloud verb. gcloud has no
// restart verb: reset is the closest, and it is a hard reboot.
var powerCommands = map[string]string{"start": "start", "stop": "stop", "restart": "reset"}

// PowerCmd is the gcloud call that changes the power state of one instance.
// Without wait, start and stop pass --async: gcloud then returns when it
// accepts the request. A restart never passes --async, so it always waits.
func (g *GCloud) PowerCmd(action, instance, zone string, wait bool) (run.Cmd, error) {
	command, ok := powerCommands[action]
	if !ok {
		return run.Cmd{}, fmt.Errorf("%q is not start, stop, or restart", action)
	}
	args := []string{"compute", "instances", command, instance, "--zone", zone}
	if !wait && action != "restart" {
		args = append(args, "--async")
	}
	return g.cmd(args...), nil
}

// PowerInstance runs the call of PowerCmd and writes the output of gcloud to
// out.
func (g *GCloud) PowerInstance(ctx context.Context, out io.Writer, action, instance, zone string, wait bool) error {
	c, err := g.PowerCmd(action, instance, zone, wait)
	if err != nil {
		return err
	}
	return g.runCmd(ctx, out, c)
}

// PowerWaits tells the caller whether PowerInstance blocks until the change is
// done. The caller uses it to word the done message.
func PowerWaits(action string, wait bool) bool {
	return wait || action == "restart"
}
