package awstest

import (
	"context"
	"maps"
	"slices"
	"sync"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/elasticache"
	ectypes "github.com/aws/aws-sdk-go-v2/service/elasticache/types"
)

// ElastiCache holds caches of the three kinds by name. A name that is not
// there gives the not-found fault of its kind, as the API does. No name lists
// all, in the order of the names.
type ElastiCache struct {
	mu         sync.Mutex
	Serverless map[string]ectypes.ServerlessCache
	Groups     map[string]ectypes.ReplicationGroup
	Clusters   map[string]ectypes.CacheCluster
	Err        error // every call fails with this error
	calls      []string
}

// Calls returns the calls so far, such as "serverless my-cache".
func (f *ElastiCache) Calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

func (f *ElastiCache) record(op string, name *string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, op+" "+sdk.ToString(name))
	return f.Err
}

// named returns the entries of m in the order of the names, with set
// giving each its name. A name keeps only that entry. found is false when a
// name matches none.
func named[T any](m map[string]T, name *string, set func(*T, string)) (out []T, found bool) {
	for _, n := range slices.Sorted(maps.Keys(m)) {
		if name != nil && *name != n {
			continue
		}
		v := m[n]
		set(&v, n)
		out = append(out, v)
	}
	return out, name == nil || len(out) > 0
}

// kind holds what differs between the kinds of cache: the name of the call,
// the field of the name, and the not-found fault.
type kind[T any] struct {
	op       string
	set      func(*T, string)
	notFound error
}

var (
	serverlessKind = kind[ectypes.ServerlessCache]{"serverless",
		func(c *ectypes.ServerlessCache, n string) { c.ServerlessCacheName = sdk.String(n) },
		&ectypes.ServerlessCacheNotFoundFault{Message: sdk.String("not found")}}
	groupKind = kind[ectypes.ReplicationGroup]{"group",
		func(g *ectypes.ReplicationGroup, n string) { g.ReplicationGroupId = sdk.String(n) },
		&ectypes.ReplicationGroupNotFoundFault{Message: sdk.String("not found")}}
)

// describe records the call, then lists the entries of m, or finds the one
// that name gives. A name that matches none gives the not-found fault.
func describe[T any](f *ElastiCache, k kind[T], m map[string]T, name *string) ([]T, error) {
	if err := f.record(k.op, name); err != nil {
		return nil, err
	}
	list, ok := named(m, name, k.set)
	if !ok {
		return nil, k.notFound
	}
	return list, nil
}

// DescribeServerlessCaches lists the serverless caches, or finds one by name.
func (f *ElastiCache) DescribeServerlessCaches(_ context.Context, in *elasticache.DescribeServerlessCachesInput, _ ...func(*elasticache.Options)) (*elasticache.DescribeServerlessCachesOutput, error) {
	l, err := describe(f, serverlessKind, f.Serverless, in.ServerlessCacheName)
	return &elasticache.DescribeServerlessCachesOutput{ServerlessCaches: l}, err
}

// DescribeReplicationGroups lists the replication groups, or finds one by ID.
func (f *ElastiCache) DescribeReplicationGroups(_ context.Context, in *elasticache.DescribeReplicationGroupsInput, _ ...func(*elasticache.Options)) (*elasticache.DescribeReplicationGroupsOutput, error) {
	l, err := describe(f, groupKind, f.Groups, in.ReplicationGroupId)
	return &elasticache.DescribeReplicationGroupsOutput{ReplicationGroups: l}, err
}

// DescribeCacheClusters lists the cache clusters, or finds one by ID. It
// applies the two Show flags as the API does.
func (f *ElastiCache) DescribeCacheClusters(_ context.Context, in *elasticache.DescribeCacheClustersInput, _ ...func(*elasticache.Options)) (*elasticache.DescribeCacheClustersOutput, error) {
	if err := f.record("cluster", in.CacheClusterId); err != nil {
		return nil, err
	}
	var out elasticache.DescribeCacheClustersOutput
	for _, name := range slices.Sorted(maps.Keys(f.Clusters)) {
		c := f.Clusters[name]
		if in.CacheClusterId != nil && *in.CacheClusterId != name {
			continue
		}
		if sdk.ToBool(in.ShowCacheClustersNotInReplicationGroups) && c.ReplicationGroupId != nil {
			continue
		}
		if !sdk.ToBool(in.ShowCacheNodeInfo) {
			c.CacheNodes = nil // the API sends the nodes only when asked
		}
		c.CacheClusterId = sdk.String(name)
		out.CacheClusters = append(out.CacheClusters, c)
	}
	if in.CacheClusterId != nil && len(out.CacheClusters) == 0 {
		return nil, &ectypes.CacheClusterNotFoundFault{Message: sdk.String("not found")}
	}
	return &out, nil
}

// Endpoint builds an endpoint of address and port.
func Endpoint(address string, port int32) *ectypes.Endpoint {
	return &ectypes.Endpoint{Address: sdk.String(address), Port: sdk.Int32(port)}
}
