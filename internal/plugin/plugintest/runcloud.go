package plugintest

import (
	"context"
	"reflect"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job/jobtest"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshrun"
)

// RunCloud runs jobtest.RunCloud, then compares each method of c with the
// answer that the fake gives. The fake passes in process. The plugin client
// must pass too, and that proves the protocol carries every part. c must
// have both optional parts.
func RunCloud(t *testing.T, c job.Parts) {
	t.Helper()
	jobtest.RunCloud(t, c)
	ctx := context.Background()
	eq := func(what string, got, want any) {
		t.Helper()
		if !equal(got, want) {
			t.Errorf("%s = %#v, want %#v", what, got, want)
		}
	}
	noErr := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	all := Instances()

	// Info and flags: every field must survive the trip.
	info := c.Info()
	eq("Info.Key", info.Key, "fake")
	eq("Info.Path", info.Path, "ck fake vm")
	eq("Info.Tools", info.Tools, New().Info().Tools)
	eq("Info.Text", info.Text, New().Info().Text)
	eq("Info.CompleteIDs", info.CompleteIDs, true)
	fl, ok := c.(job.Flagger)
	if !ok {
		t.Fatal("the cloud has no Flagger")
	}
	eq("Flags", fl.Flags(), New().Flags())

	// Find has three cases: no match, two matches, and one match.
	none, err := c.Find(ctx, "nope")
	noErr("Find(nope)", err)
	eq("Find with no match", len(none), 0)
	twin, err := c.Find(ctx, "twin")
	noErr("Find(twin)", err)
	eq("Find with two matches", twin, []job.Instance{all[3], all[4]})
	one, err := c.Find(ctx, "i-0003")
	noErr("Find(i-0003)", err)
	eq("Find with one match", one, []job.Instance{all[2]})
	if _, err := c.Find(ctx, "boom"); err == nil || err.Error() != "the fake cloud says boom" {
		t.Errorf("Find(boom) error = %v, want the message of the cloud", err)
	}
	list, err := c.List(ctx, job.ListFilter{})
	noErr("List", err)
	eq("List", list, all)
	running, err := c.List(ctx, job.ListFilter{State: "running"})
	noErr("List(running)", err)
	eq("List(running)", len(running), 3)
	prod, err := c.List(ctx, job.ListFilter{State: "running", Opts: job.Values{"env": {"prod"}}})
	noErr("List(running, env=prod)", err)
	eq("List(running, env=prod)", prod, []job.Instance{all[0], all[2]})
	eq("Place", c.Place(), "fake-account · fake-region-1")

	// Power with and without wait.
	stopped := all[1]
	ch, err := c.Power(ctx, stopped, job.ActionStart, false)
	noErr("Power(start)", err)
	eq("Power without wait", [2]job.State{ch.Previous, ch.Current}, [2]job.State{job.StateStopped, job.StatePending})
	eq("Power note", ch.Note, "fake start")
	eq("Power fields", ch.Fields, []job.ChangeField{
		{Key: "id", Header: "ID", Value: "i-0002"}, {Key: "waited", Header: "WAITED", Value: false},
		{Key: "count", Header: "COUNT", Value: int64(3)}, {Key: "ratio", Header: "RATIO", Value: 0.5},
	})
	eq("Waits(start, false)", c.Waits(job.ActionStart, false), false)
	ch, err = c.Power(ctx, stopped, job.ActionStart, true)
	noErr("Power(start, wait)", err)
	eq("Power with wait", ch.Current, job.StateRunning)
	eq("Waits(start, true)", c.Waits(job.ActionStart, true), true)

	// Shell and port forward commands.
	sh, err := c.Shell(all[0], "uptime", job.Values{"jump": {"true"}})
	noErr("Shell", err)
	eq("Shell", sh, job.Command{Tool: "fakeshell", Args: []string{"i-0001", "--", "uptime", "--jump"}})
	if _, err := c.Shell(stopped, "", nil); err == nil || err.Error() != "i-0002 is stopped" {
		t.Errorf("Shell on a stopped instance: error = %v", err)
	}
	dest, err := c.Destination(ctx, job.Forward{Remote: 5432, Opts: job.Values{"hops": {"2"}}})
	noErr("Destination", err)
	eq("Destination", dest, job.Forward{Remote: 5432, Local: 5432, Host: "db.internal", Opts: job.Values{"hops": {"2"}}})
	fc, err := c.ForwardCommand(all[0], dest)
	noErr("ForwardCommand", err)
	eq("ForwardCommand", fc, job.Command{Tool: "fakeforward", Args: []string{"i-0001", "db.internal:5432->5432"}})
	noErr("Login", c.Login(ctx))

	// The cloud part of tunnel and sync.
	s := c.SSH()
	noErr("CheckHost", s.CheckHost(sshrun.Host{HostName: "i-0001"}))
	if err := s.CheckHost(sshrun.Host{HostName: "web"}); err == nil || err.Error() != `"web" is not a fake instance ID` {
		t.Errorf("CheckHost(web) error = %v", err)
	}
	noErr("CheckCredentials", s.CheckCredentials(ctx, sshrun.Host{Alias: "good"}))
	if err := s.CheckCredentials(ctx, sshrun.Host{Alias: "bad"}); err == nil || err.Error() != "the fake credentials expired" {
		t.Errorf("CheckCredentials(bad) error = %v", err)
	}
	host := sshrun.Host{
		Alias: "private", HostName: "i-0001", User: "me", ProxyCommand: "ck fake vm proxy %h %p", IdentityFiles: []string{"/k"},
		RemoteForwards: []sshrun.Forward{{Bind: "0.0.0.0", Port: "8080", Target: "localhost:8080"}},
	}
	ip, err := s.LookupIP(ctx, host)
	noErr("LookupIP", err)
	eq("LookupIP", ip, sshrun.IP{Address: "203.0.113.7", Private: true})
	addr, err := s.Addresses(ctx, host)
	noErr("Addresses", err)
	eq("Addresses", addr, sshrun.Addresses{Private: "10.0.0.5", Public: "203.0.113.7"})
	noErr("PushKey", s.PushKey(ctx, host, "me", "ssh-ed25519 AAAA"))
	if err := s.PushKey(ctx, host, "", "k"); err == nil || err.Error() != "no user for the key" {
		t.Errorf("PushKey with no user: error = %v", err)
	}
	eq("KeyFile", s.KeyFile(), "/keys/fake")

	// Defaults for a host entry.
	eq("DefaultHost(tunnel)", c.DefaultHost(true), "fake-tunnel")
	eq("DefaultHost", c.DefaultHost(false), "fake")
	user, note, err := c.DefaultUser(true)
	noErr("DefaultUser(tunnel)", err)
	eq("DefaultUser(tunnel)", []string{user, note}, []string{"tunnel", ""})
	plan, err := c.HostPlan(ctx, all[0], job.HostParams{Host: "my-host", User: "me", Tunnel: true, Port: 22})
	noErr("HostPlan", err)
	eq("HostPlan", plan, newHostPlan())

	// The optional parts, which Describe reports with two flags.
	p, ok := c.(job.Preparer)
	if !ok {
		t.Fatal("the cloud has no Preparer, and Describe says it has")
	}
	script, err := p.Script(job.PrepareParams{User: "tunnel", Port: 8080})
	noErr("Script", err)
	eq("Script", script, "echo prepare tunnel 8080")
	setup, err := p.Prepare(ctx, all[0], job.PrepareParams{User: "tunnel", Port: 8080})
	noErr("Prepare", err)
	eq("Setup", []any{setup.Script, setup.Plan, setup.Place, setup.Policy},
		[]any{"echo prepare tunnel 8080", []string{"make user tunnel", "open port"}, "fake-region-1", `{"fake":"policy"}`})
	stdout, stderr, err := setup.Run(ctx)
	noErr("Setup.Run", err)
	eq("Setup.Run", []string{stdout, stderr}, []string{"ran on i-0001", "a warning"})
	px, ok := c.(job.Proxier)
	if !ok {
		t.Fatal("the cloud has no Proxier, and Describe says it has")
	}
	cmd, err := px.Proxy(ctx, "i-0001", "22", "me", "ssh-ed25519 AAAA")
	noErr("Proxy", err)
	eq("Proxy", cmd, job.Command{Tool: "fakeproxy", Args: []string{"i-0001", "22", "me"}})
	noErr("CheckProxy", px.CheckProxy("i-0001", "22"))
	if err := px.CheckProxy("i-0001", ""); err == nil || err.Error() != "the port is empty" {
		t.Errorf("CheckProxy with no port: error = %v", err)
	}
}

// RunPlainCloud checks that a cloud without optional parts shows none to a
// type assertion, and still passes the required checks.
func RunPlainCloud(t *testing.T, c job.Parts) {
	t.Helper()
	if _, ok := c.(job.Preparer); ok {
		t.Error("the cloud has a Preparer, and the plugin serves none")
	}
	if _, ok := c.(job.Proxier); ok {
		t.Error("the cloud has a Proxier, and the plugin serves none")
	}
	list, err := c.List(context.Background(), job.ListFilter{})
	if err != nil || len(list) != len(Instances()) {
		t.Errorf("List = %d instances, %v", len(list), err)
	}
}

func newHostPlan() job.HostPlan {
	p, _ := New().HostPlan(context.Background(), Instances()[0], job.HostParams{Host: "my-host", User: "me", Tunnel: true, Port: 22})
	return p
}

func equal(got, want any) bool { return reflect.DeepEqual(got, want) }
