package plugin_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/app/apptest"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job/jobtest"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/plugin"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshrun"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

func fakeRoot(t *testing.T, store plugin.Store, e plugin.Entry) *cobra.Command {
	t.Helper()
	root, _ := apptest.Root(app.Deps{}, func(f *app.Factory) *cobra.Command { return plugin.NewCloud(f, store, e).Command() })
	return root
}

func runFake(t *testing.T, store plugin.Store, e plugin.Entry, args ...string) (int, string, string) {
	t.Helper()
	return apptest.Run(t, app.Deps{}, func(f *app.Factory) *cobra.Command { return plugin.NewCloud(f, store, e).Command() }, args...)
}

// factory builds a Factory with the same timeout that the root command sets.
func factory() *app.Factory {
	f := app.New(app.Deps{Runner: &run.Fake{}})
	f.G.Timeout = 30 * time.Second
	return f
}

func TestAPluginCloudGetsTheSharedJobs(t *testing.T) {
	store, e := install(t, "fake", "fake")

	code, out, errOut := runFake(t, store, e, "fake", "vm", "ls", "-o", "json")
	if code != 0 {
		t.Fatalf("ls: exit %d: %s", code, errOut)
	}
	var list []map[string]any
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		t.Fatalf("ls -o json: %v\n%s", err, out)
	}
	if len(list) != 5 || list[0]["cloud"] != "fake" || list[0]["id"] != "i-0001" || list[0]["state"] != "running" {
		t.Errorf("ls -o json = %v", list)
	}

	// A flag that the plugin declares must arrive at the plugin.
	code, out, errOut = runFake(t, store, e, "fake", "vm", "ls", "--env", "prod", "-o", "json")
	if code != 0 {
		t.Fatalf("ls --env: exit %d: %s", code, errOut)
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil || len(list) != 2 {
		t.Errorf("ls --env prod = %d instances, %v", len(list), err)
	}

	// The power command calls the cloud part and prints the change.
	code, out, errOut = runFake(t, store, e, "fake", "vm", "stop", "web-1", "--yes", "-o", "json")
	if code != 0 {
		t.Fatalf("stop: exit %d: %s", code, errOut)
	}
	if !strings.Contains(out, `"id": "i-0001"`) || !strings.Contains(out, `"waited": false`) {
		t.Errorf("stop -o json = %s", out)
	}

	// The user must read the error text of the plugin without a gRPC wrapper.
	code, _, errOut = runFake(t, store, e, "fake", "vm", "stop", "boom", "--yes")
	if code == 0 || !strings.Contains(errOut, "the fake cloud says boom") {
		t.Errorf("stop boom: exit %d, stderr %q", code, errOut)
	}
}

func TestAPluginCloudFollowsTheCommandContract(t *testing.T) {
	store, e := install(t, "fake", "fake")
	root := fakeRoot(t, store, e)
	jobtest.Run(t, root, jobtest.ContractRules(), nil)
	for _, hint := range []string{"ck fake vm ls", "ck fake vm start"} {
		if err := jobtest.HintNamesACommand(root, hint); err != nil {
			t.Error(err)
		}
	}
}

func TestAPluginWithOptionalPartsGetsPrepareAndProxy(t *testing.T) {
	store, e := install(t, "fake", "fake")
	root := fakeRoot(t, store, e)
	for _, path := range [][]string{{"fake", "vm", "prepare"}, {"fake", "vm", "proxy"}} {
		if c, _, err := root.Find(path); err != nil || c.Name() != path[2] {
			t.Errorf("no command %v: %v", path, err)
		}
	}
	store, e = install(t, "plain", "fake")
	root = fakeRoot(t, store, e)
	for _, path := range [][]string{{"fake", "vm", "prepare"}, {"fake", "vm", "proxy"}} {
		if c, _, _ := root.Find(path); c != nil && c.Name() == path[2] {
			t.Errorf("a plugin with no optional part has the command %v", path)
		}
	}
}

func TestDoctorChecksOfAPluginCloud(t *testing.T) {
	store, e := install(t, "fake", "fake")
	c := plugin.NewCloud(factory(), store, e)
	ctx := context.Background()

	if c.Key() != "fake" || c.Label() != "FAKE fakenet" {
		t.Errorf("Key, Label = %q, %q", c.Key(), c.Label())
	}
	rows := c.Tools(ctx)
	if len(rows) != 1 || rows[0].Check != "plugin fake" || rows[0].Result != ui.ResultOK || !strings.Contains(rows[0].Detail, "0.1.0 · protocol 1") {
		t.Errorf("Tools = %+v", rows)
	}
	if got := c.Credentials(ctx, nil); len(got) != 1 || got[0].Result != ui.ResultOK || got[0].Cloud != "FAKE" {
		t.Errorf("Credentials = %+v", got)
	}
	got := c.Credentials(ctx, &sshrun.Host{Alias: "bad"})
	if len(got) != 1 || got[0].Result != ui.ResultFail || !strings.Contains(got[0].Detail, "the fake credentials expired") {
		t.Errorf("Credentials with a bad host = %+v", got)
	}
	if p := c.HostNameProblem("i-0001"); p != "" {
		t.Errorf("HostNameProblem(i-0001) = %q", p)
	}
	if p := c.HostNameProblem("web"); p != "web is not a fake instance ID" {
		t.Errorf("HostNameProblem(web) = %q", p)
	}
	cloud, tools := c.SSH()
	if err := cloud.CheckHost(sshrun.Host{HostName: "web"}); err == nil || len(tools) != 1 || tools[0].Name != "fakecli" {
		t.Errorf("SSH: %v, %v", err, tools)
	}
}

func TestDoctorListsAPluginThatDoesNotLoad(t *testing.T) {
	store, e := install(t, "fake", "fake")
	if err := os.WriteFile(filepath.Join(store.Dir, e.File), []byte("not the program"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := plugin.NewCloud(factory(), store, e)
	ctx := context.Background()

	rows := c.Tools(ctx)
	if len(rows) != 1 || rows[0].Result != ui.ResultFail || rows[0].Hint != "ck plugin rm fake" || !strings.Contains(rows[0].Detail, "does not match plugins.json") {
		t.Errorf("Tools = %+v", rows)
	}
	if got := c.Credentials(ctx, nil); len(got) != 0 {
		t.Errorf("Credentials of a plugin that does not load = %+v: the Tools row says it", got)
	}
	// A sum mismatch must keep the command and make it fail with the fix.
	code, _, errOut := runFake(t, store, e, "fake", "vm", "ls")
	if code == 0 || !strings.Contains(errOut, "does not match plugins.json") || !strings.Contains(errOut, "ck plugin rm fake") {
		t.Errorf("ls: exit %d, stderr %q", code, errOut)
	}
}

func TestACloudWithNoManifestNamesTheFix(t *testing.T) {
	t.Parallel()
	store := plugin.Store{Dir: t.TempDir()}
	e := plugin.Entry{Name: "fake", File: "ck-cloud-fake", SHA256: strings.Repeat("ab", 32)}
	code, _, errOut := runFake(t, store, e, "fake", "ls")
	if code == 0 || !strings.Contains(errOut, "has no description of the plugin") || !strings.Contains(errOut, "ck plugin rm fake") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
	rows := plugin.NewCloud(factory(), store, e).Tools(context.Background())
	if len(rows) != 1 || rows[0].Result != ui.ResultFail {
		t.Errorf("Tools = %+v", rows)
	}
}
