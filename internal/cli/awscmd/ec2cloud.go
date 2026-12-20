package awscmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshrun"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshsetup"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/text"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// scriptLimit is the longest time that ck waits for the setup script. The
// install of the agent takes most of it.
const scriptLimit = 10 * time.Minute

// ec2Part is the EC2 cloud part. It turns the types of the aws package into
// the types of job, so the builder knows nothing of EC2. It also gives the
// optional Preparer, Proxier, and Flagger parts.
type ec2Part struct {
	a *env
	f *awsFlags

	// mu guards target and api: the builder may call the part from more than
	// one goroutine.
	mu     sync.Mutex
	target aws.Target
	api    *aws.API
}

// These lines fail the build when ec2Part stops meeting an interface.
var (
	_ job.Parts    = (*ec2Part)(nil)
	_ job.Preparer = (*ec2Part)(nil)
	_ job.Proxier  = (*ec2Part)(nil)
	_ job.Flagger  = (*ec2Part)(nil)
)

func newEC2Part(a *env, f *awsFlags) *ec2Part { return &ec2Part{a: a, f: f} }

// connected returns the SDK clients for the target of the flags. It keeps
// them, so one run connects once for each target, even when a flag changes
// between two calls.
func (p *ec2Part) connected(ctx context.Context) (*aws.API, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if t := p.f.target(); p.api != nil && p.target == t {
		return p.api, nil
	}
	api, err := app.Call(ctx, p.a.Factory, func(ctx context.Context) (*aws.API, error) {
		return p.a.connect(ctx, p.f.target())
	})
	if err != nil {
		return nil, err
	}
	p.api, p.target = api, p.f.target()
	return api, nil
}

func (p *ec2Part) Info() job.Info {
	return job.Info{
		Key: cloudKey, Badge: "AWS", Group: "ec2", Path: "ck aws ec2",
		Short: "Instances, SSM shells, tunnels, and sync",
		Long: `EC2 instances. An <instance> is a name (the Name tag) or an ID. When a
name matches two instances, Cloud Kit shows a list.`,
		Tools:       aws.Tools,
		OwnKey:      true,
		CompleteIDs: true,
		HostHelp:    "the Host name of the entry, and the name of the key (default: ec2-sync, or ec2-tunnel with --tunnel)",
		UserHelp:    "the OS user on the instance (default: ec2-user, or tunnel with --tunnel)",
		Text:        ec2Text,
	}
}

func (p *ec2Part) Place() string {
	return app.JoinDots(aws.ProfileOf(p.f.profile, p.a.Getenv), aws.RegionOf(p.f.region, p.a.Getenv))
}

func (p *ec2Part) Flags() []job.Flag {
	return []job.Flag{
		{Job: "ls", Name: "name", Type: job.FlagString, Usage: "only instances whose Name tag matches, with * for any text"},
		{Job: "ls", Name: "tag", Type: job.FlagStrings, Usage: "only instances with this tag, as k=v (repeat for more)"},
		{Job: "port-forward", Name: "host", Type: job.FlagString, Usage: "a host that the instance can reach, such as a database endpoint"},
		{Job: "port-forward", Name: "rds", Type: job.FlagString, Usage: "the name of an RDS DB instance or cluster (a bare --rds shows a list)", Exclusive: []string{"remote", "host"}, Pick: p.databases()},
		{Job: "port-forward", Name: "cache", Type: job.FlagString, Usage: "the name of an ElastiCache cache: serverless, a replication group, or a cluster (a bare --cache shows a list)", Exclusive: []string{"remote", "host", "rds"}, Pick: p.caches()},
	}
}

// caches lists the names that --cache takes.
func (p *ec2Part) caches() *job.Lookup {
	return p.destinations("cache", "ck aws elasticache describe-replication-groups", func(ctx context.Context, api *aws.API) ([]destination, error) {
		list, err := aws.ListCaches(ctx, api.ElastiCache)
		out := make([]destination, len(list))
		for i, c := range list {
			out[i] = destination{c.Name, c.Kind, c.Engine, c.Status}
		}
		return out, err
	})
}

// databases lists the names that --rds takes.
func (p *ec2Part) databases() *job.Lookup {
	return p.destinations("database", "ck aws rds describe-db-instances", func(ctx context.Context, api *aws.API) ([]destination, error) {
		list, err := aws.ListDatabases(ctx, api.RDS)
		out := make([]destination, len(list))
		for i, d := range list {
			kind := "instance"
			if d.Cluster {
				kind = "cluster"
			}
			out[i] = destination{d.Name, kind, d.Engine, d.Status}
		}
		return out, err
	})
}

// destination is one row of the pick list of --rds or --cache.
type destination struct{ name, kind, engine, status string }

// destinations builds the lookup of a flag that names where port-forward
// goes. what names one row, and list reads the rows from the cloud.
func (p *ec2Part) destinations(what, hint string, list func(context.Context, *aws.API) ([]destination, error)) *job.Lookup {
	return &job.Lookup{
		What: what, Title: "Pick a " + what, Hint: hint,
		Header:  []string{"NAME", "KIND", "ENGINE", "STATUS"},
		Timeout: p.a.Timeout,
		Find: func(ctx context.Context, ref string) ([]job.Choice, error) {
			api, err := p.connected(ctx)
			if err != nil {
				return nil, err
			}
			rows, err := list(ctx, api)
			if err != nil {
				return nil, p.a.TimedOut(err)
			}
			out := make([]job.Choice, len(rows))
			for i, d := range rows {
				out[i] = job.Choice{Value: d.name, Label: d.name, Cells: []string{d.name, d.kind, d.engine, d.status}, Detail: text.Join(", ", d.kind, d.engine)}
			}
			return job.Match(out, ref), nil
		},
	}
}

// toJob converts an EC2 instance to the type that job uses.
func toJob(i aws.Instance) job.Instance {
	return job.Instance{
		Cloud: cloudKey, Name: i.Name, ID: i.ID, State: mapState(i.State), Type: i.Type,
		PrivateIP: i.PrivateIP, PublicIP: i.PublicIP, Zone: i.Zone, Created: i.LaunchTime, Labels: i.Tags,
	}
}

// mapState converts an EC2 state to one of the five states of job. EC2 has no
// word for shutting-down in job, and that instance is on its way to the end,
// so it counts as stopping. An unknown word counts as terminated.
func mapState(s string) job.State {
	switch s {
	case "pending", "running", "stopping", "stopped", "terminated":
		return job.State(s)
	case "shutting-down":
		return job.StateStopping
	}
	return job.StateTerminated
}

func (p *ec2Part) List(ctx context.Context, f job.ListFilter) ([]job.Instance, error) {
	tags, err := job.ParsePairs("tag", f.Opts.Strings("tag"))
	if err != nil {
		return nil, err
	}
	api, err := p.connected(ctx)
	if err != nil {
		return nil, err
	}
	list, err := app.Call(ctx, p.a.Factory, func(ctx context.Context) ([]aws.Instance, error) {
		return aws.ListInstances(ctx, api.EC2, aws.InstanceFilter{State: f.State, Name: f.Opts.String("name"), Tags: tags})
	})
	if err != nil {
		return nil, err
	}
	return job.MapAll(list, toJob), nil
}

func (p *ec2Part) Find(ctx context.Context, ref string) ([]job.Instance, error) {
	api, err := p.connected(ctx)
	if err != nil {
		return nil, err
	}
	list, err := app.Call(ctx, p.a.Factory, func(ctx context.Context) ([]aws.Instance, error) {
		return aws.FindInstances(ctx, api.EC2, ref)
	})
	if err != nil {
		return nil, err
	}
	return job.MapAll(list, toJob), nil
}

func (p *ec2Part) Power(ctx context.Context, inst job.Instance, a job.Action, wait bool) (job.Change, error) {
	api, err := p.connected(ctx)
	if err != nil {
		return job.Change{}, err
	}
	if a == job.ActionRestart {
		if err := aws.RebootInstance(ctx, api.EC2, inst.ID, wait); err != nil {
			return job.Change{}, err
		}
		return job.Change{
			Note:   fmt.Sprintf("Restart requested for %s. The instance keeps its host and IP addresses.", inst.ID),
			Fields: []job.ChangeField{{Key: "id", Header: "ID", Value: inst.ID}, {Key: "result", Header: "RESULT", Value: "rebooting"}},
		}, nil
	}
	run := aws.StartInstance
	if a == job.ActionStop {
		run = aws.StopInstance
	}
	c, err := run(ctx, api.EC2, inst.ID, wait)
	if err != nil {
		return job.Change{}, err
	}
	return job.Change{
		Previous: mapState(c.Previous), Current: mapState(c.Current),
		Fields: []job.ChangeField{
			{Key: "id", Header: "ID", Value: c.ID},
			{Key: "previous_state", Header: "PREVIOUS", Value: c.Previous},
			{Key: "current_state", Header: "CURRENT", Value: c.Current},
		},
	}, nil
}

// Waits is true only with --wait, because the SDK calls return before the
// instance changes state.
func (p *ec2Part) Waits(_ job.Action, wait bool) bool { return wait }

// powerCalls name the EC2 API call and the end of the wait of each action.
// The SDK makes the call, so a note says it: there is no native command.
var powerCalls = map[job.Action]struct{ call, until string }{
	job.ActionStart:   {"StartInstances", "it runs"},
	job.ActionStop:    {"StopInstances", "it stops"},
	job.ActionRestart: {"RebootInstances", "it is back"},
}

func (p *ec2Part) ExplainPower(inst job.Instance, a job.Action, wait bool) ([]job.Step, error) {
	pc := powerCalls[a]
	note := fmt.Sprintf("would %s %s with ec2 %s", a, nameAndID(inst), pc.call)
	if wait {
		note += ", then wait until " + pc.until
	}
	return []job.Step{app.NoteStep("%s", note)}, nil
}

func (p *ec2Part) ExplainList(f job.ListFilter) ([]job.Step, error) {
	what := "the instances"
	if f.State != "" {
		what += " in state " + f.State
	}
	return []job.Step{app.NoteStep("would list %s with ec2 DescribeInstances", what)}, nil
}

// instanceID matches a full EC2 instance ID: i- and 8 or 17 hex digits.
var instanceID = regexp.MustCompile(`^i-([0-9a-f]{8}|[0-9a-f]{17})$`)

// ExplainFind takes a full instance ID as it is: --target needs only the ID.
// A name needs a lookup.
func (p *ec2Part) ExplainFind(ref string) (job.Instance, bool) {
	if !instanceID.MatchString(ref) {
		return job.Instance{}, false
	}
	return job.Instance{Cloud: cloudKey, ID: ref}, true
}

// nameAndID names an instance as "web (i-0123…)", or by its ID alone when it
// has no name.
func nameAndID(inst job.Instance) string {
	if inst.Name == "" || inst.Name == inst.ID {
		return inst.ID
	}
	return inst.Name + " (" + inst.ID + ")"
}

func (p *ec2Part) Shell(inst job.Instance, command string, _ job.Values) (job.Command, error) {
	args := ssmArgs(p.f, "ssm", "start-session", "--target", inst.ID)
	if command != "" {
		// The JSON form of --parameters keeps spaces and commas inside one value.
		js, err := json.Marshal(map[string][]string{"command": {command}})
		if err != nil {
			return job.Command{}, fmt.Errorf("encode the command: %w", err)
		}
		args = append(args, "--document-name", "AWS-StartInteractiveCommand", "--parameters", string(js))
	}
	return job.Command{Tool: "aws", Args: args}, nil
}

func (p *ec2Part) Login(ctx context.Context) error {
	_, err := p.connected(ctx)
	return err
}

func (p *ec2Part) Destination(ctx context.Context, in job.Forward) (job.Forward, error) {
	in.Host = in.Opts.String("host")
	rds, cache := in.Opts.String("rds"), in.Opts.String("cache")
	if rds == "" && cache == "" {
		return in, nil
	}
	api, err := p.connected(ctx)
	if err != nil {
		return in, err
	}
	name := app.FirstOf(rds, cache)
	type endpoint struct {
		host string
		port int
	}
	at, err := app.Call(ctx, p.a.Factory, func(ctx context.Context) (endpoint, error) {
		if rds != "" {
			db, err := aws.FindDatabase(ctx, api.RDS, rds)
			return endpoint{db.Address, db.Port}, err
		}
		c, err := aws.FindCache(ctx, api.ElastiCache, cache)
		return endpoint{c.Address, c.Port}, err
	})
	if err != nil && p.a.G.Explain {
		// The lookup fills in the endpoint. The person can give it instead.
		return in, ui.Hint(fmt.Errorf("cannot read the endpoint of %s: %w", name, err), "pass --host and --remote to skip the lookup")
	}
	if err != nil {
		return in, err
	}
	in.Host, in.Remote = at.host, at.port
	if in.Local == 0 {
		in.Local = in.Remote
	}
	return in, nil
}

func (p *ec2Part) ForwardCommand(inst job.Instance, f job.Forward) (job.Command, error) {
	args, err := ssmForwardArgs(p.f, inst.ID, f.Host, f.Remote, f.Local)
	return job.Command{Tool: "aws", Args: args}, err
}

func (p *ec2Part) SSH() sshrun.Reacher { return p.a.awsCloud(p.f) }

func (p *ec2Part) DefaultHost(tunnel bool) string {
	if tunnel {
		return "ec2-tunnel"
	}
	return "ec2-sync"
}

func (p *ec2Part) DefaultUser(tunnel bool) (string, string, error) {
	if tunnel {
		return "tunnel", "", nil
	}
	return "ec2-user", "", nil
}

func (p *ec2Part) HostPlan(ctx context.Context, inst job.Instance, hp job.HostParams) (job.HostPlan, error) {
	api, err := p.connected(ctx)
	if err != nil {
		return job.HostPlan{}, err
	}
	target := p.f.target()
	if target.Region == "" {
		target.Region = api.Region
	}
	target.Profile = aws.ProfileOf(p.f.profile, p.a.Getenv)
	if err := sshsetup.ValidWords(sshsetup.Word{What: "the profile", Value: target.Profile}, sshsetup.Word{What: "the region", Value: target.Region}); err != nil {
		return job.HostPlan{}, err
	}
	plan := job.HostPlan{
		Entry: aws.HostEntry(aws.EntryParams{Host: hp.Host, User: hp.User, Tunnel: hp.Tunnel, Port: hp.Port, Instance: inst.ID, Target: target}),
	}
	if hp.Tunnel {
		plan.Note = "The instance owner prepares the instance once with: ck aws ec2 prepare " + inst.ID
	}
	return plan, nil
}

func (p *ec2Part) Script(params job.PrepareParams) (string, error) {
	return aws.ServerSetup{User: params.User, Port: params.Port}.Script()
}

func (p *ec2Part) Prepare(ctx context.Context, inst job.Instance, params job.PrepareParams) (job.Setup, error) {
	s := aws.ServerSetup{User: params.User, Port: params.Port}
	script, err := s.Script()
	if err != nil {
		return job.Setup{}, err
	}
	api, err := p.connected(ctx)
	if err != nil {
		return job.Setup{}, err
	}
	if api.Region == "" {
		return job.Setup{}, errors.New("no AWS region is set. Pass --region, or set one for the profile")
	}
	account, err := app.Call(ctx, p.a.Factory, func(ctx context.Context) (string, error) {
		return aws.AccountID(ctx, api)
	})
	if err != nil {
		return job.Setup{}, fmt.Errorf("find the AWS account: %w", err)
	}
	return job.Setup{
		Script: script,
		Place:  api.Region,
		Plan: []string{
			"install the EC2 Instance Connect agent, when it is missing",
			fmt.Sprintf("make the user %s, with no password, when it is missing", s.User),
			fmt.Sprintf("write /etc/ssh/sshd_config.d/60-cloudkit-tunnel.conf: user %s may open one remote forward, on port %d, and nothing else", s.User, s.Port),
			"check it with sshd -t and sshd -T, and put the old file back on a failure",
			"reload sshd, only when something changed",
		},
		Run: func(ctx context.Context) (string, string, error) {
			res, err := aws.RunScript(ctx, api.SSM, inst.ID, script, scriptLimit, p.a.Deps.Sleep)
			return res.Stdout, res.Stderr, err
		},
		Policy: aws.ServerPolicy(api.Region, account, inst.ID, s.User),
	}, nil
}

func (p *ec2Part) CheckProxy(instance, port string) error {
	if !aws.IsInstanceID(instance) {
		return fmt.Errorf("%q is not an instance ID such as i-0123456789abcdef0. The ProxyCommand passes the HostName of the entry", instance)
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("port %q is not a number from 1 to 65535", port)
	}
	return nil
}

func (p *ec2Part) Proxy(ctx context.Context, instance, port, user, publicKey string) (job.Command, error) {
	api, err := p.connected(ctx)
	if err != nil {
		return job.Command{}, err
	}
	if err := aws.PushKey(ctx, api.InstanceConnect, instance, user, publicKey); err != nil {
		return job.Command{}, err
	}
	return job.Command{Tool: "aws", Args: ssmArgs(p.f, "ssm", "start-session", "--target", instance,
		"--document-name", "AWS-StartSSHSession", "--parameters", "portNumber="+port)}, nil
}
