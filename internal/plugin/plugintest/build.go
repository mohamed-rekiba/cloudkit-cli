package plugintest

import (
	"errors"
	"fmt"
	"os"
	"os/exec" // builds the test plugin with the go tool. See depguard in .golangci.yml.
	"path/filepath"
	"runtime"
)

// Build compiles the test plugin (internal/plugin/testdata/ck-cloud-fake) to
// dir/ck-cloud-<name> and returns the path. Each entry of vars is the text
// after -X, such as "main.parts=plain", so one source gives many variants.
// Call it from TestMain: a build takes a few seconds.
func Build(dir, name string, vars ...string) (string, error) {
	_, self, _, ok := runtime.Caller(0)
	if !ok {
		return "", errors.New("cannot find the source of the test plugin")
	}
	src := filepath.Join(filepath.Dir(self), "..", "testdata", "ck-cloud-fake")
	file := "ck-cloud-" + name
	if runtime.GOOS == "windows" {
		file += ".exe"
	}
	out := filepath.Join(dir, file)
	args := []string{"build", "-o", out}
	for _, v := range vars {
		args = append(args, "-ldflags", "-X "+v)
	}
	args = append(args, src)
	cmd := exec.Command("go", args...) //nolint:gosec // G204: the arguments are fixed by the tests
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("go build of the test plugin: %w\n%s", err, b)
	}
	return out, nil
}
