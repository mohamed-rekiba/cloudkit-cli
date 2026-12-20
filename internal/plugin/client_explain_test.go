package plugin

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/plugin/cloudv1"
)

// oldPlugin answers like a plugin built before the explain calls: gRPC says
// Unimplemented. Any other call panics, so a test sees a stray call.
type oldPlugin struct{ cloudv1.CloudClient }

func (oldPlugin) ExplainPower(context.Context, *cloudv1.ExplainPowerRequest, ...grpc.CallOption) (*cloudv1.ExplainResponse, error) {
	return nil, status.Error(codes.Unimplemented, "method ExplainPower not implemented")
}

func (oldPlugin) ExplainList(context.Context, *cloudv1.ExplainListRequest, ...grpc.CallOption) (*cloudv1.ExplainResponse, error) {
	return nil, status.Error(codes.Unimplemented, "method ExplainList not implemented")
}

func (oldPlugin) ExplainFind(context.Context, *cloudv1.ExplainFindRequest, ...grpc.CallOption) (*cloudv1.ExplainFindResponse, error) {
	return nil, status.Error(codes.Unimplemented, "method ExplainFind not implemented")
}

type stubCaller struct{ rpc cloudv1.CloudClient }

func (s stubCaller) do(ctx context.Context, fn func(context.Context, cloudv1.CloudClient) error) error {
	return fn(ctx, s.rpc)
}

func TestAnOldPluginCannotExplainAndSaysToUpdate(t *testing.T) {
	t.Parallel()
	c := &client{c: stubCaller{oldPlugin{}}, info: job.Info{Key: "old"}}

	if _, err := c.ExplainPower(job.Instance{ID: "i-1"}, job.ActionStop, false); err == nil || !strings.Contains(err.Error(), "the plugin old is too old to explain stop: update it") {
		t.Errorf("ExplainPower error = %v, want the update hint", err)
	}
	if _, err := c.ExplainList(job.ListFilter{}); err == nil || !strings.Contains(err.Error(), "too old to explain ls") {
		t.Errorf("ExplainList error = %v, want the update hint", err)
	}
	// ExplainFind only saves a lookup, so an old plugin falls back to the lookup.
	if inst, ok := c.ExplainFind("i-1"); ok || inst.ID != "" {
		t.Errorf("ExplainFind = %+v, %v; want no answer", inst, ok)
	}
}
