package plugin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec" // go-plugin takes an *exec.Cmd and starts the program itself. See depguard in .golangci.yml.
	"path/filepath"
	"strings"
	"time"

	"github.com/hashicorp/go-hclog"
	goplugin "github.com/hashicorp/go-plugin"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/plugin/cloudv1"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// startTimeout caps the wait for the handshake of a plugin. A plugin that
// hangs at start must not hang ck.
const startTimeout = 10 * time.Second

// Causes of a failed load. Launch wraps one of them in its error, so a caller
// can pick the cause with errors.Is.
var (
	// ErrSumMismatch means the SHA-256 of the program differs from the one in
	// plugins.json, or that one is not valid.
	ErrSumMismatch = errors.New("the SHA-256 of the program does not match plugins.json")
	// ErrProtocol means the plugin was built for another protocol version.
	ErrProtocol = errors.New("the plugin speaks another protocol")
	// ErrMissing means the plugins folder has no file of that name.
	ErrMissing = errors.New("the program is not in the plugins folder")
)

// LoadError marks a plugin that did not load, so a caller can tell it from a
// failed call of a loaded plugin. Its text names the fix.
type LoadError struct{ err error }

func (e *LoadError) Error() string { return e.err.Error() }
func (e *LoadError) Unwrap() error { return e.err }

// Process is a started plugin and its gRPC client.
type Process struct {
	client *goplugin.Client
	// RPC is the client of the cloud service that the plugin serves.
	RPC cloudv1.CloudClient
}

// Close kills the plugin program.
func (p *Process) Close() { p.client.Kill() }

// Describe fetches the description that the plugin gives of itself.
func (p *Process) Describe(ctx context.Context) (*cloudv1.DescribeResponse, error) {
	d, err := p.RPC.Describe(ctx, &cloudv1.DescribeRequest{})
	return d, clean(err)
}

// Launch starts the plugin program for a plugins.json entry. go-plugin runs
// the program only if its SHA-256 equals the saved sum, and talks to it only
// over gRPC with mutual TLS.
//
// go-plugin checks the sum and starts the program in two steps. Someone who
// can write to the plugins folder could swap the file between them. That
// person already runs programs as the same user, so the check guards against
// a file that changed by accident or in transit, not against a local
// attacker.
func Launch(dir string, e Entry) (*Process, error) {
	path := filepath.Join(dir, e.File)
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, explain(e.Name, fmt.Errorf("%w: %s", ErrMissing, path))
		}
		return nil, explain(e.Name, err)
	}
	sum, err := hex.DecodeString(e.SHA256)
	if err != nil || len(sum) != sha256.Size {
		return nil, explain(e.Name, fmt.Errorf("plugins.json holds a bad SHA-256 for the plugin: %w", ErrSumMismatch))
	}
	client := goplugin.NewClient(&goplugin.ClientConfig{
		HandshakeConfig:  handshake(ProtocolVersion),
		Plugins:          goplugin.PluginSet{pluginName: &grpcPlugin{}},
		Cmd:              exec.Command(path), //nolint:gosec // G204: the path is in the plugins folder, and SecureConfig checks the SHA-256 before go-plugin starts it
		SecureConfig:     &goplugin.SecureConfig{Checksum: sum, Hash: sha256.New()},
		AllowedProtocols: []goplugin.Protocol{goplugin.ProtocolGRPC},
		AutoMTLS:         true,
		StartTimeout:     startTimeout,
		Logger:           hclog.NewNullLogger(),
		// Drop the plugin stderr: a stray line would tear the rail that ck
		// draws.
		Stderr: io.Discard,
	})
	rpcClient, err := client.Client()
	if err != nil {
		client.Kill()
		return nil, explain(e.Name, err)
	}
	raw, err := rpcClient.Dispense(pluginName)
	if err != nil {
		client.Kill()
		return nil, explain(e.Name, err)
	}
	rpc, ok := raw.(cloudv1.CloudClient)
	if !ok {
		client.Kill()
		return nil, explain(e.Name, errors.New("the plugin did not serve the cloud service"))
	}
	return &Process{client: client, RPC: rpc}, nil
}

// explain wraps a load error with plain text and a hint. The hint names the
// command that fixes the cause. A sum or file problem means the user must
// add the plugin again, so the hint is `ck plugin rm`.
func explain(name string, err error) error {
	hint := "ck doctor"
	switch {
	case errors.Is(err, goplugin.ErrChecksumsDoNotMatch):
		err = fmt.Errorf("plugin %s: %w. The program changed after you added it. Remove it, and add the program again only if you trust it", name, ErrSumMismatch)
		hint = "ck plugin rm " + name
	case errors.Is(err, ErrSumMismatch):
		err = fmt.Errorf("plugin %s: %w", name, err)
		hint = "ck plugin rm " + name
	case errors.Is(err, ErrMissing):
		err = fmt.Errorf("plugin %s: %w. Remove the plugin, and add the program again", name, err)
		hint = "ck plugin rm " + name
	case strings.Contains(err.Error(), "incompatible API version"):
		err = fmt.Errorf("plugin %s: %w (this ck speaks protocol %d). Build the plugin against this version of ck, or install the version of ck that matches it. %v", name, ErrProtocol, ProtocolVersion, err)
	default:
		err = fmt.Errorf("plugin %s did not start: %w", name, err)
	}
	return ui.Hint(&LoadError{err}, hint)
}
