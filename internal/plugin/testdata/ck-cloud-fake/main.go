// Command ck-cloud-fake is the plugin that the tests of internal/plugin run.
// It serves the fake cloud over gRPC.
//
// The variables below change what it serves, so one source covers every test
// case. The tests set them at build time with -ldflags -X.
package main

import (
	"os"
	"strconv"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/plugin"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/plugin/plugintest"
)

var (
	// protocol overrides the handshake version, to test a plugin built for
	// another protocol. Empty keeps the version of this ck.
	protocol = ""
	// parts is "all", or "plain" to hide the optional parts.
	parts = "all"
)

func main() {
	// The marker file proves that ck started the program. A test that expects
	// ck to refuse the program checks that the file is absent.
	if m := os.Getenv("CK_FAKE_MARKER"); m != "" {
		_ = os.WriteFile(m, []byte("started"), 0o600)
	}
	var c job.Parts = plugintest.New()
	if parts == "plain" {
		c = plugintest.Plain(c)
	}
	v := uint64(plugin.ProtocolVersion)
	if protocol != "" {
		var err error
		if v, err = strconv.ParseUint(protocol, 10, 32); err != nil {
			panic(err)
		}
	}
	plugin.ServeProtocol(c, plugintest.Version, uint(v))
}
