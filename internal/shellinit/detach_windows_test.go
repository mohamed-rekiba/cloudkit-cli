package shellinit

import "os/exec"

// detach does nothing on Windows. A shell there has no controlling terminal
// to take, so it cannot take the terminal of the person who runs go test.
func detach(*exec.Cmd) {}
