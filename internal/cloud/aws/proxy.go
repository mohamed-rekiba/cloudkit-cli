package aws

import (
	"context"
	"errors"
	"fmt"
	"strings"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2instanceconnect"
	ictypes "github.com/aws/aws-sdk-go-v2/service/ec2instanceconnect/types"
)

// PushKey sends the public key to the instance for the OS user. AWS keeps
// the key for 60 seconds only, so the caller must connect at once.
//
// A throttle is final. The client from Connect does not try again, because a
// second push in the same minute is throttled too. The error wraps the AWS
// message and tells the user what to do.
func PushKey(ctx context.Context, c InstanceConnect, instance, user, publicKey string) error {
	out, err := c.SendSSHPublicKey(ctx, &ec2instanceconnect.SendSSHPublicKeyInput{
		InstanceId:     sdk.String(instance),
		InstanceOSUser: sdk.String(user),
		SSHPublicKey:   sdk.String(strings.TrimSpace(publicKey)),
	})
	if err != nil {
		if _, ok := errors.AsType[*ictypes.ThrottlingException](err); ok {
			return fmt.Errorf("EC2 Instance Connect throttled the key push for %s. ck does not try again. Wait a moment, then connect again. AWS Support can raise the limit: %w", instance, err)
		}
		return fmt.Errorf("push the key to %s for the user %s: %w", instance, user, err)
	}
	if !out.Success {
		return fmt.Errorf("EC2 Instance Connect did not accept the key for %s (request %s)", instance, sdk.ToString(out.RequestId))
	}
	return nil
}
