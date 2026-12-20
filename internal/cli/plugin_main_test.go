package cli

import (
	"fmt"
	"os"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/plugin/plugintest"
)

// pluginPrograms maps a name to the test plugin that TestMain built.
var pluginPrograms = map[string]string{}

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "ck-cli-test")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return
	}
	defer func() { _ = os.RemoveAll(dir) }()
	for name, vars := range map[string][]string{"fake": nil, "old": {"main.protocol=2"}} {
		path, err := plugintest.Build(dir, name, vars...)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return
		}
		pluginPrograms[name] = path
	}
	m.Run()
}
