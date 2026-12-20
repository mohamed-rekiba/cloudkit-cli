// Package cli builds the command tree of ck. A command here reads its flags,
// calls the packages below it, and prints the result. It holds no cloud logic.
package cli

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"charm.land/fang/v2"
	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// BuildInfo is the version data that the linker flags set at build time.
type BuildInfo struct {
	Version string
	Commit  string
	Date    string
}

// Deps holds what a command takes from outside the process. main passes real
// values, and a test passes fakes.
type Deps struct {
	// Deps is the part that the command packages below this one share.
	app.Deps
	// Clouds replaces the list of clouds. nil means the function Clouds.
	Clouds func(f *app.Factory) []Cloud
	Build  BuildInfo
	// UpdateBaseURL replaces the releases URL of ck update. Empty means GitHub.
	UpdateBaseURL string
	// HTTPClient sends the requests of ck update. nil means a default client.
	HTTPClient *http.Client
	// Executable replaces os.Executable when it is not nil, so a test can swap a
	// temp file and not its own test binary.
	Executable func() (string, error)
	// GOOS overrides the OS for the shell files and the other paths. It wins
	// over the GOOS of Deps. Empty means the running OS.
	GOOS string
	// NoticeWait overrides how long a finished command waits for the update
	// check. Zero means noticeWait.
	NoticeWait time.Duration
}

// env holds the state that the commands of one run share. It embeds the
// Factory, so a command reaches the parts of the Factory directly.
type env struct {
	*app.Factory
	deps   Deps
	clouds []Cloud
	// cloudCmds are the cloud commands as the root mounts them. The help finds
	// the cloud of a command from this list.
	cloudCmds []*cobra.Command
	// globalNames are the names of the visible global flags, for the help line.
	globalNames []string
	// notice is nil when no update check applies.
	notice *notice
	// root is the tree that generates the completion code.
	root *cobra.Command
}

// Execute runs the command tree with args and returns the exit code of the
// process. main is the only caller that turns the code into an exit.
//
// fang styles the help and adds the nushell completion. ck prints errors
// itself, after the update notice, with its own colors and exit codes. The
// error handler of fang is empty for that reason.
func Execute(ctx context.Context, deps Deps, args []string) int {
	root, a := newRootCmd(deps)
	args = app.RewriteBarePicks(root, args)
	root.SetArgs(args)
	if !deps.Color && deps.Stdout != nil {
		// fang asks the writer if it is a terminal, and a writer that is not a
		// file says no. NO_COLOR alone would still leave bold and underline.
		root.SetOut(plainWriter{deps.Stdout})
	}
	err := fang.Execute(ctx, root,
		fang.WithColorSchemeFunc(ui.HelpColors),
		fang.WithoutVersion(), // ck version already does this
		fang.WithoutManpage(),
		fang.WithHelpSections(a.helpSections),
		fang.WithErrorHandler(func(io.Writer, fang.Styles, error) {}),
	)
	if ctx.Err() == nil {
		a.notice.finish() // a canceled run prints no notice
	}
	if err != nil {
		cmd, _, _ := root.Find(args)
		if cmd == nil {
			cmd = root
		}
		err = ui.UsageHint(err, cmd.CommandPath())
		a.UI().Error(err)
	}
	return run.ExitCode(err)
}

// plainWriter hides the file type of the writer, so the color library of fang
// cannot find a terminal behind it.
type plainWriter struct{ io.Writer }

func newRootCmd(deps Deps) (*cobra.Command, *env) {
	if deps.GOOS != "" {
		deps.Deps.GOOS = deps.GOOS // one OS for all paths
	}
	a := &env{Factory: app.New(deps.Deps), deps: deps}
	if deps.Clouds != nil {
		a.clouds = deps.Clouds(a.Factory)
	} else {
		a.clouds = Clouds(a.Factory)
	}
	a.CloudOf = a.cloudOfProxy
	root := &cobra.Command{
		Use:   "ck",
		Short: "Work with your clouds from the terminal: instances, tunnels, sync, and sessions",
		// Execute prints each error once. A usage dump would bury it.
		SilenceErrors: true,
		SilenceUsage:  true,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			if err := a.CheckFlags(); err != nil {
				return err
			}
			a.notice = a.startNotice(cmd)
			return nil
		},
	}
	a.root = root
	a.ShellOffer = a.offerShell
	root.SetOut(deps.Stdout)
	root.SetErr(deps.Stderr)
	root.SetIn(deps.Stdin)

	a.BindFlags(root)

	for _, c := range a.clouds {
		a.cloudCmds = append(a.cloudCmds, c.Command())
	}
	app.AddGroup(root, "Clouds", a.cloudCmds...)
	app.AddGroup(root, "Files", app.MarkExplainAll(app.ExplainShows, newSyncCmd(a))...)
	// version only prints, so it runs under --explain.
	version := newVersionCmd(a)
	app.MarkExplain(version, app.ExplainRuns)
	doctor, update := newDoctorCmd(a), newUpdateCmd(a)
	app.MarkExplainAll(app.ExplainShows, doctor, update)
	app.AddGroup(root, "Tools", doctor, newPluginCmd(a), update, version, newShellCmd(a))
	// Cobra adds help and completion on its own, outside any group. Put them with the tools.
	root.SetHelpCommandGroupID(app.GroupID("Tools"))
	root.SetCompletionCommandGroupID(app.GroupID("Tools"))
	// Make both commands now, so that the width of the help includes them.
	root.InitDefaultHelpCmd()
	root.InitDefaultCompletionCmd()
	for _, c := range root.Commands() {
		switch c.Name() {
		case "completion":
			c.Short = "Print the completion script of a shell"
			c.Long = "Print the completion script of a shell, so that a tab completes live values.\nRun ck completion <shell> --help to see how to load it."
		case "help":
			c.Short = "Show the help of a command"
		}
	}
	a.shapeHelp(root)
	return root, a
}

func newVersionCmd(a *env) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version and the build",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			b := a.deps.Build
			u := a.UI()
			if u.JSON {
				return u.Print(ui.Table{}, map[string]string{"version": b.Version, "commit": b.Commit, "date": b.Date})
			}
			// No rail: this command makes no call and asks nothing.
			_, err := fmt.Fprintf(u.Out, "%s%s\n", u.Paint(ui.ToneBold, "ck "+b.Version), u.Paint(ui.ToneDim, fmt.Sprintf(" (commit %s, built %s)", b.Commit, b.Date)))
			return err
		},
	}
}
