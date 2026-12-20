package job

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/doctor"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshsetup"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// stepAdder records one row of the change list that `host add` shows. name is
// the thing that changed, such as "key pair", and text says what happened.
type stepAdder func(result ui.Result, name, text string)

// hostAdd holds what addHostEntry needs. The steps of `host add` that do not
// depend on the cloud live there: the Include question, the entry, and the
// checks.
type hostAdd struct {
	Setup *sshsetup.Setup
	Entry sshsetup.Entry
	// Cloud is the text of the badge ("AWS" or "GCP"). Kind is "sync" or
	// "tunnel". A sync entry has no RemoteForward, so Kind changes the entry.
	Cloud, Kind string
	DryRun      bool
	// Prepare does the cloud work that the entry needs and writes no file.
	// EC2 makes the key pair here, and GCE checks its key. It runs after the
	// Include question and before the entry is written, so a failure leaves
	// the SSH file as it was. It adds a row for each step. It must not be
	// nil.
	Prepare func(ctx context.Context, add stepAdder) error
	// Next is the command that the screen suggests after a good run.
	Next string
	// Note is an extra sentence under Next.
	Note string
	// Clouds lets doctor find the cloud that owns the entry and run its checks.
	Clouds []doctor.Checker
}

// addHostEntry asks about the Include line before it changes anything. A no
// still writes the entry, and adds a warning row for the missing line, because
// ssh ignores the entry without that line. A dry run shows each change and
// changes nothing. Each change and each check is one row. On the rail that the
// caller opened, the rows go under CHANGES and CHECKS, and the end of the rail
// has the next command. Without a rail, the rows are a plain list on stderr. A
// failure still shows the rows that ran, so the user sees how far it got.
func addHostEntry(ctx context.Context, a *app.Factory, u *ui.UI, h hostAdd) (err error) {
	su := h.Setup
	var changes []ui.Row
	add := func(result ui.Result, name, text string) {
		st := doctor.ChangeStep(name, text, su.Dirs.Home)
		st.Result = result
		changes = append(changes, st)
	}
	su.Out = func(what, text string) { add(ui.ResultOK, what, text) }
	// show writes the rows. summary is the last line of the plain form only.
	show := func(checks []doctor.Check, summary string) error {
		if !u.RailOpen() {
			rows := slices.Clone(changes)
			for _, c := range checks {
				rows = append(rows, doctor.CheckStep(u, c, h.Entry.Host))
			}
			if err := u.Rows(u.Err, rows); err != nil {
				return err
			}
			if summary == "" {
				return nil
			}
			_, err := fmt.Fprintln(u.Err, summary)
			return err
		}
		if err := u.Section(u.Err, "CHANGES"); err != nil {
			return err
		}
		if err := u.Rows(u.Err, changes); err != nil {
			return err
		}
		if len(checks) == 0 {
			return nil
		}
		rows := make([]ui.Row, len(checks))
		for i, c := range checks {
			rows[i] = doctor.CheckStep(u, c, h.Entry.Host)
		}
		if err := u.Section(u.Err, "CHECKS"); err != nil {
			return err
		}
		return u.Rows(u.Err, rows)
	}
	listed := false
	defer func() {
		if err != nil && !listed {
			_ = show(nil, "")
		}
	}()

	includeNeeded, err := su.IncludeNeeded(ctx)
	if err != nil {
		return err
	}
	addInclude := includeNeeded
	if includeNeeded && !h.DryRun {
		question := fmt.Sprintf("Add the line %q at the top of %s?", su.Dirs.IncludeLine(), su.Dirs.SSHConfig())
		if addInclude, err = u.AskDefault(ctx, question, a.G.Yes, true); err != nil {
			return err
		}
	}

	if err := h.Prepare(ctx, add); err != nil {
		return err
	}
	if err := su.WriteEntry(ctx, h.Entry); err != nil {
		return err
	}
	switch {
	case addInclude:
		if err := su.AddInclude(ctx); err != nil {
			return err
		}
	case includeNeeded:
		add(ui.ResultWarn, "Include line", "ssh does not read the host entry until ~/.ssh/config has this line at the top: "+su.Dirs.IncludeLine())
	}

	if h.DryRun {
		listed = true
		const text = "dry run: nothing changed, and doctor did not run"
		if err := show(nil, "Dry run: nothing changed, and doctor did not run."); err != nil {
			return err
		}
		return u.End(ui.MarkDone, text, "")
	}
	var checks []doctor.Check
	// No TimedOut and no app.Call here. A timeout becomes a "fail" row of the
	// doctor with the error text, and the wait never returns an error, so a
	// hint on the error would not reach the row.
	sctx, cancel := a.Short(ctx)
	defer cancel()
	_ = u.Wait(sctx, "Checking the host entry "+h.Entry.Host, func(ctx context.Context, p *ui.Progress) error {
		checks = doctor.HostChecks(ctx, a, h.Entry.Host, false, h.Clouds)
		p.Result("Checked the host entry " + h.Entry.Host)
		return nil
	})
	failed := doctor.Failed(checks)
	listed = true
	shown := checks
	if h.Kind == "sync" {
		// A sync entry has no RemoteForward on purpose, so that warning is
		// noise. The JSON output keeps every check.
		shown = slices.DeleteFunc(slices.Clone(checks), func(c doctor.Check) bool {
			return c.Result == ui.ResultWarn && strings.HasSuffix(c.Check, ": RemoteForward")
		})
	}
	mark, text, next := doctor.CheckFooter(shown, "ready", h.Next)
	summary := ""
	if failed == nil {
		summary = "Next: " + h.Next
		if h.Note != "" {
			summary += ". " + h.Note
		}
	}
	if err := show(shown, summary); err != nil {
		return err
	}
	if u.RailOpen() {
		if failed == nil && h.Note != "" {
			_ = u.Gap()
			_ = u.Line(ui.MarkNote, h.Note)
		}
		_ = u.End(mark, text, next)
	}
	if u.JSON {
		// With -o json, stdout holds the checks and nothing else.
		if err := u.Print(ui.Table{}, checks); err != nil {
			return err
		}
	}
	return failed
}

// completeHosts offers the names of the host entries to `host rm`. It stays
// silent on an error, because a broken completion must not print.
func completeHosts(a *app.Factory) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return func(cmd *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
		su, err := a.SSH.Setup(false)
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		hosts, _ := su.Hosts(cmd.Context())
		return hosts, cobra.ShellCompDirectiveNoFileComp
	}
}

// removeHostEntry asks, then deletes the host entry. When it was the last
// entry, it also deletes the Include line. question builds the text of the
// prompt. after may be nil: it removes what else belongs to the entry, such as
// the key pair of EC2, and runs before the Include line goes. The rows show on
// stderr even after a failed step, so the user sees what is already gone.
func removeHostEntry(ctx context.Context, a *app.Factory, u *ui.UI, host string, question func(*sshsetup.Setup) string, after func(*sshsetup.Setup, string) error) error {
	if err := sshsetup.ValidHost(host); err != nil {
		return err
	}
	explain := a.G.Explain
	su, err := a.SSH.Setup(explain)
	if err != nil {
		return err
	}
	hosts, err := su.Hosts(ctx)
	if err != nil {
		return err
	}
	found := false
	for _, h := range hosts {
		found = found || h == host
	}
	if !found {
		known := "none"
		if len(hosts) > 0 {
			known = strings.Join(hosts, ", ")
		}
		return fmt.Errorf("there is no host entry %q in %s. Entries: %s", host, su.Dirs.HostFile(), known)
	}
	if !explain {
		if err := u.Confirm(ctx, question(su), a.G.Yes); err != nil {
			return err
		}
	}
	var changes []ui.Row
	su.Out = func(what, text string) { changes = append(changes, doctor.ChangeStep(what, text, su.Dirs.Home)) }
	err = func() error {
		if err := su.RemoveEntry(ctx, host); err != nil {
			return err
		}
		if after != nil {
			if err := after(su, host); err != nil {
				return err
			}
		}
		return su.RemoveIncludeIfUnused(ctx)
	}()
	if u.RailOpen() {
		if serr := u.Section(u.Err, "CHANGES"); serr != nil {
			return serr
		}
	}
	_ = u.Rows(u.Err, changes)
	switch {
	case err == nil && explain:
		app.EndExplained(u)
	case err == nil:
		_ = u.End(ui.MarkDone, "removed "+host, "")
	}
	return err
}

// hostInfos lists the entries of this cloud only. One file holds the entries
// of all clouds, and the ProxyCommand shows which cloud wrote an entry.
func (b *builder) hostInfos(ctx context.Context) ([]sshsetup.HostInfo, error) {
	su, err := b.f.SSH.Setup(false)
	if err != nil {
		return nil, err
	}
	all, err := su.Infos(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(i sshsetup.HostInfo) bool { return !b.owner.OwnsProxy(i.ProxyCommand) }), nil
}

// hostHeader is the column row of `host ls` and of the pick list of `host rm`,
// so both show the same table.
var hostHeader = []string{"HOST", "INSTANCE", "USER", "KIND"}

func hostRow(i sshsetup.HostInfo) []string {
	return []string{i.Host, app.Dash(i.Instance), app.Dash(i.User), i.Kind}
}

// hostLookup finds a host entry by name. It sets no Current: no entry counts
// as the one in use, so a pick list has no default.
func (b *builder) hostLookup() Lookup {
	return Lookup{
		Kind: KindHost, What: "host entry", Hint: b.info.Path + " host ls", EmptyHint: b.info.Path + " host add",
		Header: hostHeader, Timeout: b.f.Timeout,
		Find: func(ctx context.Context, ref string) ([]Choice, error) {
			list, err := b.hostInfos(ctx)
			if err != nil {
				return nil, err
			}
			var out []Choice
			for _, i := range list {
				if ref == "" || i.Host == ref {
					out = append(out, Choice{Value: i.Host, Label: i.Host, Cells: hostRow(i)})
				}
			}
			return out, nil
		},
	}
}

// pickHost passes ref through when the user typed a name. Otherwise it shows
// a pick list. Without a terminal the list cannot show, so the call fails and
// names the command that lists the entries.
func (b *builder) pickHost(ctx context.Context, u *ui.UI, ref string) (string, error) {
	if ref != "" {
		return ref, nil // removeHostEntry reports an unknown name
	}
	c, err := Pick(ctx, NewPrompter(b.f, u), b.hostLookup(), "")
	if err != nil {
		return "", err
	}
	return c.Value, nil
}

// lsHostsCmd builds `host ls` for this cloud.
func (b *builder) lsHostsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "ls",
		Short: "List the host entries of ck",
		Long: `List the host entries in the cloudkit SSH file that belong to this
cloud. KIND is sync, or tunnel for an entry with a RemoteForward.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			list, err := b.hostInfos(cmd.Context())
			if err != nil {
				return err
			}
			t := ui.Table{Header: hostHeader}
			for _, i := range list {
				t.Rows = append(t.Rows, hostRow(i))
			}
			u := b.f.UI()
			if len(list) == 0 && !u.JSON {
				if u.ErrColor {
					// A terminal gets two lines, not an empty table.
					_ = u.Say(ui.MarkWarn, "No host entry")
					return u.Say(ui.MarkNote, "Add one with: "+b.info.Path+" host add")
				}
				u.Info("No host entry. Add one with: %s host add", b.info.Path)
			}
			return u.Print(t, list)
		},
	}
}
