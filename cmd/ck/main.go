// Command ck is the Cloud Kit command line for AWS and Google Cloud. This
// file builds the real parts (streams, runner, clock) and hands them to
// cli.Execute. It is the only place that calls os.Exit.
package main

import (
	"context"
	"os"
	"os/signal"
	"time"

	"github.com/charmbracelet/x/term"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cli"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// version, commit, and date stay at these values in a local build. The
// release build sets them with -ldflags.
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

// terminalWidth returns the columns of stdout. It returns 0 when stdout is a
// pipe or a file, so the caller picks a fixed width.
func terminalWidth() int {
	w, _, err := term.GetSize(os.Stdout.Fd())
	if err != nil {
		return 0
	}
	return w
}

func main() {
	// A cancelled ctx lets the child programs stop and the locks go before
	// the exit below. os.Exit skips defers, so stop runs by hand.
	ctx, stop := signal.NotifyContext(context.Background(), stopSignals...)
	streams := ui.DetectStreams(os.Getenv, ui.IsTerminal(os.Stdin), ui.IsTerminal(os.Stdout), ui.IsTerminal(os.Stderr))
	code := cli.Execute(ctx, cli.Deps{
		Deps: app.Deps{
			Stdout:   os.Stdout,
			Stderr:   os.Stderr,
			Stdin:    os.Stdin,
			Runner:   &run.Exec{},
			Getenv:   os.Getenv,
			Now:      time.Now,
			Terminal: streams.Terminal,
			Progress: streams.Progress,
			Color:    streams.Color,
			ErrColor: streams.ErrColor,
			Width:    terminalWidth,
		},
		Build: cli.BuildInfo{Version: version, Commit: commit, Date: date},
	}, os.Args[1:])
	stop()
	os.Exit(code)
}
