package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/plugin"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// kindPlugin tags the name argument of ck plugin rm, for the pick list.
const kindPlugin job.Kind = "plugin"

// shortSum cuts a SHA-256 to fit a line. The full sum is in the JSON.
func shortSum(sum string) string {
	if len(sum) > 10 {
		return sum[:10] + "…"
	}
	return sum
}

func newPluginCmd(a *env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "plugin",
		Short: "Add a cloud with a plugin program",
		Long: `A plugin is a program named ck-cloud-<name> that adds the cloud <name> to ck,
with the instance commands of the other clouds: ck <name> <group> ls, and so on.
ck keeps the sessions, the pick lists, the progress, the JSON, and the help.

A plugin runs with your rights. ck plugin add copies the program to the plugins
folder and saves its SHA-256 in plugins.json. ck runs the program only while it
has that sum. The plugins folder is $XDG_DATA_HOME/cloudkit/plugins, else
~/.local/share/cloudkit/plugins, or %LOCALAPPDATA%\cloudkit\plugins on Windows.`,
	}
	// plugin ls reads the local folder of plugins only, so it runs.
	ls := a.newPluginLsCmd()
	app.MarkExplain(ls, app.ExplainRuns)
	app.AddGroup(cmd, "Plugins", append(app.MarkExplainAll(app.ExplainShows, a.newPluginAddCmd(), a.newPluginRmCmd()), ls)...)
	return app.Group(cmd)
}

// pluginStore returns the store of the plugins folder. It fails when ck finds
// no place for that folder.
func (a *env) pluginStore() (plugin.Store, error) {
	dir, err := plugin.Dir(a.Getenv, a.GOOS())
	return plugin.Store{Dir: dir}, err
}

// step runs fn behind a spinner. On the rail the spinner leaves its done line.
// With no rail, step prints the done line to stderr, but not with -o json.
func (a *env) step(ctx context.Context, u *ui.UI, label string, fn func() (done string, err error)) error {
	done := ""
	err := u.Wait(ctx, label, func(_ context.Context, p *ui.Progress) error {
		var err error
		if done, err = fn(); err != nil {
			return err
		}
		p.Result(done)
		return nil
	})
	if err == nil && !u.RailOpen() && !u.JSON {
		u.Info("%s", done)
	}
	return err
}

func (a *env) newPluginAddCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "add <file>",
		Short: "Add a plugin program, and trust its SHA-256",
		Long: `Copy the program to the plugins folder, save its SHA-256 in plugins.json, and start it
once to check the handshake. The program must be named ck-cloud-<name>.

A plugin runs as a program with your rights, so ck shows the sum and asks first.
The answer defaults to no. --yes skips the question.`,
		Example: "  ck plugin add ./ck-cloud-my-cloud",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runPluginAdd(cmd.Context(), args[0])
		},
	}
	cmd.ValidArgsFunction = func(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
		return nil, cobra.ShellCompDirectiveDefault
	}
	job.MarkWrites(cmd)
	return cmd
}

func (a *env) runPluginAdd(ctx context.Context, file string) error {
	name, err := plugin.NameOf(file, builtinKeys(a.Factory)...)
	if err != nil {
		return err
	}
	store, err := a.pluginStore()
	if err != nil {
		return err
	}
	if _, found, err := store.Get(ctx, name); err != nil {
		return err
	} else if found {
		return ui.Hint(fmt.Errorf("the plugin %s is already added", name), "ck plugin rm "+name)
	}
	base := filepath.Base(file)
	u := a.UI()
	_ = u.Begin("", "plugin add", base)
	if u.RailOpen() {
		_ = u.Gap()
	}
	var sum string
	if err := a.step(ctx, u, "Reading "+base, func() (string, error) {
		var err error
		sum, err = plugin.FileSum(ctx, file)
		return "Read " + base + "  SHA-256 " + shortSum(sum), err
	}); err != nil {
		return err
	}
	if a.G.Explain {
		return app.Explain(u, app.NoteStep("would copy %s to %s, save its SHA-256 %s in %s, and start it once to check it", base, a.tilde(store.Dir), shortSum(sum), plugin.IndexFile))
	}
	u.Warn("A plugin runs as a program with your rights. Add only a plugin that you trust.")
	if err := u.Confirm(ctx, fmt.Sprintf("Add %s with the SHA-256 %s?", base, shortSum(sum)), a.G.Yes); err != nil {
		return err
	}

	e := plugin.Entry{Name: name, SHA256: sum}
	if err := a.step(ctx, u, "Copying the program", func() (string, error) {
		var err error
		e.File, err = store.Install(ctx, file, name, sum)
		return "Copied the program to " + a.tilde(store.Dir), err
	}); err != nil {
		return err
	}
	// A failure after the copy must not leave a program that nothing trusts.
	undo := func(err error) error {
		// A canceled ctx must not stop the cleanup.
		_ = store.Remove(context.WithoutCancel(ctx), name)
		_ = os.Remove(filepath.Join(store.Dir, e.File))
		return err
	}
	if err := a.step(ctx, u, "Saving the SHA-256", func() (string, error) {
		return "Saved the SHA-256 in " + plugin.IndexFile, store.Save(ctx, e)
	}); err != nil {
		return undo(err)
	}
	if err := a.step(ctx, u, "Starting the plugin", func() (string, error) {
		// Verify returns the entry on an error too, and undo needs e.File. Set e
		// inside the function: app.Call returns a zero value on an error.
		err := app.CallErr(ctx, a.Factory, func(ctx context.Context) error {
			var err error
			e, err = plugin.Verify(ctx, store.Dir, e, builtinKeys(a.Factory)...)
			return err
		})
		return fmt.Sprintf("The plugin answers with protocol %d", e.Protocol), err
	}); err != nil {
		return undo(err)
	}
	if err := store.Save(ctx, e); err != nil {
		return undo(err)
	}
	if u.RailOpen() {
		_ = u.End(ui.MarkDone, "added "+name, "ck "+name+" --help")
	}
	if u.JSON {
		return u.Print(ui.Table{}, infoOf(ctx, store, e))
	}
	return nil
}

// pluginInfo is one row of ck plugin ls, in the table and in the JSON.
type pluginInfo struct {
	Name     string `json:"name"`
	Version  string `json:"version"`
	Protocol int    `json:"protocol"`
	SHA256   string `json:"sha256"`
	File     string `json:"file"`
	State    string `json:"state"`
}

func infoOf(ctx context.Context, store plugin.Store, e plugin.Entry) pluginInfo {
	return pluginInfo{Name: e.Name, Version: e.Version, Protocol: e.Protocol, SHA256: e.SHA256, File: e.File, State: store.State(ctx, e)}
}

func (a *env) newPluginLsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ls",
		Short: "List the plugins and check their programs",
		Long: `List the plugins in plugins.json, and check the SHA-256 of each program. ck starts
no plugin. ck doctor starts each one and shows its state.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			store, err := a.pluginStore()
			if err != nil {
				return err
			}
			list, err := store.List(cmd.Context())
			if err != nil {
				return err
			}
			u := a.UI()
			infos := []pluginInfo{}
			t := ui.Table{Header: []string{"NAME", "VERSION", "PROTOCOL", "SHA-256", "STATE"}}
			for _, e := range list {
				i := infoOf(cmd.Context(), store, e)
				infos = append(infos, i)
				t.Rows = append(t.Rows, []string{i.Name, app.Dash(i.Version), strconv.Itoa(i.Protocol), shortSum(i.SHA256), i.State})
				if i.State != plugin.StateOK && !u.JSON {
					u.Warn("%s: %s. Run `ck plugin rm %s`, then `ck plugin add <file>`", i.Name, i.State, i.Name)
				}
			}
			if len(list) == 0 && !u.JSON {
				u.Warn("No plugin")
				u.Info("Add one with: ck plugin add <file>")
				if u.Color {
					return nil
				}
			}
			return u.Print(t, infos)
		},
	}
	job.MarkLists(cmd)
	return cmd
}

func (a *env) newPluginRmCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "rm [name]",
		Short: "Remove a plugin, its program, and its SHA-256",
		Long: `Delete the program of the plugin and its entry in plugins.json. With no name, ck
shows a pick list.`,
		Example: "  ck plugin rm my-cloud",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runPluginRm(cmd.Context(), app.FirstArg(args))
		},
	}
	a.pluginLookup(nil).Arg(cmd)
	job.MarkWrites(cmd)
	return cmd
}

// pluginLookup feeds the pick list and the completion of ck plugin rm. A nil
// store makes it open the store on each call.
func (a *env) pluginLookup(store *plugin.Store) job.Lookup {
	return job.Lookup{
		Kind: kindPlugin, What: "plugin", Hint: "ck plugin ls", Header: []string{"NAME", "VERSION", "STATE"},
		Find: func(ctx context.Context, ref string) ([]job.Choice, error) {
			s := store
			if s == nil {
				st, err := a.pluginStore()
				if err != nil {
					return nil, err
				}
				s = &st
			}
			list, err := s.List(ctx)
			if err != nil {
				return nil, err
			}
			var out []job.Choice
			for _, e := range list {
				if ref != "" && e.Name != ref {
					continue
				}
				state := s.State(ctx, e)
				out = append(out, job.Choice{
					Value: e.Name, Key: e.Name, Label: e.Name,
					Cells:  []string{e.Name, app.Dash(e.Version), state},
					Detail: app.Dash(e.Version) + ", " + state,
				})
			}
			return out, nil
		},
	}
}

func (a *env) runPluginRm(ctx context.Context, ref string) error {
	store, err := a.pluginStore()
	if err != nil {
		return err
	}
	u := a.UI()
	lk := a.pluginLookup(&store)
	prompter := job.NewPrompter(a.Factory, u)
	if err := job.Need(prompter, lk, ref); err != nil {
		return err
	}
	_ = u.Begin("", "plugin rm", ref)
	if u.RailOpen() {
		_ = u.Gap()
	}
	c, err := job.Pick(ctx, prompter, lk, ref)
	if err != nil {
		return err
	}
	name := c.Value
	e, _, err := store.Get(ctx, name)
	if err != nil {
		return err
	}
	if a.G.Explain {
		return app.Explain(u, app.NoteStep("would delete the program %s and the SHA-256 of %s in %s", e.File, name, plugin.IndexFile))
	}
	if err := u.Confirm(ctx, fmt.Sprintf("Remove the plugin %s and its program %s?", name, e.File), a.G.Yes); err != nil {
		return err
	}
	if err := a.step(ctx, u, "Deleting the program", func() (string, error) { return "Deleted the program", store.RemoveProgram(ctx, e) }); err != nil {
		return err
	}
	if err := a.step(ctx, u, "Removing the SHA-256", func() (string, error) { return "Removed the sum from " + plugin.IndexFile, store.Forget(ctx, name) }); err != nil {
		return err
	}
	if u.RailOpen() {
		_ = u.End(ui.MarkDone, "removed "+name, "")
	}
	return nil
}
