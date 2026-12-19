package cli

import (
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

func TestTheFactoryNamesTheCloudOfAProxyCommand(t *testing.T) {
	t.Parallel()
	_, a := newRootCmd(Deps{Deps: app.Deps{Runner: &run.Fake{}}})
	tests := []struct {
		proxy string
		want  string
	}{
		{"aws ssm start-session --target %h", "aws"},
		{"ck aws ec2 proxy %h %p --user %r --key k.pub", "aws"},
		{"gcloud compute start-iap-tunnel %h 22 --listen-on-stdin", "gcp"},
		{"nc %h %p", ""},
	}
	for _, tt := range tests {
		t.Run(tt.proxy, func(t *testing.T) {
			t.Parallel()
			if got := a.CloudOf(tt.proxy); got != tt.want {
				t.Errorf("CloudOf(%q) = %q, want %q", tt.proxy, got, tt.want)
			}
		})
	}
}
