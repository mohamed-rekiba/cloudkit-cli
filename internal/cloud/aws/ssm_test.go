package aws

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	ssmtypes "github.com/aws/aws-sdk-go-v2/service/ssm/types"
)

// fakeSSM accepts one command, then plays back polls, one for each
// GetCommandInvocation call. That lets a test act out a script that is slow,
// fails, or ends.
type fakeSSM struct {
	sent     []*ssm.SendCommandInput
	sendErr  error
	polls    []fakePoll
	asked    []*ssm.GetCommandInvocationInput
	pollNext int
}

type fakePoll struct {
	out *ssm.GetCommandInvocationOutput
	err error
}

func (f *fakeSSM) SendCommand(_ context.Context, in *ssm.SendCommandInput, _ ...func(*ssm.Options)) (*ssm.SendCommandOutput, error) {
	f.sent = append(f.sent, in)
	if f.sendErr != nil {
		return nil, f.sendErr
	}
	return &ssm.SendCommandOutput{Command: &ssmtypes.Command{CommandId: sdk.String("cmd-1")}}, nil
}

func (f *fakeSSM) GetCommandInvocation(_ context.Context, in *ssm.GetCommandInvocationInput, _ ...func(*ssm.Options)) (*ssm.GetCommandInvocationOutput, error) {
	f.asked = append(f.asked, in)
	p := f.polls[min(f.pollNext, len(f.polls)-1)]
	f.pollNext++
	return p.out, p.err
}

func invocation(status ssmtypes.CommandInvocationStatus, code int32, stdout, stderr string) fakePoll {
	return fakePoll{out: &ssm.GetCommandInvocationOutput{
		Status: status, ResponseCode: code,
		StandardOutputContent: sdk.String(stdout), StandardErrorContent: sdk.String(stderr),
	}}
}

func noSleep(ctx context.Context, _ time.Duration) error { return ctx.Err() }

func TestRunScriptSendsTheScriptAndReadsTheOutput(t *testing.T) {
	t.Parallel()
	f := &fakeSSM{polls: []fakePoll{
		{err: &ssmtypes.InvocationDoesNotExist{}},
		invocation(ssmtypes.CommandInvocationStatusInProgress, -1, "", ""),
		invocation(ssmtypes.CommandInvocationStatusSuccess, 0, "ck: done\n", ""),
	}}

	res, err := RunScript(context.Background(), f, "i-0123456789abcdef0", "echo hi\n", time.Minute, noSleep)

	if err != nil {
		t.Fatal(err)
	}
	if res.Stdout != "ck: done\n" || res.Status != "Success" {
		t.Errorf("result = %+v", res)
	}
	in := f.sent[0]
	if sdk.ToString(in.DocumentName) != "AWS-RunShellScript" || len(in.InstanceIds) != 1 || in.InstanceIds[0] != "i-0123456789abcdef0" {
		t.Errorf("SendCommand = %+v", in)
	}
	if got := in.Parameters["commands"]; len(got) != 1 || got[0] != "echo hi\n" {
		t.Errorf("commands = %q, want the script as one value", got)
	}
	if len(f.asked) != 3 {
		t.Fatalf("polls = %d, want 3", len(f.asked))
	}
	for _, a := range f.asked {
		if sdk.ToString(a.CommandId) != "cmd-1" || sdk.ToString(a.InstanceId) != "i-0123456789abcdef0" {
			t.Errorf("GetCommandInvocation = %+v", a)
		}
	}
}

func TestRunScriptReportsAFailedScript(t *testing.T) {
	t.Parallel()
	f := &fakeSSM{polls: []fakePoll{invocation(ssmtypes.CommandInvocationStatusFailed, 1, "ck: wrote x\n", "ck: sshd rejected the config\n")}}

	res, err := RunScript(context.Background(), f, "i-0123456789abcdef0", "x", time.Minute, noSleep)

	var fail *ScriptError
	if !errors.As(err, &fail) {
		t.Fatalf("err = %v, want a ScriptError", err)
	}
	if fail.Status != "Failed" || fail.Code != 1 {
		t.Errorf("error = %+v", fail)
	}
	if res.Stdout != "ck: wrote x\n" || res.Stderr != "ck: sshd rejected the config\n" {
		t.Errorf("the output must come back with the error: %+v", res)
	}
	if !strings.Contains(err.Error(), "Failed") || !strings.Contains(err.Error(), "exit code 1") {
		t.Errorf("message = %q", err)
	}
}

func TestRunScriptStopsOnEveryEndStatus(t *testing.T) {
	t.Parallel()
	for _, st := range []ssmtypes.CommandInvocationStatus{
		ssmtypes.CommandInvocationStatusCancelled, ssmtypes.CommandInvocationStatusTimedOut,
		ssmtypes.CommandInvocationStatusCancelling, ssmtypes.CommandInvocationStatusFailed,
	} {
		t.Run(string(st), func(t *testing.T) {
			t.Parallel()
			f := &fakeSSM{polls: []fakePoll{invocation(st, -1, "", "")}}
			_, err := RunScript(context.Background(), f, "i-0123456789abcdef0", "x", time.Minute, noSleep)
			var fail *ScriptError
			if !errors.As(err, &fail) || fail.Status != string(st) {
				t.Errorf("err = %v", err)
			}
		})
	}
}

func TestRunScriptWrapsAnAPIError(t *testing.T) {
	t.Parallel()
	boom := errors.New("AccessDeniedException")

	_, err := RunScript(context.Background(), &fakeSSM{sendErr: boom}, "i-0123456789abcdef0", "x", time.Minute, noSleep)
	if !errors.Is(err, boom) || !strings.Contains(err.Error(), "i-0123456789abcdef0") {
		t.Errorf("send error = %v", err)
	}

	f := &fakeSSM{polls: []fakePoll{{err: boom}}}
	_, err = RunScript(context.Background(), f, "i-0123456789abcdef0", "x", time.Minute, noSleep)
	if !errors.Is(err, boom) {
		t.Errorf("poll error = %v", err)
	}
}

func TestRunScriptGivesUpAfterTheLimit(t *testing.T) {
	t.Parallel()
	f := &fakeSSM{polls: []fakePoll{invocation(ssmtypes.CommandInvocationStatusInProgress, -1, "", "")}}
	var slept time.Duration
	sleep := func(_ context.Context, d time.Duration) error { slept += d; return nil }

	_, err := RunScript(context.Background(), f, "i-0123456789abcdef0", "x", 20*time.Second, sleep)

	if err == nil || !strings.Contains(err.Error(), "still running") {
		t.Errorf("err = %v, want a still running error", err)
	}
	if slept < 20*time.Second {
		t.Errorf("slept %v, want at least the limit", slept)
	}
}
