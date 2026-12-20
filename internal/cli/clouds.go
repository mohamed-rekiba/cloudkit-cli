package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cli/awscmd"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cli/gcpcmd"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/doctor"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/plugin"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshrun"
)

// Cloud is the view of a cloud that the root command, ck doctor, and ck sync
// share. They loop over Clouds, so no code outside this file names a cloud.
type Cloud interface {
	// Command returns the command, such as ck aws.
	Command() *cobra.Command
	// SSH returns the cloud part that ck sync uses, with the tools it needs.
	SSH() (sshrun.Reacher, []run.Tool)
	// PassThrough returns the data for the pass-through command: the tool,
	// the session variables, and the completion.
	PassThrough() app.PassThrough
	// doctor.Checker adds the checks of ck doctor and the test of a host entry.
	doctor.Checker
}

// Clouds returns the clouds of a run: the built-in ones, then one for each
// saved plugin. A new built-in cloud needs one line in builtinClouds.
func Clouds(f *app.Factory) []Cloud {
	return append(builtinClouds(f), pluginClouds(f)...)
}

// builtinClouds is the only place that names each built-in cloud. The guard
// gives each cloud the same session check.
func builtinClouds(f *app.Factory) []Cloud {
	return []Cloud{guard(f, awscmd.New(f, nil)), guard(f, gcpcmd.New(f))}
}

// builtinKeys lists the keys that a plugin may not use as its name or its
// key. A plugin with such a key would hide a command of ck.
func builtinKeys(f *app.Factory) []string {
	var keys []string
	for _, c := range builtinClouds(f) {
		keys = append(keys, c.Key())
	}
	return keys
}

// pluginClouds returns one cloud for each plugin in plugins.json. It only reads
// that file. A plugin program starts later, when a command calls its cloud,
// so every run of ck stays fast. A file that ck cannot read adds no cloud, and
// ck plugin ls shows the error.
func pluginClouds(f *app.Factory) []Cloud {
	dir, err := plugin.Dir(f.Getenv, f.GOOS())
	if err != nil {
		return nil
	}
	store := plugin.Store{Dir: dir}
	list, err := store.List(context.Background()) // ck builds the tree before any command has a context
	if err != nil {
		return nil
	}
	taken := builtinKeys(f)
	var clouds []Cloud
	for _, e := range list {
		if plugin.IsReserved(e.Name, taken...) {
			continue // a hand-edited entry must not hide a command of ck
		}
		clouds = append(clouds, plugin.NewCloud(f, store, e, taken...))
	}
	return clouds
}

// cloudOfProxy returns the key of the cloud that wrote a host entry, or "".
// The ProxyCommand is the only mark of the writer. The first cloud that claims
// it wins.
func (a *env) cloudOfProxy(proxy string) string {
	for _, c := range a.clouds {
		if c.OwnsProxy(proxy) {
			return c.Key()
		}
	}
	return ""
}
