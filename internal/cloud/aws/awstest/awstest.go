// Package awstest gives tests small fakes of the AWS SDK clients. They run in
// memory, so no test needs an account or a network.
package awstest

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/sts"
)

// STS is a client with a working login. Every call succeeds for one fixed
// account.
type STS struct{}

// GetCallerIdentity returns the fixed account and a user ARN.
func (STS) GetCallerIdentity(context.Context, *sts.GetCallerIdentityInput, ...func(*sts.Options)) (*sts.GetCallerIdentityOutput, error) {
	return &sts.GetCallerIdentityOutput{Account: sdk.String("111111111111"), Arn: sdk.String("arn:aws:iam::111111111111:user/me")}, nil
}

// EC2 is an in-memory EC2 client. It filters the way that Cloud Kit asks, and
// it records each change, so a test can check what the code did.
type EC2 struct {
	mu sync.Mutex
	// Instances is the fleet. nil gives one running instance, so a simple test
	// needs no setup.
	Instances []ec2types.Instance
	// Changes holds one entry for each start, stop, and reboot: "op id", or
	// "op id,id" when the call has more than one ID.
	Changes []string
}

// Instance builds an instance with fixed addresses, type, and zone, so a test
// states only the three values that it cares about. An empty name leaves out
// the Name tag.
func Instance(name, id, state string) ec2types.Instance {
	i := ec2types.Instance{
		InstanceId:       sdk.String(id),
		State:            &ec2types.InstanceState{Name: ec2types.InstanceStateName(state)},
		InstanceType:     ec2types.InstanceTypeT3Micro,
		PrivateIpAddress: sdk.String("10.0.0.5"),
		PublicIpAddress:  sdk.String("203.0.113.7"),
		Placement:        &ec2types.Placement{AvailabilityZone: sdk.String("us-east-1a")},
		LaunchTime:       sdk.Time(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)),
	}
	if name != "" {
		i.Tags = []ec2types.Tag{{Key: sdk.String("Name"), Value: sdk.String(name)}}
	}
	return i
}

// DescribeInstances applies the IDs and filters of the call. Only the filters
// instance-state-name and tag:<key> exist. A filter with another name matches
// nothing, so a test fails loud when the code sends a filter the fake does not
// know.
func (f *EC2) DescribeInstances(_ context.Context, in *ec2.DescribeInstancesInput, _ ...func(*ec2.Options)) (*ec2.DescribeInstancesOutput, error) {
	if f.Instances == nil {
		return &ec2.DescribeInstancesOutput{Reservations: []ec2types.Reservation{{Instances: []ec2types.Instance{Instance("tunnel", "i-0123456789abcdef0", "running")}}}}, nil
	}
	var out []ec2types.Instance
	for _, i := range f.Instances {
		if matches(i, in) {
			out = append(out, i)
		}
	}
	return &ec2.DescribeInstancesOutput{Reservations: []ec2types.Reservation{{Instances: out}}}, nil
}

// matches tells whether one instance passes the call. The filters combine
// with AND, as they do in EC2.
func matches(i ec2types.Instance, in *ec2.DescribeInstancesInput) bool {
	if len(in.InstanceIds) > 0 && !slices.Contains(in.InstanceIds, sdk.ToString(i.InstanceId)) {
		return false
	}
	for _, flt := range in.Filters {
		name := sdk.ToString(flt.Name)
		var got string
		switch {
		case name == "instance-state-name":
			got = string(i.State.Name)
		case strings.HasPrefix(name, "tag:"):
			for _, t := range i.Tags {
				if sdk.ToString(t.Key) == strings.TrimPrefix(name, "tag:") {
					got = sdk.ToString(t.Value)
				}
			}
		}
		if !slices.Contains(flt.Values, got) {
			return false
		}
	}
	return true
}

// DescribeInstanceStatus reports a passed status check, so a wait for the
// check ends at once.
func (f *EC2) DescribeInstanceStatus(context.Context, *ec2.DescribeInstanceStatusInput, ...func(*ec2.Options)) (*ec2.DescribeInstanceStatusOutput, error) {
	ok := ec2types.InstanceStatusSummary{Status: ec2types.SummaryStatusOk}
	return &ec2.DescribeInstanceStatusOutput{InstanceStatuses: []ec2types.InstanceStatus{{InstanceStatus: &ok, SystemStatus: &ok}}}, nil
}

// record adds an entry to Changes. The lock is for a test that runs calls in
// parallel.
func (f *EC2) record(op string, ids []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Changes = append(f.Changes, op+" "+strings.Join(ids, ","))
}

// StartInstances records the call and reports stopped to pending.
func (f *EC2) StartInstances(_ context.Context, in *ec2.StartInstancesInput, _ ...func(*ec2.Options)) (*ec2.StartInstancesOutput, error) {
	f.record("start", in.InstanceIds)
	return &ec2.StartInstancesOutput{StartingInstances: change("stopped", "pending")}, nil
}

// StopInstances records the call and reports running to stopping.
func (f *EC2) StopInstances(_ context.Context, in *ec2.StopInstancesInput, _ ...func(*ec2.Options)) (*ec2.StopInstancesOutput, error) {
	f.record("stop", in.InstanceIds)
	return &ec2.StopInstancesOutput{StoppingInstances: change("running", "stopping")}, nil
}

// change builds the one-item answer of a start or a stop.
func change(from, to ec2types.InstanceStateName) []ec2types.InstanceStateChange {
	return []ec2types.InstanceStateChange{{
		PreviousState: &ec2types.InstanceState{Name: from}, CurrentState: &ec2types.InstanceState{Name: to},
	}}
}

// RebootInstances records the call. A reboot has no state change to report.
func (f *EC2) RebootInstances(_ context.Context, in *ec2.RebootInstancesInput, _ ...func(*ec2.Options)) (*ec2.RebootInstancesOutput, error) {
	f.record("reboot", in.InstanceIds)
	return &ec2.RebootInstancesOutput{}, nil
}

// ExpiredSTS is a client with a dead login.
type ExpiredSTS struct{}

// GetCallerIdentity fails with the message that AWS gives for an expired
// token.
func (ExpiredSTS) GetCallerIdentity(context.Context, *sts.GetCallerIdentityInput, ...func(*sts.Options)) (*sts.GetCallerIdentityOutput, error) {
	return nil, errors.New("the security token is expired")
}
