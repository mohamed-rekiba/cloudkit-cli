package awscmd

import (
	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/session"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/shellinit"
)

// awsPassThrough describes the AWS side of the pass-through that internal/app
// builds: the tool, the session variables, and the completion command.
func awsPassThrough() app.PassThrough {
	return app.PassThrough{
		Cloud:       session.AWS,
		Tool:        run.AWS,
		SessionHint: "ck aws session",
		Vars: func(s session.Session) []shellinit.Var {
			return awsVars(aws.Target{Profile: s.Name}, s.Region, s.Account)
		},
		Complete: func(words []string) run.Cmd {
			line, point := app.CompleteLine("aws", words)
			return run.Cmd{Name: "aws_completer", Env: []string{"COMP_LINE=" + line, "COMP_POINT=" + point}}
		},
	}
}
