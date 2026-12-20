// Package plugintest gives tests a fake cloud and a conformance check. The
// same check runs on the fake in process and on the plugin client over gRPC,
// so a difference between the two shows a hole in the protocol. The test
// program in internal/plugin/testdata serves the fake.
package plugintest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshrun"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshsetup"
)

// Version is the version string that the fake plugin gives to ck.
const Version = "0.1.0"

// Created is one fixed time for all instances, so tests compare exact values.
var Created = time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)

// Instances returns the data of the fake cloud. Two instances share the name
// "twin", to test a lookup that finds more than one match.
func Instances() []job.Instance {
	mk := func(name, id string, st job.State, zone, env string) job.Instance {
		return job.Instance{
			Cloud: "fake", Name: name, ID: id, State: st, Type: "small", PrivateIP: "10.0.0.1", PublicIP: "203.0.113.7",
			Zone: zone, Created: Created, Labels: map[string]string{"env": env},
		}
	}
	return []job.Instance{
		mk("web-1", "i-0001", job.StateRunning, "zone-a", "prod"),
		mk("web-2", "i-0002", job.StateStopped, "zone-a", "dev"),
		mk("db", "i-0003", job.StateRunning, "zone-b", "prod"),
		mk("twin", "i-0004", job.StateRunning, "zone-a", "dev"),
		mk("twin", "i-0005", job.StateStopped, "zone-b", "dev"),
	}
}

// Fake is a cloud that has every part, the optional ones too.
type Fake struct{}

// New returns a fake cloud.
func New() *Fake { return &Fake{} }

// Plain wraps c so that a type assertion finds no optional part. It keeps
// Flagger, which is not part of the opt-in check that Describe reports.
func Plain(c job.Parts) job.Parts {
	return struct {
		job.Parts
		job.Flagger
	}{c, c.(job.Flagger)}
}

// Info gives every field of job.Info a value, so tests see each one cross the wire.
func (*Fake) Info() job.Info {
	return job.Info{
		Key: "fake", Badge: "FAKE", Group: "vm", Path: "ck fake vm", Short: "Fake instances", Long: "Instances of the fake cloud.",
		Tools: []run.Tool{{Name: "fakecli", Hint: "Install fakecli"}}, CompleteIDs: true,
		HostHelp: "the host entry", UserHelp: "the OS user", PortVia: " through the fake net",
		Text: map[string]job.Text{"restart": {Short: "Restart a fake instance", Wait: "wait for running"}},
		Via:  "fakenet",
	}
}

// Flags covers each flag type and the Exclusive list, to test that they cross
// the protocol.
func (*Fake) Flags() []job.Flag {
	return []job.Flag{
		{Job: "ls", Name: "env", Usage: "only instances with this env label", Type: job.FlagString},
		{Job: "ssh", Name: "jump", Usage: "jump through the bastion", Type: job.FlagBool, Exclusive: []string{"direct"}},
		{Job: "ssh", Name: "direct", Usage: "connect without a jump", Type: job.FlagBool},
		{Job: "ls", Name: "tag", Usage: "a tag as k=v", Type: job.FlagStrings},
		{Job: "port-forward", Name: "hops", Usage: "number of hops", Type: job.FlagInt, Default: "2"},
	}
}

// List filters by state and by the env label, which is the flag that the fake declares.
func (*Fake) List(_ context.Context, f job.ListFilter) ([]job.Instance, error) {
	var out []job.Instance
	for _, i := range Instances() {
		if f.State != "" && string(i.State) != f.State {
			continue
		}
		if env := f.Opts.String("env"); env != "" && i.Labels["env"] != env {
			continue
		}
		out = append(out, i)
	}
	return out, nil
}

// Find matches a name or an ID. The ref "boom" fails, to test that an error
// text reaches the user unchanged.
func (*Fake) Find(_ context.Context, ref string) ([]job.Instance, error) {
	if ref == "boom" {
		return nil, errors.New("the fake cloud says boom")
	}
	var out []job.Instance
	for _, i := range Instances() {
		if i.Name == ref || i.ID == ref {
			out = append(out, i)
		}
	}
	return out, nil
}

// Place returns a fixed target text.
func (*Fake) Place() string { return "fake-account · fake-region-1" }

// Power returns the end state only when wait is true, as a real cloud does.
// The extra fields cover each type that the Change message can hold.
func (*Fake) Power(_ context.Context, inst job.Instance, a job.Action, wait bool) (job.Change, error) {
	end := map[job.Action][2]job.State{
		job.ActionStart:   {job.StatePending, job.StateRunning},
		job.ActionStop:    {job.StateStopping, job.StateStopped},
		job.ActionRestart: {job.StatePending, job.StateRunning},
	}[a]
	cur := end[0]
	if wait {
		cur = end[1]
	}
	return job.Change{
		Previous: inst.State, Current: cur, Note: "fake " + string(a),
		Fields: []job.ChangeField{
			{Key: "id", Header: "ID", Value: inst.ID},
			{Key: "waited", Header: "WAITED", Value: wait},
			{Key: "count", Header: "COUNT", Value: int64(3)},
			{Key: "ratio", Header: "RATIO", Value: 0.5},
		},
	}, nil
}

// ExplainPower gives the command that a CLI of the fake cloud would run.
func (*Fake) ExplainPower(inst job.Instance, a job.Action, wait bool) ([]job.Step, error) {
	return []job.Step{{Tool: "fakecloud", Args: []string{string(a) + "-vm", inst.ID, "--wait=" + strconv.FormatBool(wait)}}}, nil
}

// ExplainList gives the list command of the fake cloud CLI.
func (*Fake) ExplainList(f job.ListFilter) ([]job.Step, error) {
	args := []string{"list-vms"}
	if f.State != "" {
		args = append(args, "--state", f.State)
	}
	return []job.Step{{Tool: "fakecloud", Args: args}}, nil
}

// ExplainFind takes a full fake ID, such as i-0001, with no lookup.
func (*Fake) ExplainFind(ref string) (job.Instance, bool) {
	if len(ref) != 6 || !strings.HasPrefix(ref, "i-") {
		return job.Instance{}, false
	}
	return job.Instance{Cloud: "fake", ID: ref}, true
}

// Waits follows the wait flag, so a test can drive both paths.
func (*Fake) Waits(_ job.Action, wait bool) bool { return wait }

// Shell fails on an instance that is not running, to test the error path.
func (*Fake) Shell(inst job.Instance, command string, opts job.Values) (job.Command, error) {
	if inst.State != job.StateRunning {
		return job.Command{}, fmt.Errorf("%s is %s", inst.ID, inst.State)
	}
	args := []string{inst.ID}
	if command != "" {
		args = append(args, "--", command)
	}
	if opts.String("jump") == "true" {
		args = append(args, "--jump")
	}
	return job.Command{Tool: "fakeshell", Args: args}, nil
}

// Destination fills empty fields, so a test sees that the plugin changed the
// forward.
func (*Fake) Destination(_ context.Context, in job.Forward) (job.Forward, error) {
	if in.Host == "" {
		in.Host = "db.internal"
	}
	if in.Local == 0 {
		in.Local = in.Remote
	}
	return in, nil
}

// ForwardCommand puts the host and both ports in the arguments for a test to check.
func (*Fake) ForwardCommand(inst job.Instance, f job.Forward) (job.Command, error) {
	return job.Command{Tool: "fakeforward", Args: []string{inst.ID, fmt.Sprintf("%s:%d->%d", f.Host, f.Remote, f.Local)}}, nil
}

// Login does nothing and never fails.
func (*Fake) Login(context.Context) error { return nil }

// SSH returns a part with fixed answers. A host alias or user can trigger an
// error.
func (*Fake) SSH() sshrun.Reacher { return fakeSSH{} }

type fakeSSH struct{}

func (fakeSSH) CheckHost(h sshrun.Host) error {
	if !strings.HasPrefix(h.HostName, "i-") {
		return fmt.Errorf("%q is not a fake instance ID", h.HostName)
	}
	return nil
}

func (fakeSSH) CheckCredentials(_ context.Context, h sshrun.Host) error {
	if h.Alias == "bad" {
		return errors.New("the fake credentials expired")
	}
	return nil
}

func (fakeSSH) LookupIP(_ context.Context, h sshrun.Host) (sshrun.IP, error) {
	return sshrun.IP{Address: "203.0.113.7", Private: h.Alias == "private"}, nil
}

func (fakeSSH) Addresses(context.Context, sshrun.Host) (sshrun.Addresses, error) {
	return sshrun.Addresses{Private: "10.0.0.5", Public: "203.0.113.7"}, nil
}

func (fakeSSH) PushKey(_ context.Context, _ sshrun.Host, user, _ string) error {
	if user == "" {
		return errors.New("no user for the key")
	}
	return nil
}

func (fakeSSH) KeyFile() string { return "/keys/fake" }

// DefaultHost has two fixed answers, one for each value of tunnel.
func (*Fake) DefaultHost(tunnel bool) string {
	if tunnel {
		return "fake-tunnel"
	}
	return "fake"
}

// DefaultUser reads CK_FAKE_USER, so a test can prove that the plugin process
// inherits the environment of ck.
func (*Fake) DefaultUser(tunnel bool) (user, note string, err error) {
	if tunnel {
		return "tunnel", "", nil
	}
	if u := os.Getenv("CK_FAKE_USER"); u != "" {
		return u, "from CK_FAKE_USER", nil
	}
	return "fakeuser", "", nil
}

// HostPlan sets every field of the plan, so a test sees each one cross.
func (*Fake) HostPlan(_ context.Context, inst job.Instance, p job.HostParams) (job.HostPlan, error) {
	return job.HostPlan{
		Entry: sshsetup.Entry{Host: p.Host, Options: []sshsetup.Option{
			{Key: "HostName", Value: inst.ID}, {Key: "User", Value: p.User}, {Key: "ProxyCommand", Value: "ck fake vm proxy %h %p"},
		}},
		KeyFile: "/keys/fake", Note: "a note", Warning: "a warning",
	}, nil
}

// HostNameProblem accepts only names that start with i-, like an instance ID.
func (*Fake) HostNameProblem(name string) string {
	if strings.HasPrefix(name, "i-") {
		return ""
	}
	return name + " is not a fake instance ID"
}

// Script echoes its inputs, so a test sees that they arrived.
func (*Fake) Script(p job.PrepareParams) (string, error) {
	return fmt.Sprintf("echo prepare %s %d", p.User, p.Port), nil
}

// Prepare returns a setup whose Run needs no cloud call. It reports a stderr
// text, to test that both streams cross.
func (f *Fake) Prepare(_ context.Context, inst job.Instance, p job.PrepareParams) (job.Setup, error) {
	script, _ := f.Script(p)
	return job.Setup{
		Script: script, Plan: []string{"make user " + p.User, "open port"}, Place: "fake-region-1",
		Run:    func(context.Context) (string, string, error) { return "ran on " + inst.ID, "a warning", nil },
		Policy: `{"fake":"policy"}`,
	}, nil
}

// Proxy echoes the instance, port, and user in the command.
func (*Fake) Proxy(_ context.Context, instance, port, user, _ string) (job.Command, error) {
	return job.Command{Tool: "fakeproxy", Args: []string{instance, port, user}}, nil
}

// CheckProxy fails on an empty port, to test the error path.
func (*Fake) CheckProxy(_, port string) error {
	if port == "" {
		return errors.New("the port is empty")
	}
	return nil
}
