package run

import (
	"errors"
	"fmt"
	"runtime"
)

// Tool is a system tool that `ck` runs. Hint tells the user how to install it.
type Tool struct {
	Name string
	Hint string
}

// The system tools that `ck` runs. Need names the missing ones with Hint.
var (
	AWS                  = Tool{"aws", "Install AWS CLI v2: https://docs.aws.amazon.com/cli/latest/userguide/getting-started-install.html"}
	GCloud               = Tool{"gcloud", "Install the Google Cloud CLI: https://cloud.google.com/sdk/docs/install"}
	SSH                  = Tool{"ssh", "Install OpenSSH: brew install openssh, or apt install openssh-client"}
	SSHAdd               = Tool{"ssh-add", "Install OpenSSH: brew install openssh, or apt install openssh-client"}
	SSHKeygen            = Tool{"ssh-keygen", "Install OpenSSH: brew install openssh, or apt install openssh-client"}
	Rsync                = Tool{"rsync", rsyncHint(runtime.GOOS)}
	SessionManagerPlugin = Tool{"session-manager-plugin", "Install the Session Manager plugin: brew install --cask session-manager-plugin, or see https://docs.aws.amazon.com/systems-manager/latest/userguide/session-manager-working-with-install-plugin.html"}
)

// rsyncHint says how to get rsync. Windows has no rsync and no package
// manager that all users have, so the hint names the two ways out: WSL, or an
// rsync port. goos is a parameter so a test can check both texts.
func rsyncHint(goos string) string {
	if goos == "windows" {
		return "Windows has no rsync. Run ck from WSL, or install an rsync port for Windows, such as the one in MSYS2 or cwRsync, and put it on PATH"
	}
	return "Install rsync: brew install rsync, or apt install rsync"
}

// Looker finds a tool on PATH. Every Runner is a Looker, and a test can pass
// a smaller fake.
type Looker interface {
	LookPath(name string) (string, error)
}

// Need checks that each tool is on PATH. It checks all of them, so the error
// names every missing tool with its hint, and the user fixes it in one go.
func Need(l Looker, tools ...Tool) error {
	var errs []error
	for _, t := range tools {
		if _, err := l.LookPath(t.Name); err != nil {
			errs = append(errs, fmt.Errorf("%s is not installed. %s", t.Name, t.Hint))
		}
	}
	return errors.Join(errs...)
}
