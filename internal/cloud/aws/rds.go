package aws

import (
	"context"
	"errors"
	"fmt"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/rds"
	rdstypes "github.com/aws/aws-sdk-go-v2/service/rds/types"
)

// Database is the address that a tunnel connects to. For a DB cluster it is
// the writer endpoint.
type Database struct {
	Name    string
	Cluster bool
	Address string
	Port    int
}

// FindDatabase looks for a DB instance with the identifier name, then for a
// DB cluster with that name. A user gives one name and does not say which
// kind it is. Only a "not found" answer moves on to the cluster: any other
// error stops the search.
func FindDatabase(ctx context.Context, c RDS, name string) (Database, error) {
	out, err := c.DescribeDBInstances(ctx, &rds.DescribeDBInstancesInput{DBInstanceIdentifier: sdk.String(name)})
	var noInstance *rdstypes.DBInstanceNotFoundFault
	switch {
	case err == nil && len(out.DBInstances) > 0:
		i := out.DBInstances[0]
		if i.Endpoint == nil {
			return Database{}, noEndpoint("DB instance", name, sdk.ToString(i.DBInstanceStatus))
		}
		return endpoint(name, false, "DB instance", sdk.ToString(i.DBInstanceStatus), sdk.ToString(i.Endpoint.Address), i.Endpoint.Port)
	case err != nil && !errors.As(err, &noInstance):
		return Database{}, fmt.Errorf("describe DB instance %s: %w", name, err)
	}

	cout, err := c.DescribeDBClusters(ctx, &rds.DescribeDBClustersInput{DBClusterIdentifier: sdk.String(name)})
	var noCluster *rdstypes.DBClusterNotFoundFault
	switch {
	case err == nil && len(cout.DBClusters) > 0:
		cl := cout.DBClusters[0]
		return endpoint(name, true, "DB cluster", sdk.ToString(cl.Status), sdk.ToString(cl.Endpoint), cl.Port)
	case err != nil && !errors.As(err, &noCluster):
		return Database{}, fmt.Errorf("describe DB cluster %s: %w", name, err)
	}
	return Database{}, fmt.Errorf("no DB instance or DB cluster named %q in this account and region. Check the name in the RDS console, and the --profile and --region", name)
}

// endpoint builds a Database. A DB that is still starting has no address or
// port, and that is an error.
func endpoint(name string, cluster bool, kind, status, address string, port *int32) (Database, error) {
	if address == "" || port == nil {
		return Database{}, noEndpoint(kind, name, status)
	}
	return Database{Name: name, Cluster: cluster, Address: address, Port: int(*port)}, nil
}

// noEndpoint builds the error for a DB that has no endpoint yet. The status
// helps the user see why.
func noEndpoint(kind, name, status string) error {
	if status == "" {
		status = "unknown"
	}
	return fmt.Errorf("the %s %q has no endpoint yet (status: %s). Wait until it is available, then run the command again", kind, name, status)
}

// ListDatabases lists the DB clusters and the DB instances that are in no
// cluster, the names that --rds takes. An instance in a cluster is left out:
// the cluster gives the writer endpoint.
func ListDatabases(ctx context.Context, c RDS) ([]DatabaseInfo, error) {
	var out []DatabaseInfo
	cp := rds.NewDescribeDBClustersPaginator(c, &rds.DescribeDBClustersInput{})
	for cp.HasMorePages() {
		page, err := cp.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("list DB clusters: %w", err)
		}
		for _, cl := range page.DBClusters {
			out = append(out, DatabaseInfo{Name: sdk.ToString(cl.DBClusterIdentifier), Cluster: true, Engine: sdk.ToString(cl.Engine), Status: sdk.ToString(cl.Status)})
		}
	}
	ip := rds.NewDescribeDBInstancesPaginator(c, &rds.DescribeDBInstancesInput{})
	for ip.HasMorePages() {
		page, err := ip.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("list DB instances: %w", err)
		}
		for _, i := range page.DBInstances {
			if i.DBClusterIdentifier != nil {
				continue
			}
			out = append(out, DatabaseInfo{Name: sdk.ToString(i.DBInstanceIdentifier), Engine: sdk.ToString(i.Engine), Status: sdk.ToString(i.DBInstanceStatus)})
		}
	}
	return out, nil
}

// DatabaseInfo is one row of ListDatabases.
type DatabaseInfo struct {
	Name    string
	Cluster bool
	Engine  string
	Status  string
}
