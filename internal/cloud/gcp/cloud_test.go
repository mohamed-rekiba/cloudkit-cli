package gcp

import (
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshrun"
)

func TestCheckHost(t *testing.T) {
	t.Parallel()
	owns := func(proxy string) bool { return strings.Contains(proxy, "start-iap-tunnel") }
	tests := []struct {
		name  string
		cloud *Cloud
		host  sshrun.Host
		ok    bool
	}{
		{"an instance name", &Cloud{Owns: owns}, sshrun.Host{HostName: "my-instance", ProxyCommand: "gcloud compute start-iap-tunnel %h 22"}, true},
		{"an address", &Cloud{Owns: owns}, sshrun.Host{HostName: "10.0.0.2", ProxyCommand: "gcloud compute start-iap-tunnel %h 22"}, false},
		{"an entry of another cloud", &Cloud{Owns: owns}, sshrun.Host{HostName: "my-instance", ProxyCommand: "aws ssm start-session --target %h"}, false},
		{"no rule", &Cloud{}, sshrun.Host{HostName: "my-instance", ProxyCommand: "gcloud compute start-iap-tunnel %h 22"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if err := tt.cloud.CheckHost(tt.host); (err == nil) != tt.ok {
				t.Errorf("CheckHost = %v, want ok=%v", err, tt.ok)
			}
		})
	}
}
