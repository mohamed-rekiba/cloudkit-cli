package aws

import (
	"context"
	"errors"
	"fmt"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/elasticache"
	ectypes "github.com/aws/aws-sdk-go-v2/service/elasticache/types"
)

// Cache is the address that a forward to an ElastiCache cache connects to.
type Cache struct {
	Name    string
	Kind    string // serverless, replication group, or cache cluster
	Engine  string
	Status  string
	Address string
	Port    int
}

const (
	kindServerless = "serverless"
	kindGroup      = "replication group"
	kindCluster    = "cache cluster"
)

// FindCache looks for a serverless cache named name, then a replication
// group, then a cache cluster. A user gives one name and does not say which
// kind it is. Only a "not found" answer moves on: any other error stops.
//
// The endpoint is the one a client connects to first: the endpoint of a
// serverless cache, the configuration endpoint of a group in cluster mode,
// else its primary endpoint, and the configuration endpoint of a Memcached
// cluster, else the endpoint of its node.
func FindCache(ctx context.Context, c ElastiCache, name string) (Cache, error) {
	s, err := c.DescribeServerlessCaches(ctx, &elasticache.DescribeServerlessCachesInput{ServerlessCacheName: sdk.String(name)})
	var noServerless *ectypes.ServerlessCacheNotFoundFault
	switch {
	case err == nil && len(s.ServerlessCaches) > 0:
		sc := s.ServerlessCaches[0]
		return cacheAt(serverless(sc), sc.Endpoint)
	case err != nil && !errors.As(err, &noServerless):
		return Cache{}, fmt.Errorf("describe serverless cache %s: %w", name, err)
	}

	g, err := c.DescribeReplicationGroups(ctx, &elasticache.DescribeReplicationGroupsInput{ReplicationGroupId: sdk.String(name)})
	var noGroup *ectypes.ReplicationGroupNotFoundFault
	switch {
	case err == nil && len(g.ReplicationGroups) > 0:
		rg := g.ReplicationGroups[0]
		return cacheAt(group(rg), groupEndpoint(rg))
	case err != nil && !errors.As(err, &noGroup):
		return Cache{}, fmt.Errorf("describe replication group %s: %w", name, err)
	}

	cl, err := c.DescribeCacheClusters(ctx, &elasticache.DescribeCacheClustersInput{CacheClusterId: sdk.String(name), ShowCacheNodeInfo: sdk.Bool(true)})
	var noCluster *ectypes.CacheClusterNotFoundFault
	switch {
	case err == nil && len(cl.CacheClusters) > 0:
		cc := cl.CacheClusters[0]
		return cacheAt(cluster(cc), clusterEndpoint(cc))
	case err != nil && !errors.As(err, &noCluster):
		return Cache{}, fmt.Errorf("describe cache cluster %s: %w", name, err)
	}
	return Cache{}, fmt.Errorf("no ElastiCache cache named %q in this account and region. Check the name in the ElastiCache console, and the --profile and --region", name)
}

// ListCaches lists the names that --cache takes: the serverless caches, the
// replication groups, and the cache clusters that are in no group. A cluster
// in a group is left out: the group gives the endpoint.
func ListCaches(ctx context.Context, c ElastiCache) ([]Cache, error) {
	var out []Cache
	sp := elasticache.NewDescribeServerlessCachesPaginator(c, &elasticache.DescribeServerlessCachesInput{})
	for sp.HasMorePages() {
		page, err := sp.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("list serverless caches: %w", err)
		}
		for _, sc := range page.ServerlessCaches {
			out = append(out, serverless(sc))
		}
	}
	gp := elasticache.NewDescribeReplicationGroupsPaginator(c, &elasticache.DescribeReplicationGroupsInput{})
	for gp.HasMorePages() {
		page, err := gp.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("list replication groups: %w", err)
		}
		for _, rg := range page.ReplicationGroups {
			out = append(out, group(rg))
		}
	}
	cp := elasticache.NewDescribeCacheClustersPaginator(c, &elasticache.DescribeCacheClustersInput{ShowCacheClustersNotInReplicationGroups: sdk.Bool(true)})
	for cp.HasMorePages() {
		page, err := cp.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("list cache clusters: %w", err)
		}
		for _, cc := range page.CacheClusters {
			out = append(out, cluster(cc))
		}
	}
	return out, nil
}

func serverless(sc ectypes.ServerlessCache) Cache {
	return Cache{Name: sdk.ToString(sc.ServerlessCacheName), Kind: kindServerless, Engine: sdk.ToString(sc.Engine), Status: sdk.ToString(sc.Status)}
}

func group(rg ectypes.ReplicationGroup) Cache {
	return Cache{Name: sdk.ToString(rg.ReplicationGroupId), Kind: kindGroup, Engine: sdk.ToString(rg.Engine), Status: sdk.ToString(rg.Status)}
}

func cluster(cc ectypes.CacheCluster) Cache {
	return Cache{Name: sdk.ToString(cc.CacheClusterId), Kind: kindCluster, Engine: sdk.ToString(cc.Engine), Status: sdk.ToString(cc.CacheClusterStatus)}
}

func groupEndpoint(rg ectypes.ReplicationGroup) *ectypes.Endpoint {
	if sdk.ToBool(rg.ClusterEnabled) || rg.ConfigurationEndpoint != nil {
		return rg.ConfigurationEndpoint
	}
	if len(rg.NodeGroups) > 0 {
		return rg.NodeGroups[0].PrimaryEndpoint
	}
	return nil
}

func clusterEndpoint(cc ectypes.CacheCluster) *ectypes.Endpoint {
	if cc.ConfigurationEndpoint != nil {
		return cc.ConfigurationEndpoint
	}
	if len(cc.CacheNodes) > 0 {
		return cc.CacheNodes[0].Endpoint
	}
	return nil
}

// cacheAt adds the endpoint to c. A cache that is still being made has no
// endpoint, and that is an error that names its status.
func cacheAt(c Cache, e *ectypes.Endpoint) (Cache, error) {
	if e == nil || sdk.ToString(e.Address) == "" || e.Port == nil {
		status := c.Status
		if status == "" {
			status = "unknown"
		}
		return Cache{}, fmt.Errorf("the %s %q has no endpoint yet (status: %s). Wait until it is available, then run the command again", c.Kind, c.Name, status)
	}
	c.Address, c.Port = sdk.ToString(e.Address), int(*e.Port)
	return c, nil
}
