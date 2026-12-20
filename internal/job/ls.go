package job

import (
	"context"
	"time"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

func (b *builder) lsCmd() *cobra.Command {
	var state string
	t := b.text("ls", Text{Short: "List instances"})
	cmd := &cobra.Command{
		Use:     "ls",
		Short:   t.Short,
		Long:    t.Long,
		Example: t.Example,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return b.runLs(cmd.Context(), ListFilter{State: state, Opts: b.values(cmd, "ls")})
		},
	}
	cmd.Flags().StringVar(&state, "state", "", "only instances in this state, such as running or stopped")
	b.addFlags(cmd, "ls")
	MarkLists(cmd)
	return cmd
}

func (b *builder) runLs(ctx context.Context, filter ListFilter) error {
	if err := b.needTools(false); err != nil {
		return err
	}
	u := b.f.UI()
	b.begin(u, "ls", "")
	if b.f.G.Explain {
		steps, err := b.c.ExplainList(filter)
		if err != nil {
			return err
		}
		return app.Explain(u, steps...)
	}
	list := []Instance{}
	place := b.c.Place()
	err := b.call(ctx, u, "Listing instances", func(ctx context.Context, p *ui.Progress) error {
		got, err := b.c.List(ctx, filter)
		if err != nil {
			return err
		}
		list = append(list, got...)
		p.Result(FoundText("instance", len(list), "", "", place))
		return nil
	})
	if err != nil {
		return err
	}
	notes := []string{}
	if len(list) == 0 {
		notes = append(notes, "Run `"+b.listHint()+"` to see all")
	}
	return app.EndList(u, len(list), emptyText(filter, place), instanceTable(list, b.f.Now()), list, notes...)
}

// emptyText says that nothing matched, and names the area and the state filter.
func emptyText(f ListFilter, place string) string {
	text := "No instances"
	if f.State != "" {
		text = "No instance"
	}
	if place != "" {
		text += " in " + place
	}
	if f.State != "" {
		text += " has the state " + f.State
	}
	return text
}

func instanceTable(list []Instance, now time.Time) ui.Table {
	t := ui.Table{Header: []string{"NAME", "ID", "STATE", "TYPE", "PRIVATE IP", "PUBLIC IP", "ZONE", "AGE"}}
	for _, i := range list {
		t.Rows = append(t.Rows, []string{app.Dash(i.Name), i.ID, string(i.State), i.Type, app.Dash(i.PrivateIP), app.Dash(i.PublicIP), i.Zone, app.Age(i.Created, now)})
	}
	return t
}
