package gcp

import (
	"context"
	"fmt"
	"io"
)

// powerCommands maps a Cloud Kit action to the gcloud verb. gcloud has no
// restart verb: reset is the closest, and it is a hard reboot.
var powerCommands = map[string]string{"start": "start", "stop": "stop", "restart": "reset"}

// PowerInstance changes the power state of one instance and writes the output
// of gcloud to out. Without wait, start and stop pass --async: gcloud then
// returns when it accepts the request. A restart never passes --async, so it
// always waits.
func (g *GCloud) PowerInstance(ctx context.Context, out io.Writer, action, instance, zone string, wait bool) error {
	command, ok := powerCommands[action]
	if !ok {
		return fmt.Errorf("%q is not start, stop, or restart", action)
	}
	args := []string{"compute", "instances", command, instance, "--zone", zone}
	if !wait && action != "restart" {
		args = append(args, "--async")
	}
	return g.runWithOutput(ctx, out, args...)
}

// PowerWaits tells the caller whether PowerInstance blocks until the change is
// done. The caller uses it to word the done message.
func PowerWaits(action string, wait bool) bool {
	return wait || action == "restart"
}
