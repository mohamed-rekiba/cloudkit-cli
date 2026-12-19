package doctor

import (
	"context"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshrun"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// fakeCloud is a cloud with made-up names. A message in a test result then
// proves that it comes from the cloud, not from the shared code.
type fakeCloud struct{ key, label string }

func (c fakeCloud) Key() string                                     { return c.key }
func (c fakeCloud) Label() string                                   { return c.label }
func (c fakeCloud) OwnsProxy(proxy string) bool                     { return strings.HasPrefix(proxy, c.key+" ") }
func (fakeCloud) HostNameProblem(string) string                     { return "" }
func (fakeCloud) Tools(context.Context) []Check                     { return nil }
func (fakeCloud) Credentials(context.Context, *sshrun.Host) []Check { return nil }

func hostChecks(t *testing.T, entry string, clouds []Checker) []Check {
	t.Helper()
	r := &run.Fake{Handle: func(_ context.Context, c run.Cmd) run.Result {
		if strings.Contains(c.String(), "-F none") {
			return run.Result{Stdout: "host web\nuser me\nhostname web\nport 22\nidentityfile ~/.ssh/id_rsa\n"}
		}
		return run.Result{Stdout: entry}
	}}
	f := app.New(app.Deps{Runner: r, Getenv: func(string) string { return "" }})
	return HostChecks(t.Context(), f, "web", false, clouds)
}

func find(checks []Check, name string) (Check, bool) {
	for _, c := range checks {
		if c.Check == name {
			return c, true
		}
	}
	return Check{}, false
}

func TestHostChecksNameOnlyTheClouds(t *testing.T) {
	t.Parallel()
	clouds := []Checker{fakeCloud{"alpha", "Alpha Tunnel"}, fakeCloud{"beta", "Beta Tunnel"}}
	tests := []struct {
		name    string
		entry   string
		field   string
		want    []string
		wantNot []string
	}{
		{
			name:    "no ProxyCommand",
			entry:   "host web\nuser me\nhostname i-1\nidentityfile ~/.ssh/k\n",
			field:   "web: ProxyCommand",
			want:    []string{"Alpha Tunnel", "Beta Tunnel"},
			wantNot: []string{"AWS", "GCP"},
		},
		{
			name:    "a ProxyCommand of no known cloud",
			entry:   "host web\nuser me\nhostname i-1\nidentityfile ~/.ssh/k\nproxycommand nc %h %p\n",
			field:   "web: ProxyCommand",
			want:    []string{"Alpha Tunnel", "Beta Tunnel"},
			wantNot: []string{"aws ssm", "gcloud", "AWS", "GCP"},
		},
		{
			name:    "no HostName",
			entry:   "host web\nuser other\nhostname web\nidentityfile ~/.ssh/k\nproxycommand nc %h %p\n",
			field:   "web: HostName",
			wantNot: []string{"AWS", "GCP"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c, ok := find(hostChecks(t, tt.entry, clouds), tt.field)
			if !ok || c.Result != ui.ResultFail {
				t.Fatalf("check %q = %+v, found %v; want a fail", tt.field, c, ok)
			}
			for _, w := range tt.want {
				if !strings.Contains(c.Detail, w) {
					t.Errorf("detail %q does not name %q", c.Detail, w)
				}
			}
			for _, w := range tt.wantNot {
				if strings.Contains(c.Detail, w) {
					t.Errorf("detail %q names %q, a cloud that the shared code must not name", c.Detail, w)
				}
			}
		})
	}
}

func TestHostChecksUseTheCloudThatOwnsTheProxy(t *testing.T) {
	t.Parallel()
	clouds := []Checker{fakeCloud{"alpha", "Alpha Tunnel"}, fakeCloud{"beta", "Beta Tunnel"}}
	tests := []struct {
		name  string
		proxy string
		want  string
	}{
		{"the first cloud", "alpha connect %h", "Alpha Tunnel"},
		{"the second cloud", "beta connect %h", "Beta Tunnel"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			entry := "host web\nuser me\nhostname i-1\nidentityfile ~/.ssh/k\nproxycommand " + tt.proxy + "\n"

			c, ok := find(hostChecks(t, entry, clouds), "web: ProxyCommand")

			if !ok || c.Result != ui.ResultOK || !strings.Contains(c.Detail, tt.want) {
				t.Errorf("check = %+v, found %v; want ok with %q", c, ok, tt.want)
			}
		})
	}
}
