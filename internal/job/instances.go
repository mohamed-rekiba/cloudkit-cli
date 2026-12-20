package job

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/doctor"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// Parts is everything the builder needs from one cloud. A cloud may also
// implement Preparer, Proxier, and Flagger. Those are optional, so Instances
// finds them with a type assertion on the same value.
type Parts interface {
	Info() Info
	Finder
	Power
	Shell
	Forwarder
	SSH
	Hoster
	Explainer
}

// builder holds the shared state of the commands of one cloud, so each
// command method reads from one place.
type builder struct {
	f     *app.Factory
	c     Parts
	info  Info
	owner doctor.Checker
	flags []Flag
}

// Instances builds the instance commands of one cloud, such as ck aws ec2:
// ls, start, stop, restart, ssh, port-forward, tunnel, sync, host, and the
// optional prepare and proxy. owner is the cloud that host add checks with
// the doctor.
func Instances(f *app.Factory, c Parts, owner doctor.Checker) *cobra.Command {
	b := &builder{f: f, c: c, info: c.Info(), owner: owner}
	if fl, ok := c.(Flagger); ok {
		b.flags = fl.Flags()
	}
	cmd := &cobra.Command{Use: b.info.Group, Short: b.info.Short, Long: b.info.Long}
	instances := []*cobra.Command{b.lsCmd(), b.powerCmd(ActionStart), b.powerCmd(ActionStop), b.powerCmd(ActionRestart)}
	connect := []*cobra.Command{b.sshCmd(), b.portForwardCmd(), b.tunnelCmd()}
	if p, ok := c.(Preparer); ok {
		instances = append(instances, b.prepareCmd(p))
	}
	if p, ok := c.(Proxier); ok {
		connect = append(connect, b.proxyCmd(p))
	}
	sync := b.syncCmd()
	// Each of these stops where it would act under --explain.
	for _, c := range append(append(instances, connect...), sync) {
		app.MarkExplain(c, app.ExplainShows)
	}
	app.AddGroup(cmd, "Instances", instances...)
	app.AddGroup(cmd, "Connect", connect...)
	app.AddGroup(cmd, "Files", sync)
	app.AddGroup(cmd, "Setup", b.hostCmd())
	return app.Group(cmd)
}

// text returns the help of a job. Each field that the cloud sets wins over def.
func (b *builder) text(job string, def Text) Text {
	t := b.info.Text[job]
	if t.Short == "" {
		t.Short = def.Short
	}
	if t.Long == "" {
		t.Long = def.Long
	}
	if t.Example == "" {
		t.Example = def.Example
	}
	return t
}

// addFlags adds the extra flags that the cloud asks for this job.
func (b *builder) addFlags(cmd *cobra.Command, job string) {
	for _, fl := range b.flags {
		if fl.Job != job {
			continue
		}
		switch fl.Type {
		case FlagBool:
			cmd.Flags().Bool(fl.Name, fl.Default == "true", fl.Usage)
		case FlagInt:
			cmd.Flags().Int(fl.Name, atoi(fl.Default), fl.Usage)
		case FlagStrings:
			cmd.Flags().StringArray(fl.Name, nil, fl.Usage)
		default:
			cmd.Flags().String(fl.Name, fl.Default, fl.Usage)
			if fl.Pick != nil {
				app.MarkPick(cmd, fl.Name)
				fl.Pick.MustFlag(cmd, fl.Name)
			}
		}
	}
	for _, fl := range b.flags {
		if fl.Job != job {
			continue
		}
		for _, other := range fl.Exclusive {
			cmd.MarkFlagsMutuallyExclusive(fl.Name, other)
		}
	}
}

func atoi(s string) int {
	var n int
	_, _ = fmt.Sscanf(s, "%d", &n)
	return n
}

// values reads the flags that the cloud declares for a job. A flag has an
// entry when the user set it, or when it has a default.
func (b *builder) values(cmd *cobra.Command, job string) Values {
	v := Values{}
	for _, fl := range b.flags {
		if fl.Job != job {
			continue
		}
		f := cmd.Flags().Lookup(fl.Name)
		if f == nil || !f.Changed && fl.Default == "" {
			continue
		}
		if fl.Type == FlagStrings {
			l, _ := cmd.Flags().GetStringArray(fl.Name)
			v[fl.Name] = l
			continue
		}
		v[fl.Name] = []string{f.Value.String()}
	}
	return v
}

// pickBare fills in each pick flag of job that the user gave with no value:
// it shows the pick list of the flag and puts the choice into v.
func (b *builder) pickBare(ctx context.Context, u *ui.UI, cmd *cobra.Command, job string, v Values) error {
	for _, fl := range b.bareFlags(cmd, job) {
		lk := *fl.Pick
		lk.Wait = func(ctx context.Context, label string, fn func(ctx context.Context) error) error {
			return b.call(ctx, u, label, func(ctx context.Context, _ *ui.Progress) error { return fn(ctx) })
		}
		c, err := Pick(ctx, NewPrompter(b.f, u), lk, "")
		if err != nil {
			return err
		}
		v[fl.Name] = []string{c.Value}
	}
	return nil
}

// needBare fails before any call when a bare pick flag of job has no
// terminal for its list. The error names the command that lists the values.
func (b *builder) needBare(u *ui.UI, cmd *cobra.Command, job string) error {
	for _, fl := range b.bareFlags(cmd, job) {
		if err := Need(NewPrompter(b.f, u), *fl.Pick, ""); err != nil {
			return err
		}
	}
	return nil
}

func (b *builder) bareFlags(cmd *cobra.Command, job string) []Flag {
	var out []Flag
	for _, fl := range b.flags {
		if fl.Job == job && fl.Pick != nil && app.NoValue(cmd, fl.Name) {
			out = append(out, fl)
		}
	}
	return out
}

// ParsePairs turns the values of a repeatable flag such as --tag into a map.
// Each value must have the form k=v.
func ParsePairs(flag string, values []string) (map[string]string, error) {
	out := map[string]string{}
	for _, l := range values {
		k, v, ok := strings.Cut(l, "=")
		if !ok || k == "" {
			return nil, fmt.Errorf("--%s %q: use the form k=v", flag, l)
		}
		out[k] = v
	}
	return out, nil
}

// needTools fails early when a tool is missing. A command that always starts
// a tool passes always as true. Other commands need the tools only when the
// cloud runs a tool for each call (Info.CallsTool), as GCP does with gcloud.
func (b *builder) needTools(always bool) error {
	if !always && !b.info.CallsTool {
		return nil
	}
	return run.Need(b.f.Runner(), b.info.Tools...)
}

// call runs fn with a progress line. --timeout limits it.
func (b *builder) call(ctx context.Context, u *ui.UI, label string, fn func(ctx context.Context, p *ui.Progress) error) error {
	return app.WaitCallErr(ctx, b.f, u, label, fn)
}

// begin opens the rail. The title shows the badge, the path of the command,
// and the arguments as the user typed them.
func (b *builder) begin(u *ui.UI, job, right string) {
	_ = u.Begin(b.info.Badge, b.info.Group+" "+job, right)
	if u.RailOpen() {
		_ = u.Gap()
	}
}

// end closes the rail only when it is open, because a lookup or a prompt may
// have closed it already.
func end(u *ui.UI, mark ui.Mark, text, next string) {
	if u.RailOpen() {
		_ = u.End(mark, text, next)
	}
}

// listHint is the command that an error message points to for a list.
func (b *builder) listHint() string { return b.info.Path + " ls" }

// instanceLookup builds the lookup for the instance argument. A choice holds
// only text, so found maps the key of each choice back to its Instance.
func (b *builder) instanceLookup(u *ui.UI, found map[string]Instance) Lookup {
	return Lookup{
		Kind: KindInstance, What: "instance", Hint: b.listHint(), Timeout: b.f.Timeout, StartHint: b.info.Path + " start",
		Header: app.InstanceHeader,
		Find: func(ctx context.Context, ref string) ([]Choice, error) {
			var list []Instance
			label := "Listing instances"
			if ref != "" {
				label = "Finding " + ref
			}
			err := b.call(ctx, u, label, func(ctx context.Context, p *ui.Progress) error {
				var err error
				if ref == "" {
					list, err = b.c.List(ctx, ListFilter{})
				} else {
					list, err = b.c.Find(ctx, ref)
				}
				if err == nil {
					p.Result(b.foundText(list, ref))
				}
				return err
			})
			if err != nil {
				return nil, err
			}
			out := make([]Choice, len(list))
			for i, inst := range list {
				out[i] = inst.choice()
				if !b.info.CompleteIDs {
					out[i].Aliases = nil
				}
				found[out[i].Key] = inst
			}
			return out, nil
		},
	}
}

// choice maps the instance to a row for a pick list and for completion. The
// key joins ID, name, and zone, so two instances with one name stay apart.
func (i Instance) choice() Choice {
	value := i.Name
	if value == "" {
		value = i.ID
	}
	var aliases []string
	if i.ID != "" && i.ID != value {
		aliases = []string{i.ID}
	}
	return Choice{
		Key: i.ID + "/" + i.Name + "/" + i.Zone, Value: value, Aliases: aliases,
		Label: i.Label(), Cells: []string{app.Dash(i.Name), i.ID, string(i.State), i.Zone},
		Detail: i.detail(), State: i.State,
	}
}

// detail is the hint that the shell shows next to the name in a completion.
func (i Instance) detail() string {
	var parts []string
	for _, p := range []string{i.ID, i.Zone, string(i.State)} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, ", ")
}

// pick returns the instance that ref names. When ref is empty, the user picks
// from a list of the instances in the state want.
func (b *builder) pick(ctx context.Context, u *ui.UI, ref string, want State) (Instance, error) {
	if b.f.G.Explain && ref != "" {
		// --explain makes only the calls that fill in the command. A ref that
		// is enough needs none, and the state is a check, so it is skipped.
		if inst, ok := b.c.ExplainFind(ref); ok {
			return inst, nil
		}
		want = ""
	}
	found := map[string]Instance{}
	lk := b.instanceLookup(u, found).Wanting(want)
	c, err := Pick(ctx, NewPrompter(b.f, u), lk, ref)
	if err != nil {
		return Instance{}, err
	}
	return found[c.Key], nil
}

// refIsEnough says whether ref alone fills in the command under --explain, so
// the command makes no lookup and needs no credential check.
func (b *builder) refIsEnough(ref string) bool {
	if ref == "" {
		return false
	}
	_, ok := b.c.ExplainFind(ref)
	return ok
}

// complete offers the names of the instances for the first argument of cmd.
func (b *builder) complete(cmd *cobra.Command) {
	// Completion draws no screen. A zero UI has no rail and no terminal.
	u := &ui.UI{}
	b.instanceLookup(u, map[string]Instance{}).Arg(cmd)
}

// example writes the help example of a command. Each use is one line that
// starts with the path of the cloud.
func (b *builder) example(uses ...string) string {
	lines := make([]string, len(uses))
	for i, u := range uses {
		lines[i] = "  " + b.info.Path + " " + u
	}
	return strings.Join(lines, "\n")
}

// foundText words the done line of an instance lookup. The ID shows only when
// one instance matched.
func (b *builder) foundText(list []Instance, ref string) string {
	id := ""
	if len(list) == 1 {
		id = list[0].ID
	}
	return FoundText("instance", len(list), ref, id, b.c.Place())
}
