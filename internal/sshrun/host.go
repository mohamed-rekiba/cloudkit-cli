// Package sshrun reads SSH host entries and runs the `tunnel` and `sync`
// commands. A run goes through a reconnect loop, because a link to an
// instance drops often, and through a lock, so two runs never fight for one
// host or one remote path. It starts programs only through run.Runner.
package sshrun

import (
	"bufio"
	"context"
	"fmt"
	"strings"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

// Host is an SSH host entry as `ssh -G` prints it. ssh does the matching of
// Host patterns and Include lines, so Host holds what ssh would use, not what
// one file says.
type Host struct {
	Alias          string
	HostName       string
	User           string
	ProxyCommand   string
	IdentityFiles  []string
	RemoteForwards []Forward
}

// Forward is one RemoteForward: the port that opens on the instance, and the
// local target that it reaches.
type Forward struct {
	Bind   string // address on the instance. It is empty for loopback.
	Port   string
	Target string // host:port on this machine
}

// Found reports whether a host entry matches the alias. `ssh -G` never fails
// for an unknown alias: it prints the alias as the hostname. A match is a
// different hostname, or a ProxyCommand.
func (h Host) Found() bool {
	return h.HostName != h.Alias || h.ProxyCommand != ""
}

// ReadHost reads the entry for alias with `ssh -G`. It returns a Host even
// when no entry matches. Check Found.
func ReadHost(ctx context.Context, r run.Runner, alias string) (Host, error) {
	return readHost(ctx, r, alias)
}

// ReadDefaults reads what ssh gives alias with no config file. A field of
// ReadHost that equals it is a default of ssh and not a field of the entry.
// For example, ssh -G prints the name of the current user when no entry sets
// one.
func ReadDefaults(ctx context.Context, r run.Runner, alias string) (Host, error) {
	return readHost(ctx, r, alias, "-F", "none")
}

// readHost runs `ssh -G` with the extra arguments before the alias.
func readHost(ctx context.Context, r run.Runner, alias string, extra ...string) (Host, error) {
	// ssh would read an alias that starts with - as an option.
	if alias == "" || strings.HasPrefix(alias, "-") {
		return Host{}, fmt.Errorf("%q is not an SSH host name", alias)
	}
	args := append([]string{"-G"}, extra...)
	out, err := r.Output(ctx, run.Cmd{Name: "ssh", Args: append(args, alias)})
	if err != nil {
		return Host{}, fmt.Errorf("read the SSH host entry %q: %w", alias, err)
	}
	return parseHost(alias, string(out)), nil
}

// parseHost reads the output of `ssh -G`: one "key value" line for each
// option, with the key in lower case.
func parseHost(alias, out string) Host {
	h := Host{Alias: alias}
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		key, value, _ := strings.Cut(sc.Text(), " ")
		switch key {
		case "hostname":
			h.HostName = value
		case "user":
			h.User = value
		case "proxycommand":
			h.ProxyCommand = value
		case "identityfile":
			h.IdentityFiles = append(h.IdentityFiles, value)
		case "remoteforward":
			h.RemoteForwards = append(h.RemoteForwards, parseForward(value))
		}
	}
	return h
}

// parseForward reads "[bind]:port [host]:port" or "port [host]:port". ssh
// puts square brackets around an IPv6 address, and they go.
func parseForward(value string) Forward {
	listen, target, _ := strings.Cut(value, " ")
	listen = strings.NewReplacer("[", "", "]", "").Replace(listen)
	target = strings.NewReplacer("[", "", "]", "").Replace(target)
	f := Forward{Port: listen, Target: target}
	if i := strings.LastIndex(listen, ":"); i >= 0 {
		f.Bind, f.Port = listen[:i], listen[i+1:]
	}
	return f
}

// ProxyFlag returns the value of flag in a ProxyCommand, such as "--profile"
// or "--zone". It reads the forms "--flag value" and "--flag=value", and
// drops quotes. It returns "" when the flag is not there. A host entry holds
// the profile and the zone only in its ProxyCommand, so this is how the
// caller learns them.
func ProxyFlag(proxy, flag string) string {
	fields := strings.Fields(proxy)
	for i, f := range fields {
		var v string
		switch {
		case f == flag && i+1 < len(fields):
			v = fields[i+1]
		case strings.HasPrefix(f, flag+"="):
			v = strings.TrimPrefix(f, flag+"=")
		default:
			continue
		}
		return strings.Trim(v, `"'`)
	}
	return ""
}
