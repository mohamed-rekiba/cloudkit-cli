package gcp

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshrun"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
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

func TestLoginWithNoLoginNamesTheCommandAndRunsNothing(t *testing.T) {
	t.Parallel()
	r := &run.Fake{Handle: func(_ context.Context, c run.Cmd) run.Result {
		if strings.Join(c.Args, " ") == "auth print-access-token" {
			return run.Result{Code: 1, Stderr: "token expired"}
		}
		return run.Result{}
	}}
	c := &Cloud{Runner: r, UI: &ui.UI{Terminal: true, Err: io.Discard}, Timeout: time.Second, NoLogin: true}

	err := c.Login(context.Background())

	if err == nil || !strings.Contains(err.Error(), "gcloud auth login") {
		t.Errorf("err = %v, want the login command", err)
	}
	for _, name := range r.Names() {
		if name != "gcloud" {
			t.Errorf("ran %q", name)
		}
	}
	for _, call := range r.Calls() {
		if strings.HasPrefix(strings.Join(call.Args, " "), "auth login") {
			t.Errorf("ran %s, want no login", call)
		}
	}
}
