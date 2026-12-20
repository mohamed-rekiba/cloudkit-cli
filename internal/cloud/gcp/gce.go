package gcp

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

// Instance is one row of `ck gcp gce ls`, and the JSON of `-o json`.
type Instance struct {
	Name      string            `json:"name"`
	ID        string            `json:"id"`
	State     string            `json:"state"`
	Type      string            `json:"type"`
	PrivateIP string            `json:"private_ip"`
	PublicIP  string            `json:"public_ip"`
	Zone      string            `json:"zone"`
	Labels    map[string]string `json:"labels"`
	Created   time.Time         `json:"created"`
}

// Label is the text of the instance in a pick list. The zone and the state
// help the user tell two instances of the same name apart.
func (i Instance) Label() string {
	return fmt.Sprintf("%s (%s, %s)", i.Name, i.Zone, i.State)
}

// rawInstance holds the fields of the gcloud JSON that Cloud Kit uses.
type rawInstance struct {
	Name              string            `json:"name"`
	ID                string            `json:"id"`
	Status            string            `json:"status"`
	MachineType       string            `json:"machineType"`
	Zone              string            `json:"zone"`
	CreationTimestamp time.Time         `json:"creationTimestamp"`
	Labels            map[string]string `json:"labels"`
	NetworkInterfaces []struct {
		NetworkIP     string `json:"networkIP"`
		AccessConfigs []struct {
			NatIP string `json:"natIP"`
		} `json:"accessConfigs"`
	} `json:"networkInterfaces"`
}

// instance converts the gcloud JSON to an Instance. The addresses come from
// the first network interface, and the public one from its first access
// config. Cloud Kit ignores other interfaces.
func (r rawInstance) instance() Instance {
	i := Instance{
		Name:    r.Name,
		ID:      r.ID,
		State:   state(r.Status),
		Type:    lastSegment(r.MachineType),
		Zone:    lastSegment(r.Zone),
		Labels:  r.Labels,
		Created: r.CreationTimestamp,
	}
	if len(r.NetworkInterfaces) > 0 {
		nic := r.NetworkInterfaces[0]
		i.PrivateIP = nic.NetworkIP
		if len(nic.AccessConfigs) > 0 {
			i.PublicIP = nic.AccessConfigs[0].NatIP
		}
	}
	return i
}

// state lower-cases a status and renames TERMINATED to stopped. Compute Engine
// uses TERMINATED for an instance that can start again, and Cloud Kit shows
// the same word as `ck aws ec2 ls`.
func state(status string) string {
	s := strings.ToLower(status)
	if s == "terminated" {
		return "stopped"
	}
	return s
}

// states are the values that --state accepts.
var states = []string{"provisioning", "staging", "running", "stopping", "stopped", "suspending", "suspended", "repairing"}

// InstanceFilter holds the flags of `ck gcp gce ls`. Cloud Kit applies all
// of them except Zone after gcloud answers, so --name takes a Go regular
// expression, not the filter syntax of gcloud.
type InstanceFilter struct {
	Zone   string            // Passed to gcloud as --zones. The only part gcloud filters.
	State  string            // An instance state, such as running or stopped.
	Name   string            // A Go regular expression. It matches any part of the name.
	Labels map[string]string // Each pair must be on the instance, with the same value.
}

// listArgs are the words of the list call, before --format and --project.
func listArgs(zone string) []string {
	args := []string{"compute", "instances", "list"}
	if zone != "" {
		args = append(args, "--zones", zone)
	}
	return args
}

// ListCmd is the call that ListInstances makes for zone. ListInstances keeps
// the state and the name filters on this side.
func (g *GCloud) ListCmd(zone string) run.Cmd {
	return g.cmd(append(listArgs(zone), "--format=json")...)
}

// ListInstances returns the instances that match f. It checks the state and
// the regular expression before the call, so a bad flag fails with no gcloud
// call. The result has a fixed order, by name and then by zone.
func (g *GCloud) ListInstances(ctx context.Context, f InstanceFilter) ([]Instance, error) {
	state := strings.ToLower(f.State)
	if state == "terminated" {
		state = "stopped"
	}
	if state != "" && !slices.Contains(states, state) {
		return nil, fmt.Errorf("--state %q is not an instance state. Use one of: %s", f.State, strings.Join(states, ", "))
	}
	var name *regexp.Regexp
	if f.Name != "" {
		var err error
		if name, err = regexp.Compile(f.Name); err != nil {
			return nil, fmt.Errorf("--name %q is not a regular expression: %w", f.Name, err)
		}
	}
	var raw []rawInstance
	if err := g.readJSON(ctx, &raw, listArgs(f.Zone)...); err != nil {
		return nil, err
	}
	var out []Instance
	for _, r := range raw {
		i := r.instance()
		if state != "" && i.State != state || name != nil && !name.MatchString(i.Name) || !hasLabels(i, f.Labels) {
			continue
		}
		out = append(out, i)
	}
	sortInstances(out)
	return out, nil
}

// hasLabels is true when each wanted label is on the instance with the same
// value. A missing label and a label with another value both fail. An empty
// want matches every instance.
func hasLabels(i Instance, want map[string]string) bool {
	for k, v := range want {
		if got, ok := i.Labels[k]; !ok || got != v {
			return false
		}
	}
	return true
}

// sortInstances sorts by name, then by zone. gcloud does not promise an order,
// and a stable one keeps the output and the tests the same.
func sortInstances(list []Instance) {
	slices.SortFunc(list, func(a, b Instance) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Zone, b.Zone))
	})
}

// resourceName is the shape that GCP allows for the name of an instance or a
// group. A name that matches holds no quote or operator, so it is safe to put
// in a gcloud --filter.
var resourceName = regexp.MustCompile(`^[a-z]([-a-z0-9]*[a-z0-9])?$`)

// instanceID is the shape of a numeric instance ID. Like resourceName, it
// keeps text of the user out of a gcloud --filter.
var instanceID = regexp.MustCompile(`^[0-9]+$`)

// FindInstances looks for ref, a name or a numeric ID, in every zone. It can
// return more than one instance, because two zones can reuse a name. The
// caller decides what to do then.
func (g *GCloud) FindInstances(ctx context.Context, ref string) ([]Instance, error) {
	var filter string
	switch {
	case resourceName.MatchString(ref):
		filter = "name=" + ref
	case instanceID.MatchString(ref):
		filter = "id=" + ref
	default:
		return nil, fmt.Errorf("%q is not an instance name or ID", ref)
	}
	var raw []rawInstance
	if err := g.readJSON(ctx, &raw, "compute", "instances", "list", "--filter", filter); err != nil {
		return nil, err
	}
	out := make([]Instance, len(raw))
	for i, r := range raw {
		out[i] = r.instance()
	}
	sortInstances(out)
	return out, nil
}

// SSHArgs builds the gcloud call of `ck gcp gce ssh`. An empty command opens
// a shell. With iap, the call goes through the IAP tunnel, so the instance
// needs no public address.
func (g *GCloud) SSHArgs(instance, zone string, iap bool, command string) []string {
	args := []string{"compute", "ssh", instance, "--zone", zone}
	if iap {
		args = append(args, "--tunnel-through-iap")
	}
	if command != "" {
		args = append(args, "--command", command)
	}
	return g.args(args...)
}
