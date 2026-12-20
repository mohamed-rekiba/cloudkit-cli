//go:build unix

package shellinit

import (
	"os/exec"
	"syscall"
)

// detach starts the shell in a new session, with no controlling terminal. An
// interactive shell takes the terminal for job control, even when its stdin
// is a pipe. It then leaves the terminal of the person who runs go test with
// another foreground group, and their own shell stops or exits.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
