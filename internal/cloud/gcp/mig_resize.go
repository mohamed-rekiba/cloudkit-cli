package gcp

import (
	"fmt"
	"strconv"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

// ParseSize turns the size argument of `ck gcp mig resize` into a number. Zero
// is valid, because a group can scale to nothing. A sign or a decimal point is
// not.
func ParseSize(s string) (int, error) {
	n, err := strconv.ParseUint(s, 10, 31)
	if err != nil {
		return 0, fmt.Errorf("%q is not a size. Use a whole number, zero or more", s)
	}
	return int(n), nil
}

// ResizeCmd is the gcloud call that sets the target size of the group.
// gcloud returns when the group accepts the size. The group then adds or
// removes instances in the background.
func (g *GCloud) ResizeCmd(grp Group, size int) run.Cmd {
	return g.cmd(append([]string{"compute", "instance-groups", "managed", "resize", grp.Name, "--size", strconv.Itoa(size)}, grp.flags()...)...)
}
