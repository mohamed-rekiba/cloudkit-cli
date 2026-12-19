package aws

import "testing"

func TestHostEntry(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		params EntryParams
		want   string
	}{
		{
			name:   "a tunnel entry",
			params: EntryParams{Host: "ec2-tunnel", Instance: "i-0123456789abcdef0", User: "tunnel", Tunnel: true, Port: 8080, Target: Target{Profile: "my-profile", Region: "us-east-1"}},
			want: `Host ec2-tunnel
    HostName i-0123456789abcdef0
    User tunnel
    IdentityFile ~/.ssh/cloudkit/ec2-tunnel
    RemoteForward 0.0.0.0:8080 localhost:8080
    ServerAliveInterval 30
    ExitOnForwardFailure yes
    ProxyCommand ck aws ec2 proxy %h %p --user %r --key ~/.ssh/cloudkit/ec2-tunnel.pub --profile my-profile --region us-east-1
`,
		},
		{
			name:   "a sync entry has no RemoteForward",
			params: EntryParams{Host: "ec2-sync", Instance: "i-0123456789abcdef0", User: "ec2-user", Target: Target{Region: "us-east-1"}},
			want: `Host ec2-sync
    HostName i-0123456789abcdef0
    User ec2-user
    IdentityFile ~/.ssh/cloudkit/ec2-sync
    ServerAliveInterval 30
    ExitOnForwardFailure yes
    ProxyCommand ck aws ec2 proxy %h %p --user %r --key ~/.ssh/cloudkit/ec2-sync.pub --region us-east-1
`,
		},
		{
			name:   "no target leaves the profile and the region out of the ProxyCommand",
			params: EntryParams{Host: "h", Instance: "i-0123456789abcdef0", User: "ec2-user"},
			want: `Host h
    HostName i-0123456789abcdef0
    User ec2-user
    IdentityFile ~/.ssh/cloudkit/h
    ServerAliveInterval 30
    ExitOnForwardFailure yes
    ProxyCommand ck aws ec2 proxy %h %p --user %r --key ~/.ssh/cloudkit/h.pub
`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := HostEntry(tt.params).String(); got != tt.want {
				t.Errorf("entry =\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}
