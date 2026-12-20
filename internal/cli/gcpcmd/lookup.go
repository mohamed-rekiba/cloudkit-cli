package gcpcmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/gcp"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/text"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// This file holds the lookups of ck gcp. Each lookup finds the things that an
// argument or a flag can name. job.Lookup then gives the completion, and
// job.Pick gives the pick list.

const (
	groupListHint = "ck gcp mig ls"
	// configListHint is a gcloud command, because ck has no command that lists
	// configurations.
	configListHint   = "gcloud config configurations list"
	configCreateHint = "gcloud config configurations create <name>"
)

// groupHeader is the head of the pick list of groups.
var groupHeader = []string{"NAME", "SCOPE", "LOCATION"}

// configHeader is the head of the pick list of configurations.
var configHeader = []string{"CONFIGURATION", "ACCOUNT", "PROJECT"}

// groupFinder is the lookup for the group argument. A choice carries only a
// name and a key, so it keeps the groups of the last call. A command then gets
// the whole group (size, template) for the choice.
type groupFinder struct {
	a     *env
	f     *gcpFlags
	m     *migFlags
	w     *waiter
	found []gcp.Group
}

func (a *env) groupFinder(f *gcpFlags, m *migFlags) *groupFinder {
	return &groupFinder{a: a, f: f, m: m}
}

// lookup has no Wait. A completion runs in a shell prompt and must draw no
// spinner.
func (gf *groupFinder) lookup() job.Lookup {
	return job.Lookup{Kind: job.KindMIGGroup, What: "group", Hint: groupListHint, Header: groupHeader, Timeout: gf.a.Timeout, Find: gf.find}
}

// lookupOn adds a spinner on u for a command that shows a rail.
func (gf *groupFinder) lookupOn(u *ui.UI) job.Lookup {
	gf.w = &waiter{u: u}
	lk := gf.lookup()
	lk.Wait = gf.w.wait
	return lk
}

// find lists the groups. A name with --region or --zone makes no call. The
// flag already says where the group is, but not its size, so SizeUnknown is set.
func (gf *groupFinder) find(ctx context.Context, ref string) ([]job.Choice, error) {
	if gf.m.region != "" && gf.f.zone != "" {
		return nil, errors.New("--region and --zone exclude each other. Use one of them")
	}
	var list []gcp.Group
	switch {
	case ref != "" && gf.m.region != "":
		list = []gcp.Group{{Name: ref, Scope: gcp.Regional, Location: gf.m.region, SizeUnknown: true}}
	case ref != "" && gf.f.zone != "":
		list = []gcp.Group{{Name: ref, Scope: gcp.Zonal, Location: gf.f.zone, SizeUnknown: true}}
	default:
		var err error
		if ref == "" {
			list, err = gf.a.gcloud(gf.f).ListGroups(ctx, gf.m.region, gf.f.zone)
		} else {
			list, err = gf.a.gcloud(gf.f).FindGroups(ctx, ref)
		}
		if err != nil {
			return nil, gf.a.TimedOut(err)
		}
	}
	gf.found = list
	if len(list) > 0 {
		gf.w.result(gf.foundText(list, ref))
	}
	out := make([]job.Choice, len(list))
	for i, g := range list {
		out[i] = job.Choice{
			Key:    g.Location + "/" + g.Name,
			Value:  g.Name,
			Label:  g.Label(),
			Cells:  []string{g.Name, g.Scope.String(), g.Location},
			Detail: g.Scope.String() + ", " + g.Location,
		}
	}
	return out, nil
}

// foundText writes the done line. A group that a flag names was never
// fetched, so the line says "Using".
func (gf *groupFinder) foundText(list []gcp.Group, ref string) string {
	g := list[0]
	if ref != "" && len(list) == 1 {
		if g.SizeUnknown {
			return "Using " + g.Name + "  " + app.JoinDots(g.Location, gf.f.project)
		}
		return job.FoundText("group", 1, g.Name, g.Location, gf.f.project)
	}
	return job.FoundText("group", len(list), ref, "", gf.place())
}

// group maps a choice back to its group. Two locations can hold the same name,
// so it matches the key and not the name. With no match, the size is unknown.
func (gf *groupFinder) group(c job.Choice) gcp.Group {
	for _, g := range gf.found {
		if g.Location+"/"+g.Name == c.Key {
			return g
		}
	}
	return gcp.Group{Name: c.Value, SizeUnknown: true}
}

// place is the project and location from the flags, for a done line.
func (gf *groupFinder) place() string {
	return app.JoinDots(gf.f.project, gf.m.region, gf.f.zone)
}

// pickGroup returns the group that ref names. With an empty ref, it shows a
// pick list.
func (a *env) pickGroup(ctx context.Context, u *ui.UI, gf *groupFinder, ref string) (gcp.Group, error) {
	c, err := job.Pick(ctx, job.NewPrompter(a.Factory, u), gf.lookupOn(u), ref)
	if err != nil {
		return gcp.Group{}, err
	}
	return gf.group(c), nil
}

// needGroup fails early when no name is given and no pick list can show, so a
// command with no way to ask makes no call.
func (a *env) needGroup(u *ui.UI, gf *groupFinder, ref string) error {
	return job.Need(job.NewPrompter(a.Factory, u), gf.lookup(), ref)
}

// configFinder is the lookup for the argument of session and switch. It keeps
// the last read, so the pick list can mark the active configuration.
type configFinder struct {
	a     *env
	u     *ui.UI
	g     *gcp.GCloud
	w     *waiter
	found []gcp.Configuration
}

func (a *env) configFinder(u *ui.UI) *configFinder {
	return &configFinder{a: a, u: u, g: &gcp.GCloud{Runner: a.Runner()}, w: &waiter{u: u}}
}

// lookup takes the only configuration with no prompt (AutoPick). With more than
// one and no terminal, job.Pick fails and names them.
func (cf *configFinder) lookup() job.Lookup {
	return job.Lookup{
		Kind: job.KindConfiguration, What: "configuration", Hint: configListHint, EmptyHint: configCreateHint,
		Header: configHeader, AutoPick: true, Wait: cf.w.wait, Timeout: cf.a.Timeout, Current: cf.active, Find: cf.find,
	}
}

// active returns the active configuration of the last read, or "".
func (cf *configFinder) active() string {
	for _, c := range cf.found {
		if c.Active {
			return c.Name
		}
	}
	return ""
}

// list reads the configurations. The caller owns the time limit.
func (cf *configFinder) list(ctx context.Context) ([]gcp.Configuration, error) {
	list, err := cf.g.Configurations(ctx)
	if err != nil {
		return nil, err
	}
	cf.found = list
	return list, nil
}

func (cf *configFinder) find(ctx context.Context, ref string) ([]job.Choice, error) {
	list, err := cf.list(ctx)
	if err != nil {
		return nil, cf.a.TimedOut(err)
	}
	var out []job.Choice
	for _, c := range list {
		out = append(out, job.Choice{
			Value:  c.Name,
			Label:  c.Name,
			Cells:  []string{c.Name, app.FirstOf(c.Account, "N/A"), app.FirstOf(c.Project, "N/A")},
			Detail: text.Join(", ", c.Account, c.Project),
		})
	}
	out = job.Match(out, ref)
	switch {
	case len(out) == 0:
	case ref == "" && len(out) == 1:
		cf.w.result("Using the only configuration: " + out[0].Value)
		app.PlainOnly(cf.u, "Using the only configuration: %s", out[0].Value)
	default:
		cf.w.result(fmt.Sprintf("Found %d %s", len(out), text.Plural(len(out), "configuration")))
	}
	return out, nil
}

// config maps a choice back to its configuration. A choice holds only the name.
func (cf *configFinder) config(c job.Choice) gcp.Configuration {
	for _, cfg := range cf.found {
		if cfg.Name == c.Value {
			return cfg
		}
	}
	return gcp.Configuration{Name: c.Value}
}

// pickConfiguration returns the configuration that ref names, or the pick.
func (a *env) pickConfiguration(ctx context.Context, u *ui.UI, cf *configFinder, ref string) (gcp.Configuration, error) {
	c, err := job.Pick(ctx, job.NewPrompter(a.Factory, u), cf.lookup(), ref)
	if err != nil {
		return gcp.Configuration{}, err
	}
	return cf.config(c), nil
}

// projectLookup only feeds the completion of --project.
func (a *env) projectLookup() job.Lookup {
	return job.Lookup{Kind: job.KindProject, What: "project", Timeout: a.Timeout, Find: func(ctx context.Context, ref string) ([]job.Choice, error) {
		list, err := a.gcloud(&gcpFlags{}).ListProjects(ctx)
		if err != nil {
			return nil, a.TimedOut(err)
		}
		var out []job.Choice
		for _, p := range list {
			out = append(out, job.Choice{Value: p.ID, Label: p.ID, Detail: p.Name})
		}
		return job.Match(out, ref), nil
	}}
}

// zoneLookup only feeds the completion of --zone. It reads the project from the
// flags on the line, so the list matches what the user typed.
func (a *env) zoneLookup(f *gcpFlags) job.Lookup {
	return job.Lookup{Kind: job.KindZone, What: "zone", Timeout: a.Timeout, Find: func(ctx context.Context, ref string) ([]job.Choice, error) {
		list, err := a.gcloud(f).ListZones(ctx)
		if err != nil {
			return nil, a.TimedOut(err)
		}
		var out []job.Choice
		for _, z := range list {
			out = append(out, job.Choice{Value: z.Name, Label: z.Name, Detail: text.Join(", ", z.Region, z.Status)})
		}
		return job.Match(out, ref), nil
	}}
}

// waiter runs a lookup inside ui.Wait. A lookup learns its done line only
// after the fetch, so the waiter keeps the Progress for it.
type waiter struct {
	u *ui.UI
	p *ui.Progress
}

func (w *waiter) wait(ctx context.Context, label string, fn func(ctx context.Context) error) error {
	return w.u.Wait(ctx, label, func(ctx context.Context, p *ui.Progress) error {
		w.p = p
		return fn(ctx)
	})
}

// result sets the done line. A completion has no waiter, so a nil waiter is
// legal.
func (w *waiter) result(text string) {
	if w != nil {
		w.p.Result(text)
	}
}

func (a *env) registerLookups(cmd *cobra.Command, f *gcpFlags) {
	a.projectLookup().MustFlag(cmd, "project")
	a.zoneLookup(f).MustFlag(cmd, "zone")
}

// showTool prints the held tool output on stderr, for --verbose with no rail.
// With a rail, the Progress shows it, so nothing is printed twice.
func showTool(u *ui.UI, p *ui.Progress, held *ui.Held, verbose bool) {
	if p == nil && verbose {
		_, _ = io.WriteString(u.Err, held.String())
	}
}

// toolError adds the first lines of the tool output to err, because gcloud
// puts the real cause there and its exit code says little.
func toolError(err error, held *ui.Held) error {
	if err == nil {
		return nil
	}
	if text := held.FirstLines(5); strings.TrimSpace(text) != "" {
		return fmt.Errorf("%w\n%s", err, text)
	}
	return err
}

func inPlace(place string) string {
	if place == "" {
		return ""
	}
	return " in " + place
}
