package aws_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	ectypes "github.com/aws/aws-sdk-go-v2/service/elasticache/types"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws/awstest"
)

func caches() *awstest.ElastiCache {
	return &awstest.ElastiCache{
		Serverless: map[string]ectypes.ServerlessCache{
			"sessions": {Engine: sdk.String("valkey"), Status: sdk.String("available"), Endpoint: awstest.Endpoint("sessions.serverless.use1.cache.amazonaws.com", 6379)},
		},
		Groups: map[string]ectypes.ReplicationGroup{
			"queue":   {Status: sdk.String("available"), NodeGroups: []ectypes.NodeGroup{{PrimaryEndpoint: awstest.Endpoint("master.queue.use1.cache.amazonaws.com", 6379)}}},
			"sharded": {Status: sdk.String("available"), ClusterEnabled: sdk.Bool(true), ConfigurationEndpoint: awstest.Endpoint("clustercfg.sharded.use1.cache.amazonaws.com", 6380)},
		},
		Clusters: map[string]ectypes.CacheCluster{
			"memo":      {Engine: sdk.String("memcached"), CacheClusterStatus: sdk.String("available"), ConfigurationEndpoint: awstest.Endpoint("memo.cfg.use1.cache.amazonaws.com", 11211)},
			"single":    {Engine: sdk.String("redis"), CacheClusterStatus: sdk.String("available"), CacheNodes: []ectypes.CacheNode{{Endpoint: awstest.Endpoint("single.0001.use1.cache.amazonaws.com", 6379)}}},
			"queue-001": {Engine: sdk.String("redis"), ReplicationGroupId: sdk.String("queue")},
		},
	}
}

func TestFindCacheReadsTheEndpointOfEachKind(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, address string
		port          int
	}{
		{"sessions", "sessions.serverless.use1.cache.amazonaws.com", 6379},
		{"queue", "master.queue.use1.cache.amazonaws.com", 6379},
		{"sharded", "clustercfg.sharded.use1.cache.amazonaws.com", 6380},
		{"memo", "memo.cfg.use1.cache.amazonaws.com", 11211},
		{"single", "single.0001.use1.cache.amazonaws.com", 6379},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := aws.FindCache(context.Background(), caches(), tt.name)
			if err != nil {
				t.Fatal(err)
			}
			if got.Address != tt.address || got.Port != tt.port {
				t.Errorf("FindCache = %s:%d, want %s:%d", got.Address, got.Port, tt.address, tt.port)
			}
		})
	}
}

func TestFindCacheFailsForAnUnknownName(t *testing.T) {
	t.Parallel()
	_, err := aws.FindCache(context.Background(), caches(), "nope")
	if err == nil || !strings.Contains(err.Error(), `no ElastiCache cache named "nope"`) {
		t.Errorf("err = %v, want the not-found error", err)
	}
}

func TestFindCacheStopsAtAnErrorThatIsNotNotFound(t *testing.T) {
	t.Parallel()
	f := caches()
	f.Err = errors.New("access denied")
	_, err := aws.FindCache(context.Background(), f, "queue")
	if err == nil || !strings.Contains(err.Error(), "access denied") {
		t.Fatalf("err = %v, want access denied", err)
	}
	if calls := f.Calls(); len(calls) != 1 {
		t.Errorf("calls = %v, want one", calls)
	}
}

func TestFindCacheFailsForACacheWithNoEndpointYet(t *testing.T) {
	t.Parallel()
	f := caches()
	f.Serverless["new"] = ectypes.ServerlessCache{Status: sdk.String("creating")}
	_, err := aws.FindCache(context.Background(), f, "new")
	if err == nil || !strings.Contains(err.Error(), "status: creating") {
		t.Errorf("err = %v, want the status in the error", err)
	}
}

func TestListCachesListsEachKindOnce(t *testing.T) {
	t.Parallel()
	list, err := aws.ListCaches(context.Background(), caches())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range list {
		got = append(got, c.Name+" "+c.Kind)
	}
	want := []string{"sessions serverless", "queue replication group", "sharded replication group", "memo cache cluster", "single cache cluster"}
	if !slices.Equal(got, want) {
		t.Errorf("ListCaches = %q, want %q", got, want)
	}
}
