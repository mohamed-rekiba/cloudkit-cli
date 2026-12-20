package gcp

import "strconv"

// IAPTunnelArgs builds the gcloud call of `ck gcp gce port-forward`. The call
// opens localhost:<local> and reaches the remote port through IAP. The
// instance needs no public address.
func (g *GCloud) IAPTunnelArgs(instance, zone string, remote, local int) []string {
	return g.args("compute", "start-iap-tunnel", instance, strconv.Itoa(remote),
		"--local-host-port=localhost:"+strconv.Itoa(local), "--zone", zone)
}
