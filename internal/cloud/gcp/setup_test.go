package gcp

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
			params: EntryParams{Host: "gce-tunnel", Instance: "my-instance", User: "my-user", Tunnel: true, Port: 8080, Project: "my-project", Zone: "us-central1-a"},
			want: `Host gce-tunnel
    HostName my-instance
    User my-user
    IdentityFile ~/.ssh/google_compute_engine
    RemoteForward 0.0.0.0:8080 localhost:8080
    ServerAliveInterval 30
    ExitOnForwardFailure yes
    ProxyCommand gcloud compute start-iap-tunnel %h 22 --listen-on-stdin --zone us-central1-a --project my-project
`,
		},
		{
			name:   "a sync entry has no RemoteForward",
			params: EntryParams{Host: "gce-sync", Instance: "my-instance", User: "my-user", Project: "my-project", Zone: "us-central1-a"},
			want: `Host gce-sync
    HostName my-instance
    User my-user
    IdentityFile ~/.ssh/google_compute_engine
    ServerAliveInterval 30
    ExitOnForwardFailure yes
    ProxyCommand gcloud compute start-iap-tunnel %h 22 --listen-on-stdin --zone us-central1-a --project my-project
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
