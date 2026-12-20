package awscmd

import (
	"strings"
	"testing"

	rdstypes "github.com/aws/aws-sdk-go-v2/service/rds/types"
)

func TestABareRDSFlagShowsAPickList(t *testing.T) {
	t.Parallel()
	rdb := &fakeRDS{
		instances: map[string]rdstypes.DBInstance{
			"a-db": dbInstance("a-db.example.internal", 3306, "available"),
			"b-db": dbInstance("b-db.example.internal", 5432, "available"),
		},
		clusters: map[string]rdstypes.DBCluster{},
	}
	e := rdsEnv(t, rdb)
	e.withTerminal(1)

	code, out, errOut := runCLI(t, e.deps, "aws", "ec2", "port-forward", "i-0aaaaaaaaaaaaaaa1", "--rds", "--local", "15432", "--explain")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if !strings.Contains(strings.Join(e.picked, "\n"), "a-db") {
		t.Errorf("picked = %q, want a list with a-db", e.picked)
	}
	for _, want := range []string{"b-db.example.internal", `"localPortNumber":["15432"]`, `"portNumber":["5432"]`} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout = %q, want %q", out, want)
		}
	}
}

func TestABareRDSFlagWithNoTerminalNamesTheListCommand(t *testing.T) {
	t.Parallel()
	e := rdsEnv(t, &fakeRDS{})

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "port-forward", "i-0aaaaaaaaaaaaaaa1", "--rds", "--explain")

	if code == 0 {
		t.Fatal("code = 0, want a failure")
	}
	if !strings.Contains(errOut, "aws rds describe-db-instances") {
		t.Errorf("stderr = %q, want the list command", errOut)
	}
}
