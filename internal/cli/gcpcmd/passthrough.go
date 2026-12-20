package gcpcmd

import (
	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/session"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/shellinit"
)

// PassThrough tells ck how to run gcloud as part of ck gcp.
func (c *Cloud) PassThrough() app.PassThrough { return gcpPassThrough() }

// completeScript copies the way the bash completion file of gcloud works.
// gcloud (through argcomplete) writes its answers to file descriptor 8, not to
// stdout, so the shell must point 8 at stdout. A line break separates the
// values. The two arguments carry COMP_LINE and COMP_POINT.
const completeScript = `COMP_LINE="$1" COMP_POINT="$2" _ARGCOMPLETE=1 _ARGCOMPLETE_IFS='
' gcloud 8>&1 9>&2 1>/dev/null 2>/dev/null`

func gcpPassThrough() app.PassThrough {
	return app.PassThrough{
		Cloud:       session.GCP,
		Tool:        run.GCloud,
		SessionHint: "ck gcp session",
		Vars: func(s session.Session) []shellinit.Var {
			return gcpVars(gcpSessionInfo{Configuration: s.Name, Account: s.Account, Project: s.Project})
		},
		Complete: func(words []string) run.Cmd {
			line, point := app.CompleteLine("gcloud", words)
			return run.Cmd{Name: "sh", Args: []string{"-c", completeScript, "sh", line, point}}
		},
	}
}
