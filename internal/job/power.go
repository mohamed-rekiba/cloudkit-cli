package job

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// powerWords holds the words of the progress, done, and prompt lines of each action.
var powerWords = map[Action]struct{ Doing, Done, Ask string }{
	ActionStart:   {"Starting", "Started", "start"},
	ActionStop:    {"Stopping", "Stopped", "stop"},
	ActionRestart: {"Restarting", "Restarted", "restart"},
}

func (b *builder) powerCmd(a Action) *cobra.Command {
	var wait bool
	verb := string(a)
	def := map[Action]Text{
		ActionStart:   {Short: "Start an instance", Wait: "wait until the instance runs"},
		ActionStop:    {Short: "Stop an instance", Wait: "wait until the instance stops"},
		ActionRestart: {Short: "Restart an instance", Wait: "wait until the instance is back"},
	}[a]
	def.Long = def.Short + "."
	def.Example = fmt.Sprintf("  # Name the instance\n  %s %s my-instance\n  # Pick it from a list, and wait\n  %s %s --wait", b.info.Path, verb, b.info.Path, verb)
	t := b.text(verb, def)
	cmd := &cobra.Command{
		Use:     verb + " [instance]",
		Short:   t.Short,
		Long:    t.Long + app.InstanceArgHelp(a == ActionStart, b.listHint()),
		Example: t.Example,
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return b.runPower(cmd.Context(), a, app.FirstArg(args), wait)
		},
	}
	cmd.Flags().BoolVar(&wait, "wait", false, t.Wait)
	b.complete(cmd)
	if a != ActionStart {
		MarkWrites(cmd)
	}
	return cmd
}

func (b *builder) runPower(ctx context.Context, a Action, ref string, wait bool) error {
	u := b.f.UI()
	lk := b.instanceLookup(u, map[string]Instance{})
	if err := Need(NewPrompter(b.f, u), lk, ref); err != nil {
		return err
	}
	if err := b.needTools(false); err != nil {
		return err
	}
	b.begin(u, string(a), ref)
	want := StateRunning
	if a == ActionStart {
		want = StateStopped
	}
	inst, err := b.pick(ctx, u, ref, want)
	if err != nil {
		return err
	}
	if b.f.G.Explain {
		// Nothing changes, so there is no question to ask.
		return b.explainPower(u, inst, a, wait)
	}
	w := powerWords[a]
	name := app.FirstOf(inst.Name, inst.ID)
	if a != ActionStart {
		question := fmt.Sprintf("%s %s?", strings.ToUpper(w.Ask[:1])+w.Ask[1:], inst.Label())
		if err := u.Confirm(ctx, question, b.f.G.Yes); err != nil {
			return err
		}
	}
	// A call with --wait can last minutes, so only Ctrl+C stops it. Any other
	// call stops at --timeout.
	callCtx := ctx
	if !b.c.Waits(a, wait) {
		var cancel context.CancelFunc
		callCtx, cancel = b.f.Short(ctx)
		defer cancel()
	}
	var change Change
	err = u.Wait(callCtx, w.Doing+" "+name, func(ctx context.Context, p *ui.Progress) error {
		var err error
		if change, err = b.c.Power(ctx, inst, a, wait); err != nil {
			return err
		}
		p.Result(b.doneText(a, name, change, b.c.Waits(a, wait)))
		return nil
	})
	if err != nil {
		return b.f.TimedOut(err)
	}
	if change.Note != "" {
		u.Info("%s", change.Note)
	}
	end(u, ui.MarkNone, "", "")
	return u.Print(changeTable(change), orderedFields(change.Fields))
}

// explainPower shows what a power command would do, in the steps of the
// cloud, and changes nothing.
func (b *builder) explainPower(u *ui.UI, inst Instance, a Action, wait bool) error {
	steps, err := b.c.ExplainPower(inst, a, wait)
	if err != nil {
		return err
	}
	return app.Explain(u, steps...)
}

// doneText is the done line of a power command. Without a wait, the line says
// only that the cloud got the request, because the state may not have changed yet.
func (b *builder) doneText(a Action, name string, c Change, waited bool) string {
	w := powerWords[a]
	text := w.Done + " " + name
	if !waited {
		text = "Asked " + b.info.Badge + " to " + w.Ask + " " + name
	}
	if c.Previous != "" && c.Current != "" {
		text += "  " + string(c.Previous) + " → " + string(c.Current)
	}
	return text
}

func changeTable(c Change) ui.Table {
	var t ui.Table
	row := make([]string, 0, len(c.Fields))
	for _, f := range c.Fields {
		t.Header = append(t.Header, f.Header)
		row = append(row, fmt.Sprint(f.Value))
	}
	t.Rows = [][]string{row}
	return t
}

// orderedFields encodes as one JSON object whose keys keep the order of the
// slice. A Go map would sort the keys, and the output would not match the
// table.
type orderedFields []ChangeField

func (o orderedFields) MarshalJSON() ([]byte, error) {
	var b strings.Builder
	b.WriteByte('{')
	for i, f := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		k, err := json.Marshal(f.Key)
		if err != nil {
			return nil, err
		}
		v, err := json.Marshal(f.Value)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return []byte(b.String()), nil
}
