package gcp

import (
	"strconv"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshsetup"
)

// KeyRef is the path of the key that `gcloud compute ssh` makes. The path
// keeps the ~ because ssh expands it on every OS, so the host entry works on
// Windows as well.
const KeyRef = "~/.ssh/google_compute_engine"

// EntryParams holds the input of HostEntry, which is the host entry that
// `ck gcp gce host add` writes.
type EntryParams struct {
	Host     string // The name after Host: what the user types after ssh.
	Instance string // The instance name, used as the HostName.
	User     string // The login name on the instance.
	// Tunnel adds a RemoteForward: Port on the instance reaches Port on this
	// machine.
	Tunnel  bool
	Port    int
	Project string
	Zone    string
}

// HostEntry builds the host entry of a Compute Engine instance. The
// ProxyCommand opens the IAP connection to port 22. It runs gcloud directly,
// with no sh -c, so the same entry works on Windows.
func HostEntry(p EntryParams) sshsetup.Entry {
	opts := []sshsetup.Option{
		{Key: "HostName", Value: p.Instance},
		{Key: "User", Value: p.User},
		{Key: "IdentityFile", Value: KeyRef},
	}
	if p.Tunnel {
		port := strconv.Itoa(p.Port)
		opts = append(opts, sshsetup.Option{Key: "RemoteForward", Value: "0.0.0.0:" + port + " localhost:" + port})
	}
	proxy := "gcloud compute start-iap-tunnel %h 22 --listen-on-stdin --zone " + p.Zone + " --project " + p.Project
	opts = append(opts,
		sshsetup.Option{Key: "ServerAliveInterval", Value: "30"},
		sshsetup.Option{Key: "ExitOnForwardFailure", Value: "yes"},
		sshsetup.Option{Key: "ProxyCommand", Value: proxy},
	)
	return sshsetup.Entry{Host: p.Host, Options: opts}
}
