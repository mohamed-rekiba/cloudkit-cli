// Package gcp wraps the gcloud program for the commands of `ck gcp`. It
// builds the arguments, reads the JSON that gcloud prints, and looks up
// instances and groups. It uses no Google SDK: users already have gcloud and
// its login.
package gcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

// Tools lists the programs that the commands of `ck gcp` need on the PATH.
var Tools = []run.Tool{run.GCloud}

// GCloud calls gcloud through a run.Runner, so a test can swap the program
// for a fake. It adds --project to a call when Project is set.
type GCloud struct {
	Runner  run.Runner
	Project string // Empty means gcloud picks the project of the active configuration.
}

// args puts --project last, so it never lands between a verb and its value.
func (g *GCloud) args(args ...string) []string {
	if g.Project != "" {
		args = append(args, "--project", g.Project)
	}
	return args
}

// readJSON runs a read-only call. --format=json fixes the output, whatever
// the user set in the gcloud configuration. The error names the gcloud verb
// but not the full arguments, which can hold user values.
func (g *GCloud) readJSON(ctx context.Context, v any, args ...string) error {
	args = g.args(append(args, "--format=json")...)
	out, err := g.Runner.Output(ctx, run.Cmd{Name: "gcloud", Args: args})
	if err != nil {
		return fmt.Errorf("gcloud %s: %w", args[0], err)
	}
	if err := json.Unmarshal(out, v); err != nil {
		return fmt.Errorf("read the JSON of gcloud %s: %w", args[0], err)
	}
	return nil
}

// cmd builds a gcloud call with --project. A write builds its call here, so
// --explain shows the same call that runCmd would run.
func (g *GCloud) cmd(args ...string) run.Cmd { return run.Cmd{Name: "gcloud", Args: g.args(args...)} }

// runCmd runs c, a call that changes something. It sends stdout and stderr to
// out. Callers pass stderr, so the stdout of `ck` holds data only.
func (g *GCloud) runCmd(ctx context.Context, out io.Writer, c run.Cmd) error {
	c.Stdout, c.Stderr = out, out
	if err := g.Runner.Run(ctx, c); err != nil {
		return fmt.Errorf("gcloud %s: %w", c.Args[0], err)
	}
	return nil
}

// lastSegment shortens the URL that gcloud gives for a resource to its name.
// For .../zones/us-central1-a the result is us-central1-a. An empty URL stays
// empty.
func lastSegment(url string) string {
	if url == "" {
		return ""
	}
	return path.Base(url)
}
