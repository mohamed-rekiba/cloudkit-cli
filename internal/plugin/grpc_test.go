package plugin_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/plugin"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/plugin/plugintest"
)

// install does what `ck plugin add` does: it copies a built plugin into a new
// plugins folder and verifies it. It returns the store and the entry.
func install(t *testing.T, variant, name string) (plugin.Store, plugin.Entry) {
	t.Helper()
	store := plugin.Store{Dir: filepath.Join(t.TempDir(), "plugins")}
	sum, err := plugin.FileSum(t.Context(), built[variant])
	if err != nil {
		t.Fatal(err)
	}
	file, err := store.Install(t.Context(), built[variant], name, sum)
	if err != nil {
		t.Fatal(err)
	}
	e := plugin.Entry{Name: name, File: file, SHA256: sum}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	e, err = plugin.Verify(ctx, store.Dir, e)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if err := store.Save(t.Context(), e); err != nil {
		t.Fatal(err)
	}
	return store, e
}

func TestTheFakeCloudPassesRunCloudInProcess(t *testing.T) {
	t.Parallel()
	plugintest.RunCloud(t, plugintest.New())
}

func TestTheFakeCloudPassesRunCloudThroughGRPC(t *testing.T) {
	store, e := install(t, "fake", "fake")
	t.Setenv("CK_FAKE_USER", "alice") // the plugin must inherit the environment of ck
	c, closer, err := plugin.Connect(store, e)
	if err != nil {
		t.Fatal(err)
	}
	defer closer()
	plugintest.RunCloud(t, c)

	user, note, err := c.DefaultUser(false)
	if err != nil || user != "alice" || note != "from CK_FAKE_USER" {
		t.Errorf("DefaultUser = %q, %q, %v: the plugin should read the environment of ck", user, note, err)
	}
}

func TestAPluginWithNoOptionalPartHasNone(t *testing.T) {
	store, e := install(t, "plain", "fake")
	c, closer, err := plugin.Connect(store, e)
	if err != nil {
		t.Fatal(err)
	}
	defer closer()
	plugintest.RunPlainCloud(t, c)
}

func TestTheManifestHoldsWhatDescribeReturned(t *testing.T) {
	t.Parallel()
	_, e := install(t, "fake", "fake")
	if e.Version != plugintest.Version || e.Protocol != plugin.ProtocolVersion || len(e.Manifest) == 0 {
		t.Errorf("entry = version %q, protocol %d, manifest %d bytes", e.Version, e.Protocol, len(e.Manifest))
	}
}

func TestACanceledContextStopsACall(t *testing.T) {
	store, e := install(t, "fake", "fake")
	c, closer, err := plugin.Connect(store, e)
	if err != nil {
		t.Fatal(err)
	}
	defer closer()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.List(ctx, job.ListFilter{}); err == nil {
		t.Error("List with a canceled context returned no error")
	}
}

func TestLaunchDoesNotStartAProgramWithAWrongSum(t *testing.T) {
	store, e := install(t, "fake", "fake")
	marker := filepath.Join(t.TempDir(), "started")
	t.Setenv("CK_FAKE_MARKER", marker)
	e.SHA256 = "00" + e.SHA256[2:]
	_, err := plugin.Launch(store.Dir, e)
	if err == nil {
		t.Fatal("Launch ran a program with a wrong sum")
	}
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Error("the program started, though its sum did not match")
	}
}
