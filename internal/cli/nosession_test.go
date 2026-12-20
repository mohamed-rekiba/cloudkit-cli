package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/session"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/shellinit"
)

// fakeCloud has one command for each tag of package job, and one with no tag.
type fakeCloud struct {
	Cloud
	called *[]string
}

func (c fakeCloud) PassThrough() app.PassThrough {
	return app.PassThrough{
		Cloud: session.AWS, Tool: run.AWS, SessionHint: "ck aws session",
		Vars: func(session.Session) []shellinit.Var { return nil },
	}
}

func (c fakeCloud) Command() *cobra.Command {
	mk := func(use string, tag func(*cobra.Command)) *cobra.Command {
		cmd := &cobra.Command{Use: use, RunE: func(*cobra.Command, []string) error {
			*c.called = append(*c.called, use)
			return nil
		}}
		if tag != nil {
			tag(cmd)
		}
		return cmd
	}
	aws := &cobra.Command{Use: "aws"}
	host := &cobra.Command{Use: "host"}
	host.AddCommand(mk("ls", job.MarkLists), mk("add", func(c *cobra.Command) { job.MarkArg(c, job.KindInstance) }))
	aws.AddCommand(
		mk("ls", job.MarkLists), mk("stop", job.MarkWrites), mk("ssh", job.MarkInteractive),
		mk("whoami", app.MarkCallsCloud), mk("describe", func(c *cobra.Command) { job.MarkArg(c, job.KindECSCluster) }),
		mk("region", func(c *cobra.Command) { job.MarkArg(c, job.KindRegion) }), mk("session", nil), host,
	)
	return aws
}

func TestNoSessionStopsCommandsThatCallTheCloud(t *testing.T) {
	t.Parallel()
	tests := []struct {
		args []string
		stop bool
	}{
		{[]string{"aws", "ls"}, true},
		{[]string{"aws", "stop"}, true},
		{[]string{"aws", "ssh"}, true},
		{[]string{"aws", "whoami"}, true},
		{[]string{"aws", "describe"}, true},
		{[]string{"aws", "host", "add"}, true},
		{[]string{"aws", "host", "ls"}, false},
		{[]string{"aws", "region"}, false},
		{[]string{"aws", "session"}, false},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			t.Parallel()
			var called []string
			var out, errOut bytes.Buffer
			env := map[string]string{"CK_SHELL_PID": "4242", "CK_SHELL": "zsh", "XDG_STATE_HOME": t.TempDir()}
			code := Execute(context.Background(), Deps{
				Deps: app.Deps{Runner: &run.Fake{}, Stdout: &out, Stderr: &errOut, Getenv: func(k string) string { return env[k] }},
				Clouds: func(f *app.Factory) []Cloud {
					return []Cloud{guard(f, fakeCloud{called: &called})}
				},
			}, tt.args)

			if tt.stop {
				if code != 1 || len(called) != 0 || !strings.Contains(errOut.String(), "No session in this terminal.") || !strings.Contains(errOut.String(), "ck aws session") {
					t.Errorf("code %d, called %v, stderr %q: want a stop with the hint, and no call", code, called, errOut.String())
				}
			} else if code != 0 || len(called) != 1 {
				t.Errorf("code %d, called %v, stderr %q: want the command to run", code, called, errOut.String())
			}
		})
	}
}

func TestTheSessionFileDecidesWhetherCommandsRun(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		env   map[string]string
		saved bool // the terminal has a session file with a profile
		stop  bool
	}{
		{"a session file", nil, true, false},
		{"a session file and an inherited variable", map[string]string{"AWS_PROFILE": "my-profile"}, true, false},
		{"an inherited variable only", map[string]string{"AWS_PROFILE": "my-profile"}, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var called []string
			var out, errOut bytes.Buffer
			env := map[string]string{"CK_SHELL_PID": "4242", "CK_SHELL": "zsh", "XDG_STATE_HOME": t.TempDir()}
			for k, v := range tt.env {
				env[k] = v
			}
			code := Execute(t.Context(), Deps{
				Deps: app.Deps{Runner: &run.Fake{}, Stdout: &out, Stderr: &errOut, Getenv: func(k string) string { return env[k] }},
				Clouds: func(f *app.Factory) []Cloud {
					if tt.saved {
						if _, err := f.Sessions.Store().Save(t.Context(), session.Session{Cloud: session.AWS, Name: "my-profile"}, nil); err != nil {
							t.Error(err)
						}
					}
					return []Cloud{guard(f, fakeCloud{called: &called})}
				},
			}, []string{"aws", "ls"})

			if tt.stop {
				if code != 1 || len(called) != 0 || !strings.Contains(errOut.String(), "No session in this terminal.") {
					t.Errorf("code %d, called %v, stderr %q: want a stop and no call", code, called, errOut.String())
				}
			} else if code != 0 || len(called) != 1 {
				t.Errorf("code %d, called %v, stderr %q: want the command to run", code, called, errOut.String())
			}
		})
	}
}

// Explain prints the command and calls no check, so the guard lets it run: a
// person can see the command before they start a session.
func TestNoSessionLetsExplainRun(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"aws", "ssh", "--explain"}, {"--explain", "aws", "ls"}, {"aws", "stop", "--explain"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			var called []string
			var out, errOut bytes.Buffer
			env := map[string]string{"CK_SHELL_PID": "4242", "CK_SHELL": "zsh", "XDG_STATE_HOME": t.TempDir()}
			code := Execute(t.Context(), Deps{
				Deps: app.Deps{Runner: &run.Fake{}, Stdout: &out, Stderr: &errOut, Getenv: func(k string) string { return env[k] }},
				Clouds: func(f *app.Factory) []Cloud {
					return []Cloud{guard(f, fakeCloud{called: &called})}
				},
			}, args)
			if code != 0 || len(called) != 1 || strings.Contains(errOut.String(), "No session in this terminal.") {
				t.Errorf("code %d, called %v, stderr %q: want the command to run", code, called, errOut.String())
			}
		})
	}
}
