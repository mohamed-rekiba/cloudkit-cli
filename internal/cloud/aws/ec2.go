package aws

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

// Instance is one EC2 instance in the form that `ck aws ec2 ls` prints. The
// json tags are the keys of `-o json`.
type Instance struct {
	Name       string            `json:"name"`
	ID         string            `json:"id"`
	State      string            `json:"state"`
	Type       string            `json:"type"`
	PrivateIP  string            `json:"private_ip"`
	PublicIP   string            `json:"public_ip"`
	Zone       string            `json:"zone"`
	LaunchTime time.Time         `json:"launch_time"`
	Tags       map[string]string `json:"-"`
}

// Label is the text of an instance in a pick list. Without a Name tag, the ID
// stands in for the name.
func (i Instance) Label() string {
	if i.Name == "" {
		return i.ID + " (" + i.State + ")"
	}
	return i.Name + " (" + i.ID + ", " + i.State + ")"
}

// IsInstanceID tells an ID such as i-0123456789abcdef0 (or mi-... for a
// managed node) from a Name tag. A command uses it to pick the lookup.
func IsInstanceID(s string) bool { return instanceID.MatchString(s) }

// InstanceFilter narrows `ck aws ec2 ls`. EC2 applies it, so a large account
// sends fewer pages.
type InstanceFilter struct {
	State string            // running, stopped, and so on
	Name  string            // a Name tag pattern, where * matches any text
	Tags  map[string]string // tag key to value
}

// stateName is the form of an instance state, such as shutting-down. Checking
// it gives a clear error before EC2 gets a made-up state.
var stateName = regexp.MustCompile(`^[a-z-]+$`)

// ListInstances returns the instances that match f. The order is stable:
// by name, then by ID.
func ListInstances(ctx context.Context, c EC2, f InstanceFilter) ([]Instance, error) {
	var filters []ec2types.Filter
	if f.State != "" {
		if !stateName.MatchString(f.State) {
			return nil, fmt.Errorf("--state %q is not an instance state, such as running or stopped", f.State)
		}
		filters = append(filters, ec2types.Filter{Name: sdk.String("instance-state-name"), Values: []string{f.State}})
	}
	if f.Name != "" {
		filters = append(filters, ec2types.Filter{Name: sdk.String("tag:Name"), Values: []string{f.Name}})
	}
	for k, v := range f.Tags {
		filters = append(filters, ec2types.Filter{Name: sdk.String("tag:" + k), Values: []string{v}})
	}
	return describe(ctx, c, &ec2.DescribeInstancesInput{Filters: filters})
}

// FindInstances looks up ref as an instance ID or as a Name tag. A name can
// match more than one instance, so the caller must handle a list. Terminated
// instances stay visible for a while (about an hour), and they are left out so that
// they do not hide the live one.
func FindInstances(ctx context.Context, c EC2, ref string) ([]Instance, error) {
	if IsInstanceID(ref) {
		return describe(ctx, c, &ec2.DescribeInstancesInput{InstanceIds: []string{ref}})
	}
	return describe(ctx, c, &ec2.DescribeInstancesInput{Filters: []ec2types.Filter{
		{Name: sdk.String("tag:Name"), Values: []string{ref}},
		{Name: sdk.String("instance-state-name"), Values: []string{"pending", "running", "stopping", "stopped"}},
	}})
}

// describe reads every page of DescribeInstances, because one call returns
// only part of a large account. It sorts the result, since EC2 gives no
// order.
func describe(ctx context.Context, c EC2, in *ec2.DescribeInstancesInput) ([]Instance, error) {
	var out []Instance
	p := ec2.NewDescribeInstancesPaginator(c, in)
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("describe the instances: %w", err)
		}
		for _, r := range page.Reservations {
			for _, i := range r.Instances {
				out = append(out, toInstance(i))
			}
		}
	}
	slices.SortFunc(out, func(a, b Instance) int {
		if c := strings.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

// toInstance maps the SDK type to Instance. State and Placement are
// pointers that can be nil, so it checks them.
func toInstance(i ec2types.Instance) Instance {
	inst := Instance{
		ID:         sdk.ToString(i.InstanceId),
		Type:       string(i.InstanceType),
		PrivateIP:  sdk.ToString(i.PrivateIpAddress),
		PublicIP:   sdk.ToString(i.PublicIpAddress),
		LaunchTime: sdk.ToTime(i.LaunchTime),
	}
	if i.State != nil {
		inst.State = string(i.State.Name)
	}
	if i.Placement != nil {
		inst.Zone = sdk.ToString(i.Placement.AvailabilityZone)
	}
	inst.Tags = map[string]string{}
	for _, t := range i.Tags {
		inst.Tags[sdk.ToString(t.Key)] = sdk.ToString(t.Value)
		if sdk.ToString(t.Key) == "Name" {
			inst.Name = sdk.ToString(t.Value)
		}
	}
	return inst
}

// StateChange reports a start or a stop. Without wait, Current is the state
// right after the call, which is "pending" or "stopping". With wait, it is
// the state that the wait reached.
type StateChange struct {
	ID       string `json:"id"`
	Previous string `json:"previous_state"`
	Current  string `json:"current_state"`
}

// waitLimit caps --wait, so a stuck instance does not hold the command
// forever.
const waitLimit = 15 * time.Minute

// StartInstance starts the instance. With wait, it returns when the instance
// runs.
func StartInstance(ctx context.Context, c EC2, id string, wait bool) (StateChange, error) {
	return changeInstance(ctx, c, id, wait, true)
}

// StopInstance stops the instance. With wait, it returns when the instance
// has stopped.
func StopInstance(ctx context.Context, c EC2, id string, wait bool) (StateChange, error) {
	return changeInstance(ctx, c, id, wait, false)
}

// changeInstance holds the code that start and stop share. They differ in
// the call, the verb of the error, and the state to wait for.
func changeInstance(ctx context.Context, c EC2, id string, wait, start bool) (StateChange, error) {
	ids := []string{id}
	var changes []ec2types.InstanceStateChange
	var err error
	// till finishes the sentence "wait for X to ..." in the wait error.
	verb, state, till := "stop", "stopped", "stop"
	if start {
		verb, state, till = "start", "running", "run"
		var out *ec2.StartInstancesOutput
		if out, err = c.StartInstances(ctx, &ec2.StartInstancesInput{InstanceIds: ids}); err == nil {
			changes = out.StartingInstances
		}
	} else {
		var out *ec2.StopInstancesOutput
		if out, err = c.StopInstances(ctx, &ec2.StopInstancesInput{InstanceIds: ids}); err == nil {
			changes = out.StoppingInstances
		}
	}
	if err != nil {
		return StateChange{}, fmt.Errorf("%s %s: %w", verb, id, err)
	}
	change := stateChange(id, changes)
	if !wait {
		return change, nil
	}
	in := &ec2.DescribeInstancesInput{InstanceIds: ids}
	if start {
		err = ec2.NewInstanceRunningWaiter(c).Wait(ctx, in, waitLimit)
	} else {
		err = ec2.NewInstanceStoppedWaiter(c).Wait(ctx, in, waitLimit)
	}
	if err != nil {
		return change, fmt.Errorf("wait for %s to %s: %w", id, till, err)
	}
	change.Current = state
	return change, nil
}

// RebootInstance asks the OS to restart. The instance keeps its host and
// its addresses. With wait, it returns when the status checks pass, which is
// when the OS answers again.
func RebootInstance(ctx context.Context, c EC2, id string, wait bool) error {
	if _, err := c.RebootInstances(ctx, &ec2.RebootInstancesInput{InstanceIds: []string{id}}); err != nil {
		return fmt.Errorf("reboot %s: %w", id, err)
	}
	if wait {
		w := ec2.NewInstanceStatusOkWaiter(c)
		if err := w.Wait(ctx, &ec2.DescribeInstanceStatusInput{InstanceIds: []string{id}}, waitLimit); err != nil {
			return fmt.Errorf("wait for the status checks of %s: %w", id, err)
		}
	}
	return nil
}

// stateChange maps the answer of a start or a stop. The call has one ID, so
// the loop sees one change at most.
func stateChange(id string, changes []ec2types.InstanceStateChange) StateChange {
	sc := StateChange{ID: id}
	for _, c := range changes {
		if c.PreviousState != nil {
			sc.Previous = string(c.PreviousState.Name)
		}
		if c.CurrentState != nil {
			sc.Current = string(c.CurrentState.Name)
		}
	}
	return sc
}
