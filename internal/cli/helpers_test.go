package cli

import (
	"context"
	"regexp"

	"github.com/aws/aws-sdk-go-v2/service/ecs"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/app/apptest"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cli/awscmd"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cli/gcpcmd"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws/awstest"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/gcp/gcptest"
)

type (
	okSTS   = awstest.STS
	badSTS  = awstest.ExpiredSTS
	fakeEC2 = awstest.EC2
)

var (
	instance      = awstest.Instance
	instanceJSON  = gcptest.InstanceJSON
	jsonList      = gcptest.JSONList
	groupJSON     = gcptest.GroupJSON
	callsStarting = apptest.CallsStarting
	escapeCodes   = apptest.EscapeCodes
	// ansiCode matches the escape codes of colors and styles.
	ansiCode = regexp.MustCompile(`\x1b\[[0-9;]*m`)
)

// withAWS returns a cloud list for Deps.Clouds: the AWS cloud with the fake connect
// function, and the real GCP cloud.
func withAWS(connect awscmd.ConnectFunc) func(*app.Factory) []Cloud {
	return func(f *app.Factory) []Cloud {
		return []Cloud{awscmd.New(f, connect), gcpcmd.New(f)}
	}
}

// fakeECS answers the cluster list and nothing else.
type fakeECS struct {
	aws.ECS
	clusters []string
}

func (f *fakeECS) ListClusters(context.Context, *ecs.ListClustersInput, ...func(*ecs.Options)) (*ecs.ListClustersOutput, error) {
	var arns []string
	for _, c := range f.clusters {
		arns = append(arns, "arn:aws:ecs:us-east-1:111111111111:cluster/"+c)
	}
	return &ecs.ListClustersOutput{ClusterArns: arns}, nil
}

// colorDeps makes both output streams a terminal of the given width, with color.
func colorDeps(d Deps, cols int) Deps {
	d.Deps = apptest.ColorDeps(d.Deps, cols)
	return d
}

// railDeps makes both output streams a terminal of the given width, so that a
// command draws its rail on stderr.
func terminalDeps(d Deps, cols int) Deps {
	d.Deps = apptest.RailDeps(d.Deps, cols)
	return d
}
