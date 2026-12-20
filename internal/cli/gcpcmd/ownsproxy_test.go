package gcpcmd

import "testing"

func TestOwnsProxy(t *testing.T) {
	t.Parallel()
	tests := []struct {
		proxy string
		want  bool
	}{
		{"gcloud compute start-iap-tunnel %h 22 --listen-on-stdin", true},
		{"gcloud compute start-iap-tunnel my-instance 22 --zone us-central1-a --project my-project", true},
		{`sh -c "aws ssm start-session --target %h"`, false},
		{"ck aws ec2 proxy %h %p --user %r --key k.pub", false},
		{"nc %h %p", false},
		{"", false},
		{"ck gcp gce proxy %h", false},
	}
	for _, tt := range tests {
		t.Run(tt.proxy, func(t *testing.T) {
			t.Parallel()
			if got := (&Cloud{}).OwnsProxy(tt.proxy); got != tt.want {
				t.Errorf("OwnsProxy(%q) = %v, want %v", tt.proxy, got, tt.want)
			}
		})
	}
}

func TestKeyNamesTheCloud(t *testing.T) {
	t.Parallel()
	if got := (&Cloud{}).Key(); got != "gcp" {
		t.Errorf("Key() = %q, want gcp", got)
	}
}
