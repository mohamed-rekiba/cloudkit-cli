package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/selfupdate"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/shellinit"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// fetchTimeout limits the fetch and install of a release. It is longer than
// --timeout, because an archive is much larger than the answer of a lookup.
const fetchTimeout = 10 * time.Minute

const brewUpgradeCommand = "brew upgrade --cask cloudkit"

// updateCheck is the JSON output of ck update --check.
type updateCheck struct {
	Current         string `json:"current"`
	Latest          string `json:"latest"`
	UpdateAvailable bool   `json:"update_available"`
}

func newUpdateCmd(a *env) *cobra.Command {
	var check bool
	var version string
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Install the latest release",
		Long: `Install the latest release of ck in place of the running binary.

The command checks the archive against checksums.txt of the release before
it replaces anything. --check only says whether a newer release exists.
--version installs one release, which can also be an older one.

When Homebrew installed ck, the command prints "` + brewUpgradeCommand + `" and
changes nothing.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.runUpdate(cmd.Context(), check, version)
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "only say whether a newer release exists")
	cmd.Flags().StringVar(&version, "version", "", "install this version, such as 1.2.3, instead of the latest")
	cmd.MarkFlagsMutuallyExclusive("check", "version")
	return cmd
}

func (a *env) updateClient() *selfupdate.Client {
	return &selfupdate.Client{
		BaseURL: a.deps.UpdateBaseURL,
		HTTP:    a.deps.HTTPClient,
		OS:      runtime.GOOS,
		Arch:    runtime.GOARCH,
	}
}

// executablePath returns the path of the running binary with links followed.
// A Homebrew bin folder holds a link into the Cellar, and the install must
// replace the real file, not the link.
func (a *env) executablePath() (string, error) {
	exe := os.Executable
	if a.deps.Executable != nil {
		exe = a.deps.Executable
	}
	p, err := exe()
	if err != nil {
		return "", fmt.Errorf("find the running binary: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", fmt.Errorf("find the running binary: %w", err)
	}
	return resolved, nil
}

// say prints a result line to stdout. With -o json it goes to stderr, so
// stdout holds only JSON. A caller with an open rail ends the rail instead.
func (a *env) say(format string, args ...any) {
	if a.G.Output.JSON() {
		a.UI().Info(format, args...)
		return
	}
	_, _ = fmt.Fprintf(a.Deps.Stdout, format+"\n", args...)
}

// tagOf returns the release tag, such as v1.2.3.
func tagOf(v selfupdate.Version) string { return "v" + v.String() }

func (a *env) runUpdate(ctx context.Context, check bool, wanted string) error {
	current := a.deps.Build.Version
	cur, curErr := selfupdate.ParseVersion(current)
	client := a.updateClient()
	u := a.UI()
	from := current
	if curErr == nil {
		from = tagOf(cur)
	}

	var target selfupdate.Version
	if wanted != "" {
		v, err := selfupdate.ParseVersion(wanted)
		if err != nil {
			return fmt.Errorf("--version: %w", err)
		}
		target = v
	}
	_ = u.Begin("", "update", "")
	if u.RailOpen() {
		_ = u.Gap()
	}
	if wanted == "" {
		err := app.CallErr(ctx, a.Factory, func(ctx context.Context) error {
			return u.Wait(ctx, "Checking the latest release", func(ctx context.Context, p *ui.Progress) error {
				v, err := client.Latest(ctx)
				if err != nil {
					return err
				}
				target = v
				p.Result(fmt.Sprintf("The latest release is %s, and this is %s", tagOf(v), from))
				return nil
			})
		})
		if err != nil {
			return err
		}
	}

	available := curErr != nil || target.Compare(cur) > 0
	if check {
		return a.reportCheck(current, from, target, curErr != nil, available)
	}
	if wanted == "" && !available {
		return a.settled(fmt.Sprintf("ck %s is the latest version.", cur), "already up to date · "+tagOf(cur))
	}
	if wanted != "" && curErr == nil && target == cur {
		return a.settled(fmt.Sprintf("ck %s is already installed.", cur), tagOf(cur)+" is already installed")
	}

	exe, err := a.executablePath()
	if err != nil {
		return err
	}
	if selfupdate.IsHomebrew(exe, a.Getenv("HOMEBREW_PREFIX")) {
		if u.RailOpen() {
			_ = u.Line(ui.MarkNote, "Homebrew installed ck")
			return u.End(ui.MarkNone, "", brewUpgradeCommand)
		}
		a.say("Homebrew installed ck. Run: %s", brewUpgradeCommand)
		return nil
	}

	if a.G.Explain {
		return app.Explain(u, app.NoteStep("would fetch ck %s for %s/%s, check its checksum, and replace %s", target, runtime.GOOS, runtime.GOARCH, exe))
	}
	dctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	checkDetail := fmt.Sprintf("install %s over %s", target, current)
	if wanted == "" {
		checkDetail = fmt.Sprintf("the latest release is %s, and this is %s", target, current)
	} else {
		_ = u.Line(ui.MarkNote, fmt.Sprintf("Installing %s over %s", tagOf(target), from))
	}
	steps := []ui.Row{{Result: ui.ResultOK, Name: "check", Detail: checkDetail}}
	// stage runs one part of the install behind a spinner. It adds a row to
	// the plain list, and the rail gets the done line.
	stage := func(name, label, done, detail string, fn func() error) error {
		err := u.Wait(dctx, label, func(_ context.Context, p *ui.Progress) error {
			if err := fn(); err != nil {
				return err
			}
			p.Result(done)
			return nil
		})
		if err != nil {
			steps = append(steps, ui.Row{Result: ui.ResultFail, Name: name, Detail: "failed"})
			return err
		}
		steps = append(steps, ui.Row{Result: ui.ResultOK, Name: name, Detail: detail})
		return nil
	}
	platform := runtime.GOOS + "/" + runtime.GOARCH
	var rel *selfupdate.Release
	err = stage("fetch", "Fetching ck "+target.String()+" for "+platform,
		fmt.Sprintf("Fetched ck %s for %s", target, platform), fmt.Sprintf("ck %s for %s", target, platform),
		func() (err error) {
			rel, err = client.Fetch(dctx, target)
			return err
		})
	if err == nil {
		err = stage("verify", "Checking the checksum", "The checksum matches checksums.txt", "the checksum matches checksums.txt", rel.Verify)
	}
	if err == nil {
		err = stage("swap", "Replacing "+exe, "Replaced "+exe, exe, func() error { return rel.Swap(exe) })
	}
	if err != nil {
		if !u.RailOpen() {
			_ = u.Rows(u.Err, steps)
		}
		return err
	}
	steps = a.refreshShellFile(ctx, u, exe, steps)
	if u.RailOpen() {
		return u.End(ui.MarkDone, "installed "+tagOf(target), "")
	}
	if err := u.Rows(u.Err, steps); err != nil {
		return err
	}
	_, err = fmt.Fprintf(u.Err, "Installed ck %s in %s\n", target, exe)
	return err
}

// settled ends a run that has nothing to install. A rail ends with text, and
// plain output gets the sentence plain, as say prints it.
func (a *env) settled(plain, text string) error {
	u := a.UI()
	if u.RailOpen() {
		return u.End(ui.MarkDone, text, "")
	}
	a.say("%s", plain)
	return nil
}

// refreshShellFile makes the new binary write the shell file again, when the
// file exists. The running process holds the old code, and the shell file must
// match the new code, so the new binary does the write. A failure is only a
// warning, because the install itself worked. On a rail, the output of the
// new binary goes to the progress line, so it cannot break the rail.
func (a *env) refreshShellFile(ctx context.Context, u *ui.UI, exe string, steps []ui.Row) []ui.Row {
	if !shellinit.Installed(a.shellEnv(ctx)) {
		return steps
	}
	err := u.Wait(ctx, "Writing the shell file again", func(ctx context.Context, p *ui.Progress) error {
		cmd := run.Cmd{Name: exe, Args: []string{"shell", "install", "--refresh"}, Stderr: a.Deps.Stderr}
		if u.RailOpen() {
			cmd.Stderr = p.Output(a.G.Verbose)
		}
		if err := a.Runner().Run(ctx, cmd); err != nil {
			return err
		}
		p.Result("Wrote the shell file again")
		return nil
	})
	if err != nil {
		u.Warn("Could not write the shell file again: %v. Run: ck shell install", err)
		return steps
	}
	return append(steps, ui.Row{Result: ui.ResultOK, Name: "shell", Detail: "wrote the shell file again"})
}

func (a *env) reportCheck(current, from string, latest selfupdate.Version, dev, available bool) error {
	u := a.UI()
	if a.G.Output.JSON() {
		return u.Print(ui.Table{}, updateCheck{Current: current, Latest: latest.String(), UpdateAvailable: available})
	}
	if u.RailOpen() {
		switch {
		case dev:
			_ = u.Line(ui.MarkNote, fmt.Sprintf("This is a development build (%s), so it counts as older.", current))
			return u.End(ui.MarkWarn, tagOf(latest)+" is out", "ck update")
		case available:
			return u.End(ui.MarkWarn, fmt.Sprintf("%s is out, and this is %s", tagOf(latest), from), "ck update")
		}
		return u.End(ui.MarkDone, "ck "+from+" is the latest version", "")
	}
	switch {
	case dev:
		a.say("This is a development build (%s), so it counts as older. The latest release is %s. Run: ck update", current, latest)
	case available:
		a.say("A newer release exists: %s (you have %s). Run: ck update", latest, current)
	default:
		a.say("ck %s is the latest version.", current)
	}
	return nil
}
