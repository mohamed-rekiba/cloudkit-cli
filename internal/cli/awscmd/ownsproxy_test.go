package awscmd

import "testing"

func TestOwnsProxy(t *testing.T) {
	t.Parallel()
	tests := []struct {
		proxy string
		want  bool
	}{
		{`sh -c "aws ssm start-session --target %h --document-name AWS-StartSSHSession"`, true},
		{"aws ssm start-session --target %h", true},
		{"ck aws ec2 proxy %h %p --user %r --key ~/.ssh/cloudkit/k.pub", true},
		{"/usr/local/bin/ck aws ec2 proxy %h %p --user %r --key k.pub", true},
		{`"C:/Tools/ck.exe" aws ec2 proxy %h %p --user %r --key k.pub`, true},
		{"gcloud compute start-iap-tunnel %h 22 --listen-on-stdin", false},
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
	if got := (&Cloud{}).Key(); got != "aws" {
		t.Errorf("Key() = %q, want aws", got)
	}
}
