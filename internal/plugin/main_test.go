package plugin_test

import (
	"fmt"
	"os"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/plugin/plugintest"
)

// built maps a variant name to the path of its test plugin. TestMain fills it
// once, because each build costs a few seconds.
var built = map[string]string{}

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "ck-plugin-test")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return
	}
	defer func() { _ = os.RemoveAll(dir) }()
	variants := map[string][]string{
		"fake":  nil,
		"plain": {"main.parts=plain"},
		"old":   {"main.protocol=2"},
	}
	for name, vars := range variants {
		path, err := plugintest.Build(dir, name, vars...)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return
		}
		built[name] = path
	}
	m.Run()
}
