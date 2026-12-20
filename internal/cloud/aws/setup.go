package aws

import (
	"strconv"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshsetup"
)

// EntryParams holds the input of HostEntry.
type EntryParams struct {
	Host     string // the alias that the user types after `ssh`
	Instance string // the instance ID, which SSH uses as the HostName
	User     string // the OS user on the instance
	// Tunnel adds a RemoteForward, so Port on the instance reaches the same
	// port on this machine.
	Tunnel bool
	Port   int
	// Target sets the --profile and --region flags of the ProxyCommand. An
	// empty field leaves its flag out.
	Target Target
}

// HostEntry builds the host entry of an EC2 instance. The ProxyCommand runs
// `ck aws ec2 proxy`, which pushes the key and opens the SSM session, so the
// instance needs no open port. The tokens %h, %p, and %r stay in the text:
// ssh fills them when it connects.
func HostEntry(p EntryParams) sshsetup.Entry {
	key := sshsetup.KeyRef(p.Host)
	opts := []sshsetup.Option{
		{Key: "HostName", Value: p.Instance},
		{Key: "User", Value: p.User},
		{Key: "IdentityFile", Value: key},
	}
	if p.Tunnel {
		port := strconv.Itoa(p.Port)
		opts = append(opts, sshsetup.Option{Key: "RemoteForward", Value: "0.0.0.0:" + port + " localhost:" + port})
	}
	proxy := "ck aws ec2 proxy %h %p --user %r --key " + key + ".pub"
	if p.Target.Profile != "" {
		proxy += " --profile " + p.Target.Profile
	}
	if p.Target.Region != "" {
		proxy += " --region " + p.Target.Region
	}
	opts = append(opts,
		sshsetup.Option{Key: "ServerAliveInterval", Value: "30"},
		sshsetup.Option{Key: "ExitOnForwardFailure", Value: "yes"},
		sshsetup.Option{Key: "ProxyCommand", Value: proxy},
	)
	return sshsetup.Entry{Host: p.Host, Options: opts}
}
