package awscmd

import (
	"context"
	"strings"
	"testing"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	ectypes "github.com/aws/aws-sdk-go-v2/service/elasticache/types"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws/awstest"
)

const cacheHost = "master.queue.use1.cache.amazonaws.com"

// cacheEnv is an ec2Env with the instance web and ec as its ElastiCache client.
func cacheEnv(t *testing.T, ec aws.ElastiCache) *ec2Env {
	t.Helper()
	return apiEnv(t, func(api *aws.API) { api.ElastiCache = ec })
}

func queueCache() *awstest.ElastiCache {
	return &awstest.ElastiCache{Groups: map[string]ectypes.ReplicationGroup{
		"queue": {Status: sdk.String("available"), Engine: sdk.String("redis"), NodeGroups: []ectypes.NodeGroup{{PrimaryEndpoint: awstest.Endpoint(cacheHost, 6379)}}},
		"other": {Status: sdk.String("available"), Engine: sdk.String("valkey"), NodeGroups: []ectypes.NodeGroup{{PrimaryEndpoint: awstest.Endpoint("master.other.use1.cache.amazonaws.com", 6380)}}},
	}}
}

func TestPortForwardToAnElastiCacheCache(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{"the port of the cache", []string{"--cache", "queue"}, []string{cacheHost, `"portNumber":["6379"]`, `"localPortNumber":["6379"]`}},
		{"another local port", []string{"--cache=queue", "--local", "16379"}, []string{cacheHost, `"portNumber":["6379"]`, `"localPortNumber":["16379"]`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := cacheEnv(t, queueCache())

			code, out, errOut := runCLI(t, e.deps, append(append([]string{"aws", "ec2", "port-forward", "i-0aaaaaaaaaaaaaaa1"}, tt.args...), "--explain")...)

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			for _, w := range tt.want {
				if !strings.Contains(out, w) {
					t.Errorf("stdout = %q, want %q", out, w)
				}
			}
		})
	}
}

func TestCacheExcludesTheOtherDestinations(t *testing.T) {
	t.Parallel()
	for _, other := range [][]string{{"--rds", "my-db"}, {"--host", "h"}, {"--remote", "1"}} {
		t.Run(other[0], func(t *testing.T) {
			t.Parallel()
			e := cacheEnv(t, queueCache())

			code, _, errOut := runCLI(t, e.deps, append([]string{"aws", "ec2", "port-forward", "i-0aaaaaaaaaaaaaaa1", "--cache", "queue", "--explain"}, other...)...)

			if code == 0 || !strings.Contains(errOut, "none of the others can be") {
				t.Errorf("code %d, stderr %q: want the flags to exclude each other", code, errOut)
			}
		})
	}
}

func TestABareCacheFlagShowsAPickList(t *testing.T) {
	t.Parallel()
	e := cacheEnv(t, queueCache())
	e.withTerminal(1)

	code, out, errOut := runCLI(t, e.deps, "aws", "ec2", "port-forward", "i-0aaaaaaaaaaaaaaa1", "--cache", "--explain")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if !strings.Contains(out, cacheHost) {
		t.Errorf("stdout = %q, want the endpoint of queue, the second row", out)
	}
}

func TestAFailedCacheLookupUnderExplainNamesTheWayAround(t *testing.T) {
	t.Parallel()
	ec := queueCache()
	ec.Err = context.DeadlineExceeded
	e := cacheEnv(t, ec)

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "port-forward", "i-0aaaaaaaaaaaaaaa1", "--cache", "queue", "--explain")

	if code == 0 || !strings.Contains(errOut, "pass --host and --remote") {
		t.Errorf("code %d, stderr %q: want the hint", code, errOut)
	}
}
