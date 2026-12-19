package gcp

import (
	"context"
)

// GroupInstance is one row of `ck gcp mig instances`: an instance of a group
// with its status, health, and template.
type GroupInstance struct {
	Name     string `json:"name"`
	Status   string `json:"status"`   // RUNNING, STOPPED, and so on. Empty while the group has not made the VM.
	Health   string `json:"health"`   // HEALTHY, UNHEALTHY, and so on. Empty when the group has no health check.
	Action   string `json:"action"`   // What the group does to the instance now: NONE, CREATING, DELETING, and so on.
	Template string `json:"template"` // The name of the template that made the instance.
}

// rawGroupInstance holds the fields of the gcloud JSON that Cloud Kit uses.
type rawGroupInstance struct {
	Instance       string `json:"instance"`
	InstanceStatus string `json:"instanceStatus"`
	CurrentAction  string `json:"currentAction"`
	Health         []struct {
		State string `json:"detailedHealthState"`
	} `json:"instanceHealth"`
	Version struct {
		Template string `json:"instanceTemplate"`
	} `json:"version"`
}

// GroupInstances lists the instances of a group. It keeps the order of
// gcloud, so the rows do not jump between two calls.
func (g *GCloud) GroupInstances(ctx context.Context, grp Group) ([]GroupInstance, error) {
	args := append([]string{"compute", "instance-groups", "managed", "list-instances", grp.Name}, grp.flags()...)
	var raw []rawGroupInstance
	if err := g.readJSON(ctx, &raw, args...); err != nil {
		return nil, err
	}
	out := make([]GroupInstance, len(raw))
	for i, r := range raw {
		out[i] = GroupInstance{
			Name:     lastSegment(r.Instance),
			Status:   r.InstanceStatus,
			Action:   r.CurrentAction,
			Template: lastSegment(r.Version.Template),
		}
		// gcloud gives one health state for each health check. Cloud Kit shows
		// the first one only.
		if len(r.Health) > 0 {
			out[i].Health = r.Health[0].State
		}
	}
	return out, nil
}
