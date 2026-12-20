package aws

import (
	"context"
	"errors"
	"fmt"
	"time"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	ssmtypes "github.com/aws/aws-sdk-go-v2/service/ssm/types"
)

// ScriptResult is the output and the end state of a script run by SSM.
type ScriptResult struct {
	Status string // the SSM status, such as Success or Failed
	Code   int32  // the exit code of the script
	Stdout string
	Stderr string
}

// ScriptError reports a script that SSM did not end with the status Success.
// The output of the script comes in the ScriptResult beside it.
type ScriptError struct {
	InstanceID string
	Status     string
	Code       int32
}

func (e *ScriptError) Error() string {
	return fmt.Sprintf("the script on %s ended with status %s (exit code %d)", e.InstanceID, e.Status, e.Code)
}

// pollEvery is the pause between two reads of the result. A short pause
// keeps the wait quick, and it spares the API.
const pollEvery = 2 * time.Second

// RunScript runs a shell script on one instance through the SSM document
// AWS-RunShellScript. It waits up to limit for the end.
//
// RunScript polls by hand because the waiter of the SDK drops the output when
// the script fails, and the output holds the cause. On a script error, it
// returns the result and a ScriptError together.
//
// A test passes sleep to skip the real wait. nil waits on a timer.
func RunScript(ctx context.Context, c SSM, instanceID, script string, limit time.Duration, sleep func(context.Context, time.Duration) error) (ScriptResult, error) {
	if sleep == nil {
		sleep = sleepFor
	}
	sent, err := c.SendCommand(ctx, &ssm.SendCommandInput{
		DocumentName: sdk.String("AWS-RunShellScript"),
		InstanceIds:  []string{instanceID},
		Comment:      sdk.String("Cloud Kit: ck aws ec2 prepare"),
		Parameters:   map[string][]string{"commands": {script}},
	})
	if err != nil {
		return ScriptResult{}, fmt.Errorf("send the script to %s: %w", instanceID, err)
	}
	if sent.Command == nil || sent.Command.CommandId == nil {
		return ScriptResult{}, fmt.Errorf("send the script to %s: SSM returned no command ID", instanceID)
	}
	in := &ssm.GetCommandInvocationInput{CommandId: sent.Command.CommandId, InstanceId: sdk.String(instanceID)}

	var waited time.Duration
	for {
		out, err := c.GetCommandInvocation(ctx, in)
		var missing *ssmtypes.InvocationDoesNotExist
		switch {
		case errors.As(err, &missing):
			// The command is new, and SSM does not list it yet. Ask again.
		case err != nil:
			return ScriptResult{}, fmt.Errorf("read the result of the script on %s: %w", instanceID, err)
		default:
			switch out.Status {
			case ssmtypes.CommandInvocationStatusPending, ssmtypes.CommandInvocationStatusInProgress, ssmtypes.CommandInvocationStatusDelayed:
				// The script has not ended. Wait and read again.
			case ssmtypes.CommandInvocationStatusSuccess:
				return result(out), nil
			default:
				return result(out), &ScriptError{InstanceID: instanceID, Status: string(out.Status), Code: out.ResponseCode}
			}
		}
		if waited >= limit {
			return ScriptResult{}, fmt.Errorf("the script on %s is still running after %s. Check the command %s in the SSM console", instanceID, limit, sdk.ToString(sent.Command.CommandId))
		}
		if err := sleep(ctx, pollEvery); err != nil {
			return ScriptResult{}, err
		}
		waited += pollEvery
	}
}

// result keeps only the fields that the caller needs from the SSM answer.
func result(out *ssm.GetCommandInvocationOutput) ScriptResult {
	return ScriptResult{
		Status: string(out.Status),
		Code:   out.ResponseCode,
		Stdout: sdk.ToString(out.StandardOutputContent),
		Stderr: sdk.ToString(out.StandardErrorContent),
	}
}

// sleepFor waits for d. It returns early with the error of ctx when the user
// cancels.
func sleepFor(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
