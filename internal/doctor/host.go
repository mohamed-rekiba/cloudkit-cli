package doctor

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshrun"
)

// Checker is what the checks need from one cloud: its key, how to tell its
// host entries, and its own checks. Each cloud part implements it.
type Checker interface {
	// Key names the cloud, such as "aws". It is the badge on a screen.
	Key() string
	// OwnsProxy says whether this cloud wrote the ProxyCommand. Doctor uses it
	// to pick the cloud that checks a host entry.
	OwnsProxy(proxy string) bool
	// Label names the way in, such as "AWS SSM". Error messages show it.
	Label() string
	// HostNameProblem explains why the HostName does not fit this cloud. It
	// returns "" when the name is fine.
	HostNameProblem(name string) string
	// Tools checks the tools that only this cloud needs. `ck doctor` runs it
	// every time.
	Tools(ctx context.Context) []Check
	// Credentials checks the sign-in. Without a host it checks the default
	// target. A bad sign-in only warns there, because the user may not use
	// this cloud. With a host entry it checks the target of that entry. The
	// entry needs the sign-in, so a bad one fails.
	Credentials(ctx context.Context, host *sshrun.Host) []Check
}

// HostChecks checks one host entry: its fields, the credentials of its cloud,
// and with remote, rsync on the instance. alias is the Host name. clouds
// lists the clouds that can own the entry.
func HostChecks(ctx context.Context, f *app.Factory, alias string, remote bool, clouds []Checker) []Check {
	r := f.Runner()
	name := func(field string) string { return alias + ": " + field }
	sctx, cancel := f.Short(ctx)
	defer cancel()
	h, err := sshrun.ReadHost(sctx, r, alias)
	if err != nil {
		return []Check{Fail(name("entry"), err.Error())}
	}
	if !h.Found() {
		return []Check{Fail(name("entry"), fmt.Sprintf("no entry for %q in ~/.ssh/config. See the SSH host entry samples in the README.", alias))}
	}
	defaults, err := sshrun.ReadDefaults(sctx, r, alias)
	if err != nil {
		return []Check{Fail(name("entry"), err.Error())}
	}

	var cloud Checker
	var labels []string
	for _, c := range clouds {
		labels = append(labels, c.Label())
		if c.OwnsProxy(h.ProxyCommand) {
			cloud = c
		}
	}
	var checks []Check

	switch {
	case cloud != nil:
		checks = append(checks, OK(name("ProxyCommand"), cloud.Label()))
	case h.ProxyCommand == "":
		checks = append(checks, Fail(name("ProxyCommand"), "missing. Add a ProxyCommand for one of: "+strings.Join(labels, ", ")+". See the SSH host entry samples in the README."))
	default:
		checks = append(checks, Fail(name("ProxyCommand"), "the command reaches none of: "+strings.Join(labels, ", ")))
	}

	switch {
	case h.HostName == alias:
		checks = append(checks, Fail(name("HostName"), "missing. Set it to the name of the instance."))
	case cloud != nil && cloud.HostNameProblem(h.HostName) != "":
		checks = append(checks, Fail(name("HostName"), cloud.HostNameProblem(h.HostName)))
	default:
		checks = append(checks, OK(name("HostName"), h.HostName))
	}

	if h.User == defaults.User {
		checks = append(checks, Fail(name("User"), "missing. Set the OS user on the instance."))
	} else {
		checks = append(checks, OK(name("User"), h.User))
	}

	if slices.Equal(h.IdentityFiles, defaults.IdentityFiles) {
		checks = append(checks, Fail(name("IdentityFile"), "missing. Set the key that the instance accepts."))
	} else {
		checks = append(checks, OK(name("IdentityFile"), strings.Join(h.IdentityFiles, ", ")))
	}

	if len(h.RemoteForwards) == 0 {
		checks = append(checks, Warn(name("RemoteForward"), "none. A tunnel needs one; a sync does not."))
	} else {
		fwd := h.RemoteForwards[0]
		checks = append(checks, OK(name("RemoteForward"), fmt.Sprintf("instance port %s -> %s", fwd.Port, fwd.Target)))
	}

	if cloud != nil {
		checks = append(checks, cloud.Credentials(ctx, &h)...)
	}
	if remote {
		checks = append(checks, remoteRsyncCheck(ctx, f, r, alias))
	}
	return checks
}

// remoteRsyncCheck runs `command -v rsync` on the instance over ssh. ssh
// exits with 255 when it fails itself, so that code means no answer about
// rsync. Any other code but 0 means that rsync is missing.
func remoteRsyncCheck(ctx context.Context, f *app.Factory, r run.Runner, alias string) Check {
	const name = "rsync on the instance"
	ctx, cancel := f.Short(ctx)
	defer cancel()
	_, err := r.Output(ctx, run.Cmd{Name: "ssh", Args: []string{
		"-o", "BatchMode=yes", "-o", "ConnectTimeout=20", "-o", "ClearAllForwardings=yes",
		alias, "command -v rsync",
	}})
	switch code := run.ExitCode(err); code {
	case 0:
		return OK(name, "found")
	case 255:
		return Fail(name, fmt.Sprintf("ssh to %s failed: %v", alias, err))
	default:
		return Fail(name, "rsync is not on the instance. Install it there, for example: sudo dnf install -y rsync")
	}
}
