// Package plugin adds a cloud to ck from a separate program. The program
// answers the cloud part interfaces of package job over gRPC, through
// hashicorp/go-plugin. ck still draws the sessions, pick lists, progress,
// JSON, and help, so a plugin only has to talk to its cloud.
//
// Trust rule: ck starts a plugin only when the SHA-256 of the program equals
// the sum that `ck plugin add` saved in plugins.json. go-plugin makes the
// check through its SecureConfig.
package plugin

import (
	"context"

	goplugin "github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/plugin/cloudv1"
)

// ProtocolVersion numbers the protocol in cloud.proto and feeds the go-plugin
// handshake. Raise it when a plugin built for the old number could not read
// the new messages.
const ProtocolVersion = 1

// Prefix starts the file name of every plugin program: ck-cloud-<name>.
const Prefix = "ck-cloud-"

// pluginName is the map key of the cloud service in the go-plugin set.
const pluginName = "cloud"

// handshake builds the go-plugin handshake for a protocol version. The cookie
// only warns a person who starts the program by hand that it is a plugin. It
// protects nothing: the SHA-256 check does that.
func handshake(version uint) goplugin.HandshakeConfig {
	return goplugin.HandshakeConfig{
		ProtocolVersion:  version,
		MagicCookieKey:   "CK_CLOUD_PLUGIN",
		MagicCookieValue: "a-ck-cloud-plugin-serves-the-cloud-parts-of-ck",
	}
}

// grpcPlugin hooks the cloud service into go-plugin. Only the plugin side
// sets srv, because the ck side needs just a client.
type grpcPlugin struct {
	goplugin.NetRPCUnsupportedPlugin
	srv *server
}

func (p *grpcPlugin) GRPCServer(_ *goplugin.GRPCBroker, s *grpc.Server) error {
	cloudv1.RegisterCloudServer(s, p.srv)
	return nil
}

func (p *grpcPlugin) GRPCClient(_ context.Context, _ *goplugin.GRPCBroker, c *grpc.ClientConn) (any, error) {
	return cloudv1.NewCloudClient(c), nil
}
