package awscmd

import (
	"context"
	"fmt"
	"strings"
	"testing"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	ssmtypes "github.com/aws/aws-sdk-go-v2/service/ssm/types"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
)

// fakeSSM records each SendCommand call. Every GetCommandInvocation call returns
// the same result.
type fakeSSM struct {
	sent   []*ssm.SendCommandInput
	result *ssm.GetCommandInvocationOutput
}

func (f *fakeSSM) SendCommand(_ context.Context, in *ssm.SendCommandInput, _ ...func(*ssm.Options)) (*ssm.SendCommandOutput, error) {
	f.sent = append(f.sent, in)
	return &ssm.SendCommandOutput{Command: &ssmtypes.Command{CommandId: sdk.String("cmd-1")}}, nil
}

func (f *fakeSSM) GetCommandInvocation(context.Context, *ssm.GetCommandInvocationInput, ...func(*ssm.Options)) (*ssm.GetCommandInvocationOutput, error) {
	return f.result, nil
}

func serverEnv(t *testing.T, res *ssm.GetCommandInvocationOutput, instances ...ec2types.Instance) (*ec2Env, *fakeSSM) {
	t.Helper()
	e := newEC2Env(t, instances...)
	f := &fakeSSM{result: res}
	e.deps.AWSConnect = func(_ context.Context, tg aws.Target) (*aws.API, error) {
		e.targets = append(e.targets, tg)
		return &aws.API{Region: "us-east-1", STS: okSTS{}, EC2: e.ec2, SSM: f}, nil
	}
	return e, f
}

func success(out string) *ssm.GetCommandInvocationOutput {
	return &ssm.GetCommandInvocationOutput{Status: ssmtypes.CommandInvocationStatusSuccess, StandardOutputContent: sdk.String(out)}
}

func TestSetupServerDryRunPrintsTheScriptAndChangesNothing(t *testing.T) {
	t.Parallel()
	e, f := serverEnv(t, success(""), web1)

	code, out, errOut := runCLI(t, e.deps, "aws", "ec2", "prepare", "web", "--dry-run", "--port", "9090", "--tunnel-user", "dev")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	for _, w := range []string{"#!/bin/bash", "Match User dev\n", "PermitListen 9090\n"} {
		if !strings.Contains(out, w) {
			t.Errorf("stdout lacks %q:\n%s", w, out)
		}
	}
	if len(f.sent) != 0 || len(e.targets) != 0 {
		t.Errorf("a dry run must call no AWS API: sent %d, connects %d", len(f.sent), len(e.targets))
	}
}

func TestSetupServerAsksFirst(t *testing.T) {
	t.Parallel()
	e, f := serverEnv(t, success(""), web1)

	code, out, errOut := runCLI(t, e.deps, "aws", "ec2", "prepare", "web")

	if code != 1 || !strings.Contains(errOut, "--yes") {
		t.Errorf("code = %d, stderr = %q; want 1 and --yes named", code, errOut)
	}
	if len(f.sent) != 0 {
		t.Error("ck sent the script without an answer")
	}
	if strings.Contains(out, "Statement") {
		t.Error("ck printed the policy without a run")
	}
}

func TestSetupServerShowsTheChangesBeforeTheQuestion(t *testing.T) {
	t.Parallel()
	e, _ := serverEnv(t, success(""), web1)

	_, _, errOut := runCLI(t, e.deps, "aws", "ec2", "prepare", "web", "--tunnel-user", "dev", "--port", "9090")

	for _, w := range []string{"i-0aaaaaaaaaaaaaaa1", "us-east-1", "EC2 Instance Connect agent", "user dev", "port 9090", "sshd", "--dry-run"} {
		if !strings.Contains(errOut, w) {
			t.Errorf("the summary lacks %q:\n%s", w, errOut)
		}
	}
}

func TestSetupServerRunsTheScriptAndPrintsThePolicy(t *testing.T) {
	t.Parallel()
	e, f := serverEnv(t, success("ck: done\n"), web1)

	code, out, errOut := runCLI(t, e.deps, "aws", "ec2", "prepare", "web", "--yes", "--profile", "my-profile")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if len(f.sent) != 1 {
		t.Fatalf("sent %d commands, want 1", len(f.sent))
	}
	in := f.sent[0]
	if in.InstanceIds[0] != "i-0aaaaaaaaaaaaaaa1" || !strings.Contains(in.Parameters["commands"][0], "Match User tunnel\n") {
		t.Errorf("SendCommand = %+v", in)
	}
	if !strings.Contains(errOut, "ck: done") {
		t.Errorf("the script output is not shown:\n%s", errOut)
	}
	for _, w := range []string{
		`"arn:aws:ec2:us-east-1:111111111111:instance/i-0aaaaaaaaaaaaaaa1"`,
		`"ec2:osuser": [`, `"tunnel"`, `"ec2-user"`,
	} {
		if !strings.Contains(out, w) {
			t.Errorf("the policy lacks %s:\n%s", w, out)
		}
	}
	if e.targets[0].Profile != "my-profile" {
		t.Errorf("target = %+v", e.targets[0])
	}
}

func TestSetupServerReportsAFailedScript(t *testing.T) {
	t.Parallel()
	e, _ := serverEnv(t, &ssm.GetCommandInvocationOutput{
		Status: ssmtypes.CommandInvocationStatusFailed, ResponseCode: 1,
		StandardOutputContent: sdk.String("ck: wrote the file\nck: put the old sshd file back\n"),
		StandardErrorContent:  sdk.String("ck: sshd rejected the config. Nothing was reloaded.\n"),
	}, web1)

	code, out, errOut := runCLI(t, e.deps, "aws", "ec2", "prepare", "web", "--yes")

	if code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	for _, w := range []string{"put the old sshd file back", "Nothing was reloaded", "status Failed", "exit code 1"} {
		if !strings.Contains(errOut, w) {
			t.Errorf("stderr lacks %q:\n%s", w, errOut)
		}
	}
	if strings.Contains(out, "Statement") {
		t.Error("ck printed the policy after a failed script")
	}
}

func TestSetupServerChecksTheFlagsBeforeAnyCall(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"bad user", []string{"--tunnel-user", "Tun nel"}, "--tunnel-user"},
		{"user with a quote", []string{"--tunnel-user", "a'b"}, "--tunnel-user"},
		{"port 0", []string{"--port", "0"}, "--port"},
		{"port 65536", []string{"--port", "65536"}, "--port"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e, f := serverEnv(t, success(""), web1)
			args := append([]string{"aws", "ec2", "prepare", "web", "--yes"}, tt.args...)

			code, _, errOut := runCLI(t, e.deps, args...)

			if code != 1 || !strings.Contains(errOut, tt.want) {
				t.Errorf("code = %d, stderr = %q", code, errOut)
			}
			if len(f.sent) != 0 || len(e.targets) != 0 {
				t.Error("ck called AWS with a bad flag")
			}
			// A dry run must reject the same bad flags as a real run.
			code, _, _ = runCLI(t, e.deps, append(args, "--dry-run")...)
			if code != 1 {
				t.Errorf("--dry-run code = %d, want 1", code)
			}
		})
	}
}

func TestSetupServerNeedsARunningInstance(t *testing.T) {
	t.Parallel()
	e, f := serverEnv(t, success(""), db)

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "prepare", "db", "--yes")

	if code != 1 || !strings.Contains(errOut, "stopped") {
		t.Errorf("code = %d, stderr = %q", code, errOut)
	}
	if len(f.sent) != 0 {
		t.Error("ck sent the script to a stopped instance")
	}
}

func TestSetupServerShowsTheStepsAndTheNextLine(t *testing.T) {
	t.Parallel()
	e, _ := serverEnv(t, success("ck: done\n"), web1)

	code, out, errOut := runCLI(t, e.deps, "aws", "ec2", "prepare", "web", "--yes")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	for _, w := range []string{
		"ok  check    i-0aaaaaaaaaaaaaaa1 is running in us-east-1",
		"ok  confirm  --yes",
		"ok  script   ran on i-0aaaaaaaaaaaaaaa1",
		"ok  policy   printed on stdout",
		"Next: give developers the IAM policy below.",
	} {
		if !strings.Contains(errOut, w) {
			t.Errorf("stderr lacks %q:\n%s", w, errOut)
		}
	}
	if strings.Contains(out, "ok  ") {
		t.Errorf("stdout holds steps, want only the policy:\n%s", out)
	}
}

func TestSetupServerMarksAFailedScriptAndHasNoNextLine(t *testing.T) {
	t.Parallel()
	e, _ := serverEnv(t, &ssm.GetCommandInvocationOutput{
		Status: ssmtypes.CommandInvocationStatusFailed, ResponseCode: 1,
	}, web1)

	code, _, errOut := runCLI(t, e.deps, "aws", "ec2", "prepare", "web", "--yes")

	if code != 1 || !strings.Contains(errOut, "fail  script   failed on i-0aaaaaaaaaaaaaaa1") || strings.Contains(errOut, "Next:") {
		t.Errorf("code = %d, stderr:\n%s", code, errOut)
	}
}

func TestSetupServerInATerminalDrawsTheRail(t *testing.T) {
	t.Parallel()
	for _, cols := range []int{60, 100, 120} {
		t.Run(fmt.Sprintf("%d columns", cols), func(t *testing.T) {
			t.Parallel()
			e, _ := serverEnv(t, success("ck: done\n"), web1)

			code, out, errOut := runCLI(t, railDeps(e.deps, cols), "aws", "ec2", "prepare", "web", "--yes")

			if code != 0 {
				t.Fatalf("code = %d\n%s", code, errOut)
			}
			plain := escapeCodes.ReplaceAllString(errOut, "")
			for _, w := range []string{"AWS  ec2 prepare  web", "✔ Found web", "│ Plan", "install the EC2 Instance Connect agent", "● Run with --dry-run to see the script.", "✔ Run the setup script on", "Yes", "(--yes)", "✔ Ran the setup script on web", "╰ ✔ server ready · give developers the IAM policy below"} {
				if !strings.Contains(plain, w) {
					t.Errorf("width %d: lacks %q:\n%s", cols, w, plain)
				}
			}
			if strings.Contains(plain, "✓") || strings.Contains(plain, "STEPS") || !strings.HasPrefix(plain, "╭") {
				t.Errorf("width %d: the rail screen keeps the old panel look:\n%s", cols, plain)
			}
			stdout := escapeCodes.ReplaceAllString(out, "")
			if !strings.Contains(stdout, "IAM POLICY") || !strings.Contains(stdout, `"Statement": [`) || strings.Contains(stdout, "╭") {
				t.Errorf("width %d: stdout:\n%s", cols, stdout)
			}
		})
	}
}

func TestSetupServerWithJSONKeepsThePolicyByteForByte(t *testing.T) {
	t.Parallel()
	e, _ := serverEnv(t, success("ck: done\n"), web1)
	plainCode, plainOut, _ := runCLI(t, e.deps, "aws", "ec2", "prepare", "web", "--yes")
	e2, _ := serverEnv(t, success("ck: done\n"), web1)

	code, out, errOut := runCLI(t, colorDeps(e2.deps, 100), "aws", "ec2", "prepare", "web", "--yes", "-o", "json")

	if code != 0 || plainCode != 0 || out != plainOut || strings.Contains(errOut, "\x1b[") {
		t.Errorf("code = %d\nstdout: %q\nwant: %q\nstderr: %q", code, out, plainOut, errOut)
	}
}
