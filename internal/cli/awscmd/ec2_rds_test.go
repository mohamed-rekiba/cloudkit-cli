package awscmd

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	rdstypes "github.com/aws/aws-sdk-go-v2/service/rds/types"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

// fakeRDS holds DB instances and DB clusters by identifier. An unknown
// identifier gives a not-found fault, as the RDS API does.
type fakeRDS struct {
	mu        sync.Mutex
	instances map[string]rdstypes.DBInstance
	clusters  map[string]rdstypes.DBCluster
	err       error // every call fails with this error
	calls     []string
}

func (f *fakeRDS) DescribeDBInstances(ctx context.Context, in *rds.DescribeDBInstancesInput, _ ...func(*rds.Options)) (*rds.DescribeDBInstancesOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "instance "+sdk.ToString(in.DBInstanceIdentifier))
	if f.err != nil {
		return nil, f.err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if in.DBInstanceIdentifier == nil {
		// No identifier lists them all, in the order of the names.
		var out rds.DescribeDBInstancesOutput
		for _, name := range slices.Sorted(maps.Keys(f.instances)) {
			i := f.instances[name]
			i.DBInstanceIdentifier = sdk.String(name)
			out.DBInstances = append(out.DBInstances, i)
		}
		return &out, nil
	}
	i, ok := f.instances[sdk.ToString(in.DBInstanceIdentifier)]
	if !ok {
		return nil, &rdstypes.DBInstanceNotFoundFault{Message: sdk.String("not found")}
	}
	return &rds.DescribeDBInstancesOutput{DBInstances: []rdstypes.DBInstance{i}}, nil
}

func (f *fakeRDS) DescribeDBClusters(_ context.Context, in *rds.DescribeDBClustersInput, _ ...func(*rds.Options)) (*rds.DescribeDBClustersOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "cluster "+sdk.ToString(in.DBClusterIdentifier))
	if f.err != nil {
		return nil, f.err
	}
	if in.DBClusterIdentifier == nil {
		var out rds.DescribeDBClustersOutput
		for _, name := range slices.Sorted(maps.Keys(f.clusters)) {
			c := f.clusters[name]
			c.DBClusterIdentifier = sdk.String(name)
			out.DBClusters = append(out.DBClusters, c)
		}
		return &out, nil
	}
	c, ok := f.clusters[sdk.ToString(in.DBClusterIdentifier)]
	if !ok {
		return nil, &rdstypes.DBClusterNotFoundFault{Message: sdk.String("not found")}
	}
	return &rds.DescribeDBClustersOutput{DBClusters: []rdstypes.DBCluster{c}}, nil
}

// hangingRDS never answers on its own. A call ends only when its context ends.
type hangingRDS struct{ fakeRDS }

func (h *hangingRDS) DescribeDBInstances(ctx context.Context, _ *rds.DescribeDBInstancesInput, _ ...func(*rds.Options)) (*rds.DescribeDBInstancesOutput, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func dbInstance(address string, port int32, status string) rdstypes.DBInstance {
	i := rdstypes.DBInstance{DBInstanceStatus: sdk.String(status)}
	if address != "" {
		i.Endpoint = &rdstypes.Endpoint{Address: sdk.String(address), Port: sdk.Int32(port)}
	}
	return i
}

// rdsEnv is an ec2Env with the instance web and db as its RDS client.
func rdsEnv(t *testing.T, db aws.RDS) *ec2Env {
	t.Helper()
	return apiEnv(t, func(api *aws.API) { api.RDS = db })
}

// apiEnv is an ec2Env with the instance web. set adds the other clients.
func apiEnv(t *testing.T, set func(*aws.API)) *ec2Env {
	t.Helper()
	e := newEC2Env(t, web1)
	e.deps.AWSConnect = func(_ context.Context, tg aws.Target) (*aws.API, error) {
		e.targets = append(e.targets, tg)
		api := &aws.API{STS: okSTS{}, EC2: e.ec2}
		set(api)
		return api, nil
	}
	return e
}

// forward runs port-forward. The first session succeeds, so the loop starts
// another. That one gets Ctrl+C through a canceled context, and the loop stops.
func forward(t *testing.T, e *ec2Env, args ...string) (code int, out string, calls []string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tries := 0
	e.runner.Handle = func(context.Context, run.Cmd) run.Result {
		tries++
		if tries == 2 {
			cancel()
			return run.Result{Err: context.Canceled}
		}
		return run.Result{}
	}
	d := withBuffers(e.deps)
	code = execute(ctx, d, append([]string{"aws", "ec2", "port-forward", "web"}, args...))
	for _, c := range e.runner.Calls() {
		calls = append(calls, c.String())
	}
	return code, d.Stdout.(*strings.Builder).String(), calls
}

const (
	rdsHost = "my-db.abcdefghijkl.us-east-1.rds.amazonaws.com"
	rdsDoc  = "--document-name AWS-StartPortForwardingSessionToRemoteHost"
)

func TestPortForwardToAnRDSInstance(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"local defaults to the DB port", []string{"--rds", "my-db"},
			`aws ssm start-session --target i-0aaaaaaaaaaaaaaa1 ` + rdsDoc + ` --parameters '{"host":["` + rdsHost + `"],"localPortNumber":["5432"],"portNumber":["5432"]}'`},
		{"local is set", []string{"--rds", "my-db", "--local", "15432"},
			`aws ssm start-session --target i-0aaaaaaaaaaaaaaa1 ` + rdsDoc + ` --parameters '{"host":["` + rdsHost + `"],"localPortNumber":["15432"],"portNumber":["5432"]}'`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			db := &fakeRDS{instances: map[string]rdstypes.DBInstance{"my-db": dbInstance(rdsHost, 5432, "available")}}
			e := rdsEnv(t, db)

			code, _, calls := forward(t, e, tt.args...)

			if code != 0 {
				t.Fatalf("code = %d, want 0 after Ctrl+C", code)
			}
			if len(calls) != 2 || calls[0] != tt.want {
				t.Errorf("calls = %q, want the forward twice, the first as\n%s", calls, tt.want)
			}
			if len(db.calls) != 1 || db.calls[0] != "instance my-db" {
				t.Errorf("RDS calls = %q, want one instance lookup and no cluster lookup", db.calls)
			}
		})
	}
}

func TestPortForwardToAnRDSClusterWhenNoInstanceMatches(t *testing.T) {
	t.Parallel()
	const writer = "my-cluster.cluster-abcdefghijkl.us-east-1.rds.amazonaws.com"
	db := &fakeRDS{clusters: map[string]rdstypes.DBCluster{"my-cluster": {
		Endpoint: sdk.String(writer), ReaderEndpoint: sdk.String("reader.example"), Port: sdk.Int32(3306), Status: sdk.String("available"),
	}}}
	e := rdsEnv(t, db)

	code, _, calls := forward(t, e, "--rds", "my-cluster")

	if code != 0 {
		t.Fatalf("code = %d", code)
	}
	want := `aws ssm start-session --target i-0aaaaaaaaaaaaaaa1 ` + rdsDoc + ` --parameters '{"host":["` + writer + `"],"localPortNumber":["3306"],"portNumber":["3306"]}'`
	if len(calls) == 0 || calls[0] != want {
		t.Errorf("calls = %q, want the writer endpoint as\n%s", calls, want)
	}
	if strings.Join(db.calls, ",") != "instance my-cluster,cluster my-cluster" {
		t.Errorf("RDS calls = %q, want the instance lookup, then the cluster lookup", db.calls)
	}
}

func TestPortForwardToAnRDSDatabaseThatDoesNotExistFails(t *testing.T) {
	t.Parallel()
	db := &fakeRDS{}
	e := rdsEnv(t, db)

	code, _, calls := forward(t, e, "--rds", "my-db")

	if code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if len(calls) != 0 {
		t.Errorf("calls = %q, want no session for a missing database", calls)
	}
	if strings.Join(db.calls, ",") != "instance my-db,cluster my-db" {
		t.Errorf("RDS calls = %q, want both lookups", db.calls)
	}
	_, _, errOut := runCLI(t, e.deps, "aws", "ec2", "port-forward", "web", "--rds", "my-db")
	if !strings.Contains(errOut, `no DB instance or DB cluster named "my-db"`) {
		t.Errorf("stderr = %q, want the name of the missing database", errOut)
	}
}

func TestPortForwardToAnRDSDatabaseWithNoEndpointFails(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		db   *fakeRDS
		want string
	}{
		{"an instance that is still being created",
			&fakeRDS{instances: map[string]rdstypes.DBInstance{"my-db": dbInstance("", 0, "creating")}},
			`the DB instance "my-db" has no endpoint yet (status: creating)`},
		{"an instance with an endpoint and no address yet",
			&fakeRDS{instances: map[string]rdstypes.DBInstance{"my-db": {DBInstanceStatus: sdk.String("creating"), Endpoint: &rdstypes.Endpoint{Port: sdk.Int32(5432)}}}},
			`the DB instance "my-db" has no endpoint yet (status: creating)`},
		{"a cluster with no endpoint",
			&fakeRDS{clusters: map[string]rdstypes.DBCluster{"my-db": {Status: sdk.String("creating")}}},
			`the DB cluster "my-db" has no endpoint yet (status: creating)`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := rdsEnv(t, tt.db)

			code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "port-forward", "web", "--rds", "my-db")

			if code != 1 || !strings.Contains(errOut, tt.want) {
				t.Errorf("code = %d, stderr = %q; want 1 and %q", code, errOut, tt.want)
			}
			if got := e.runner.Calls(); len(got) != 0 {
				t.Errorf("calls = %v, want no session", got)
			}
		})
	}
}

func TestPortForwardWithAnRDSErrorDoesNotLookForACluster(t *testing.T) {
	t.Parallel()
	db := &fakeRDS{err: errors.New("AccessDenied: not allowed to describe DB instances")}
	e := rdsEnv(t, db)

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "port-forward", "web", "--rds", "my-db")

	if code != 1 || !strings.Contains(errOut, "AccessDenied") {
		t.Errorf("code = %d, stderr = %q; want 1 and the cause", code, errOut)
	}
	if len(db.calls) != 1 {
		t.Errorf("RDS calls = %q, want a stop at the first error, not a guess that the name is a cluster", db.calls)
	}
	if got := e.runner.Calls(); len(got) != 0 {
		t.Errorf("calls = %v, want no session", got)
	}
}

func TestPortForwardRDSExcludesRemoteAndHost(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
	}{
		{"remote", []string{"--rds", "my-db", "--remote", "5432"}},
		{"host", []string{"--rds", "my-db", "--host", "db.example.internal"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			db := &fakeRDS{instances: map[string]rdstypes.DBInstance{"my-db": dbInstance(rdsHost, 5432, "available")}}
			e := rdsEnv(t, db)

			code, _, errOut := runCLI(t, e.deps, append([]string{"aws", "ec2", "port-forward", "web"}, tt.args...)...)

			if code != 1 || !strings.Contains(errOut, "none of the others can be") {
				t.Errorf("code = %d, stderr = %q; want 1 and the exclusion error", code, errOut)
			}
			if len(db.calls) != 0 || len(e.runner.Calls()) != 0 {
				t.Errorf("RDS calls = %q, runner calls = %v; want none", db.calls, e.runner.Calls())
			}
		})
	}
}

func TestPortForwardRDSChecksTheLocalPort(t *testing.T) {
	t.Parallel()
	db := &fakeRDS{instances: map[string]rdstypes.DBInstance{"my-db": dbInstance(rdsHost, 5432, "available")}}
	e := rdsEnv(t, db)

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "port-forward", "web", "--rds", "my-db", "--local", "70000")

	if code != 1 || !strings.Contains(errOut, "--local needs a port from 1 to 65535") {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
	if len(db.calls) != 0 {
		t.Errorf("RDS calls = %q, want the flag check before any call", db.calls)
	}
}

func TestPortForwardRDSLookupThatHangsEndsAtTheTimeout(t *testing.T) {
	t.Parallel()
	e := rdsEnv(t, &hangingRDS{})

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "port-forward", "web", "--rds", "my-db", "--timeout", "50ms")

	if code != 1 || !strings.Contains(errOut, "timed out after 50ms") {
		t.Errorf("code = %d, stderr = %q; want 1 and a clear timeout", code, errOut)
	}
}

func TestPortForwardRDSWithNoSuchInstanceFails(t *testing.T) {
	t.Parallel()
	db := &fakeRDS{instances: map[string]rdstypes.DBInstance{"my-db": dbInstance(rdsHost, 5432, "available")}}
	e := rdsEnv(t, db)

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "port-forward", "nope", "--rds", "my-db")

	if code != 1 || !strings.Contains(errOut, `no instance named "nope"`) {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
	if got := e.runner.Calls(); len(got) != 0 {
		t.Errorf("calls = %v, want no session", got)
	}
}
