package gcp

import (
	"cmp"
	"context"
	"slices"
)

// Project is one entry for the completion of --project.
type Project struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ListProjects lists the projects that the login can see, sorted by ID. The
// sort keeps the order of the completion the same between two calls.
func (g *GCloud) ListProjects(ctx context.Context) ([]Project, error) {
	var raw []struct {
		ID   string `json:"projectId"`
		Name string `json:"name"`
	}
	if err := g.readJSON(ctx, &raw, "projects", "list"); err != nil {
		return nil, err
	}
	out := make([]Project, len(raw))
	for i, r := range raw {
		out[i] = Project{ID: r.ID, Name: r.Name}
	}
	slices.SortFunc(out, func(a, b Project) int { return cmp.Compare(a.ID, b.ID) })
	return out, nil
}

// Zone is one entry for the completion of --zone.
type Zone struct {
	Name   string `json:"name"`
	Region string `json:"region"`
	Status string `json:"status"`
}

// ListZones lists the zones that the project can use, sorted by name. Region
// holds the short name, not the URL.
func (g *GCloud) ListZones(ctx context.Context) ([]Zone, error) {
	var raw []struct {
		Name   string `json:"name"`
		Region string `json:"region"`
		Status string `json:"status"`
	}
	if err := g.readJSON(ctx, &raw, "compute", "zones", "list"); err != nil {
		return nil, err
	}
	out := make([]Zone, len(raw))
	for i, r := range raw {
		out[i] = Zone{Name: r.Name, Region: lastSegment(r.Region), Status: r.Status}
	}
	slices.SortFunc(out, func(a, b Zone) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}
