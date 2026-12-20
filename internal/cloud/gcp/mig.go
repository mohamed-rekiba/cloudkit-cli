package gcp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

// GroupType tells whether a managed instance group spans a region or sits in
// one zone. gcloud needs a different flag for each. The values are the words
// that `ck gcp mig` prints and writes as JSON.
type GroupType string

// String returns the word of the type, so a caller needs no cast.
func (t GroupType) String() string { return string(t) }

// The two kinds of group that GCP has.
const (
	Regional GroupType = "regional"
	Zonal    GroupType = "zonal"
)

// Group is one row of `ck gcp mig ls`, and the JSON of `-o json`.
type Group struct {
	Name       string    `json:"name"`
	Scope      GroupType `json:"scope"`    // The JSON key stays "scope".
	Location   string    `json:"location"` // The name of a region or of a zone, whichever Scope says.
	TargetSize int       `json:"target_size"`
	// SizeUnknown marks a Group that a command built from --region or --zone
	// without a gcloud call. TargetSize is then a placeholder, and the JSON
	// leaves this field out.
	SizeUnknown bool   `json:"-"`
	Template    string `json:"template"`
	BaseName    string `json:"base_instance_name"`
	Stable      bool   `json:"stable"`
}

// Label is the text of the group in a pick list. The place helps the user
// tell two groups of the same name apart.
func (g Group) Label() string {
	return fmt.Sprintf("%s (%s %s)", g.Name, g.Scope, g.Location)
}

// flags gives the flag that gcloud needs to find the group: a regional group
// needs --region and a zonal one needs --zone.
func (g Group) flags() []string {
	if g.Scope == Regional {
		return []string{"--region", g.Location}
	}
	return []string{"--zone", g.Location}
}

// rawGroup holds the fields of the gcloud JSON that Cloud Kit uses.
type rawGroup struct {
	Name             string `json:"name"`
	Region           string `json:"region"`
	Zone             string `json:"zone"`
	TargetSize       int    `json:"targetSize"`
	InstanceTemplate string `json:"instanceTemplate"`
	BaseName         string `json:"baseInstanceName"`
	Status           struct {
		IsStable bool `json:"isStable"`
	} `json:"status"`
}

// group converts the gcloud JSON to a Group. gcloud sets region on a regional
// group and zone on a zonal one, never both, so the region tells the kinds
// apart.
func (r rawGroup) group() Group {
	g := Group{
		Name:       r.Name,
		TargetSize: r.TargetSize,
		Template:   lastSegment(r.InstanceTemplate),
		BaseName:   r.BaseName,
		Stable:     r.Status.IsStable,
	}
	if r.Region != "" {
		g.Scope, g.Location = Regional, lastSegment(r.Region)
	} else {
		g.Scope, g.Location = Zonal, lastSegment(r.Zone)
	}
	return g
}

// sortGroups sorts by name, then by location. gcloud does not promise an
// order, and two places can hold a group of the same name.
func sortGroups(list []Group) {
	slices.SortFunc(list, func(a, b Group) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Location, b.Location))
	})
}

// ListGroups lists the groups of the project, or of one region or one zone.
// gcloud cannot filter by both at once, so it fails before the call when the
// caller sets both.
func (g *GCloud) ListGroups(ctx context.Context, region, zone string) ([]Group, error) {
	args, err := listGroupsArgs(region, zone)
	if err != nil {
		return nil, err
	}
	var raw []rawGroup
	if err := g.readJSON(ctx, &raw, args...); err != nil {
		return nil, err
	}
	out := make([]Group, len(raw))
	for i, r := range raw {
		out[i] = r.group()
	}
	sortGroups(out)
	return out, nil
}

// listGroupsArgs are the words of the list call of ListGroups, before
// --format and --project.
func listGroupsArgs(region, zone string) ([]string, error) {
	args := []string{"compute", "instance-groups", "managed", "list"}
	switch {
	case region != "" && zone != "":
		return nil, errors.New("--region and --zone exclude each other. Use one of them")
	case region != "":
		args = append(args, "--regions", region)
	case zone != "":
		args = append(args, "--zones", zone)
	}
	return args, nil
}

// ListGroupsCmd is the call that ListGroups makes.
func (g *GCloud) ListGroupsCmd(region, zone string) (run.Cmd, error) {
	args, err := listGroupsArgs(region, zone)
	if err != nil {
		return run.Cmd{}, err
	}
	return g.cmd(append(args, "--format=json")...), nil
}

// FindGroups looks for a group by name in every region and zone. It can return
// more than one group, and the caller decides what to do then.
func (g *GCloud) FindGroups(ctx context.Context, name string) ([]Group, error) {
	if !resourceName.MatchString(name) {
		return nil, fmt.Errorf("%q is not a group name", name)
	}
	var raw []rawGroup
	if err := g.readJSON(ctx, &raw, "compute", "instance-groups", "managed", "list", "--filter", "name="+name); err != nil {
		return nil, err
	}
	out := make([]Group, len(raw))
	for i, r := range raw {
		out[i] = r.group()
	}
	sortGroups(out)
	return out, nil
}

// Describe returns the group, and the full JSON that gcloud printed for it, so
// `-o json` can show fields that Group does not hold.
func (g *GCloud) Describe(ctx context.Context, grp Group) (Group, json.RawMessage, error) {
	var full json.RawMessage
	if err := g.readJSON(ctx, &full, describeArgs(grp)...); err != nil {
		return Group{}, nil, err
	}
	var raw rawGroup
	if err := json.Unmarshal(full, &raw); err != nil {
		return Group{}, nil, fmt.Errorf("read the JSON of group %s: %w", grp.Name, err)
	}
	return raw.group(), full, nil
}

func describeArgs(grp Group) []string {
	return append([]string{"compute", "instance-groups", "managed", "describe", grp.Name}, grp.flags()...)
}

// DescribeCmd is the call that Describe makes.
func (g *GCloud) DescribeCmd(grp Group) run.Cmd {
	return g.cmd(append(describeArgs(grp), "--format=json")...)
}

// RollingActionCmd is the gcloud call of a rolling replace or restart of the
// group. gcloud changes the instances in batches. The call returns before the
// group settles: use WaitStable to wait.
func (g *GCloud) RollingActionCmd(action string, grp Group) run.Cmd {
	return g.cmd(append([]string{"compute", "instance-groups", "managed", "rolling-action", action, grp.Name}, grp.flags()...)...)
}

// WaitStableCmd is the gcloud call that blocks until every instance of the
// group is up to date and healthy.
func (g *GCloud) WaitStableCmd(grp Group) run.Cmd {
	return g.cmd(append([]string{"compute", "instance-groups", "managed", "wait-until", grp.Name, "--stable"}, grp.flags()...)...)
}

// WaitStable runs the call of WaitStableCmd. It writes the output of gcloud to
// out.
func (g *GCloud) WaitStable(ctx context.Context, out io.Writer, grp Group) error {
	return g.runCmd(ctx, out, g.WaitStableCmd(grp))
}

// Apply runs c, a call that changes something, such as the call of
// RollingActionCmd or ResizeCmd. It writes the output of gcloud to out.
func (g *GCloud) Apply(ctx context.Context, out io.Writer, c run.Cmd) error {
	return g.runCmd(ctx, out, c)
}
