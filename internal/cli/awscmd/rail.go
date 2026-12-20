package awscmd

import (
	"strings"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// open starts the rail of a command under the AWS badge. args join into the
// title text, after the title.
func (a *env) open(u *ui.UI, title string, args ...string) {
	app.OpenRail(u, "AWS", title, strings.Join(args, " "))
}
