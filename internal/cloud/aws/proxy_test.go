package aws

import (
	"context"
	"errors"
	"strings"
	"testing"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2instanceconnect"
	ictypes "github.com/aws/aws-sdk-go-v2/service/ec2instanceconnect/types"
)

type fakeConnect struct {
	in  []*ec2instanceconnect.SendSSHPublicKeyInput
	out *ec2instanceconnect.SendSSHPublicKeyOutput
	err error
}

func (f *fakeConnect) SendSSHPublicKey(_ context.Context, in *ec2instanceconnect.SendSSHPublicKeyInput, _ ...func(*ec2instanceconnect.Options)) (*ec2instanceconnect.SendSSHPublicKeyOutput, error) {
	f.in = append(f.in, in)
	if f.err != nil {
		return nil, f.err
	}
	if f.out != nil {
		return f.out, nil
	}
	return &ec2instanceconnect.SendSSHPublicKeyOutput{Success: true}, nil
}

func TestPushKeySendsTheKeyForTheUser(t *testing.T) {
	t.Parallel()
	c := &fakeConnect{}

	err := PushKey(context.Background(), c, "i-0123456789abcdef0", "tunnel", "ssh-ed25519 AAAA ck-ec2-tunnel\n")

	if err != nil {
		t.Fatalf("PushKey = %v", err)
	}
	if len(c.in) != 1 {
		t.Fatalf("calls = %d, want 1", len(c.in))
	}
	got := c.in[0]
	if sdk.ToString(got.InstanceId) != "i-0123456789abcdef0" || sdk.ToString(got.InstanceOSUser) != "tunnel" {
		t.Errorf("instance and user = %q, %q", sdk.ToString(got.InstanceId), sdk.ToString(got.InstanceOSUser))
	}
	if sdk.ToString(got.SSHPublicKey) != "ssh-ed25519 AAAA ck-ec2-tunnel" {
		t.Errorf("key = %q, want the key with no newline", sdk.ToString(got.SSHPublicKey))
	}
}

func TestPushKeyErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		c    *fakeConnect
		want string
	}{
		{"a throttle stops, and says so", &fakeConnect{err: &ictypes.ThrottlingException{Message: sdk.String("Rate exceeded")}}, "throttled"},
		{"a denied call shows the message of AWS", &fakeConnect{err: &ictypes.AuthException{Message: sdk.String("not allowed for ec2:osuser")}}, "not allowed for ec2:osuser"},
		{"an answer of failure", &fakeConnect{out: &ec2instanceconnect.SendSSHPublicKeyOutput{Success: false}}, "did not accept"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := PushKey(context.Background(), tt.c, "i-0123456789abcdef0", "tunnel", "ssh-ed25519 AAAA")

			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tt.want)
			}
			if len(tt.c.in) != 1 {
				t.Errorf("calls = %d, want 1: ck does not try again", len(tt.c.in))
			}
		})
	}
}

func TestPushKeyKeepsTheCauseOfAThrottle(t *testing.T) {
	t.Parallel()
	c := &fakeConnect{err: &ictypes.ThrottlingException{Message: sdk.String("Rate exceeded")}}

	err := PushKey(context.Background(), c, "i-0123456789abcdef0", "tunnel", "ssh-ed25519 AAAA")

	if _, ok := errors.AsType[*ictypes.ThrottlingException](err); !ok {
		t.Errorf("err = %v, want it to wrap the ThrottlingException", err)
	}
}

func TestNoRetryOnThrottle(t *testing.T) {
	t.Parallel()
	if got := noRetryOnThrottle(&ictypes.ThrottlingException{}); got != sdk.FalseTernary {
		t.Errorf("throttle = %v, want false", got)
	}
	if got := noRetryOnThrottle(errors.New("reset by peer")); got != sdk.UnknownTernary {
		t.Errorf("other error = %v, want unknown, so the SDK rules apply", got)
	}
}
