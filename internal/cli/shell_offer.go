package cli

import (
	"context"
	"fmt"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/shellinit"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// offerShell asks once, in a terminal, to install the shell file, because a
// session command only works fully with the prompt hook. A no goes to
// remember, so ck does not ask again. When ck cannot offer a safe install
// (an unknown shell, a failed detection, or a startup file that is a link), it
// falls back to hint.
func (a *env) offerShell(ctx context.Context, u *ui.UI, remember func(), hint func() error) error {
	shell, err := shellinit.ShellName(a.goos(), a.Getenv)
	if err != nil {
		return hint()
	}
	plan, err := shellinit.Detect(ctx, a.shellEnv(ctx), shell, "")
	if err != nil || plan.Symlink {
		return hint()
	}
	question := fmt.Sprintf("Load ck in your shell now? It adds a line to %s.", plan.Target)
	if plan.Loaded {
		question = fmt.Sprintf("Load ck in your shell now? A line in %s loads it already, so ck only writes the shell file.", plan.Target)
	}
	if plan.HasLegacy() {
		question = fmt.Sprintf("Load ck in your shell now? It adds a line to %s, and removes the old shell-init line.", plan.Target)
	}
	yes, err := u.Ask(ctx, question, false)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return hint()
	}
	if !yes {
		remember()
		u.Info("The shell is unchanged. Run `%s` any time to load ck.", app.ShellInstallHint)
		return nil
	}
	if err := a.applyShellInstall(ctx, u, plan, shell, a.installOptions("", false, plan.HasLegacy())); err != nil {
		return err
	}
	u.Info("Open a new shell, or run: %s", loadCommand(shell, plan.ShellFile))
	u.Info("Then run this command again as `ck`.")
	return nil
}
