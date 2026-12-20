package plugin

import (
	"context"
	"errors"
	"strconv"
	"sync"

	goplugin "github.com/hashicorp/go-plugin"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/plugin/cloudv1"
)

// Serve is the main function of a plugin program. It answers gRPC calls for
// the cloud c until ck stops the plugin. version is the program version that
// `ck plugin ls` shows.
//
// c may also implement job.Preparer, job.Proxier, job.Flagger, and HostNamer.
// Serve finds them with a type assertion, as the builder does, so a plugin
// opts in by adding a method set.
func Serve(c job.Parts, version string) { ServeProtocol(c, version, ProtocolVersion) }

// ServeProtocol is Serve with a chosen handshake version. Only a test of the
// version check needs a number other than ProtocolVersion.
func ServeProtocol(c job.Parts, version string, protocol uint) {
	goplugin.Serve(&goplugin.ServeConfig{
		HandshakeConfig: handshake(protocol),
		Plugins:         goplugin.PluginSet{pluginName: &grpcPlugin{srv: newServer(c, version)}},
		GRPCServer:      goplugin.DefaultGRPCServer,
	})
}

// server maps each call of the protocol to a method of the cloud parts. It has
// no logic of its own, so the plugin behaves as if ck called it in process.
type server struct {
	cloudv1.UnimplementedCloudServer
	c       job.Parts
	version string

	// mu guards setups and n. gRPC runs calls in parallel.
	mu sync.Mutex
	// setups holds each prepared run until RunSetup takes it. A func cannot
	// cross the wire, so the client sends a token back instead.
	setups map[string]job.Setup
	n      int
}

func newServer(c job.Parts, version string) *server {
	return &server{c: c, version: version, setups: map[string]job.Setup{}}
}

func (s *server) Describe(context.Context, *cloudv1.DescribeRequest) (*cloudv1.DescribeResponse, error) {
	r := &cloudv1.DescribeResponse{Info: infoToPB(s.c.Info()), Version: s.version}
	if f, ok := s.c.(job.Flagger); ok {
		r.Flags = flagsToPB(f.Flags())
	}
	_, r.HasPreparer = s.c.(job.Preparer)
	_, r.HasProxier = s.c.(job.Proxier)
	return r, nil
}

func (s *server) List(ctx context.Context, r *cloudv1.ListRequest) (*cloudv1.ListResponse, error) {
	list, err := s.c.List(ctx, job.ListFilter{State: r.GetState(), Opts: valuesFromPB(r.GetOpts())})
	if err != nil {
		return nil, err
	}
	return &cloudv1.ListResponse{Instances: instancesToPB(list)}, nil
}

func (s *server) Find(ctx context.Context, r *cloudv1.FindRequest) (*cloudv1.FindResponse, error) {
	list, err := s.c.Find(ctx, r.GetRef())
	if err != nil {
		return nil, err
	}
	return &cloudv1.FindResponse{Instances: instancesToPB(list)}, nil
}

func (s *server) Place(context.Context, *cloudv1.PlaceRequest) (*cloudv1.PlaceResponse, error) {
	return &cloudv1.PlaceResponse{Place: s.c.Place()}, nil
}

func (s *server) Power(ctx context.Context, r *cloudv1.PowerRequest) (*cloudv1.PowerResponse, error) {
	ch, err := s.c.Power(ctx, instanceFromPB(r.GetInstance()), job.Action(r.GetAction()), r.GetWait())
	if err != nil {
		return nil, err
	}
	return &cloudv1.PowerResponse{Change: changeToPB(ch)}, nil
}

func (s *server) Waits(_ context.Context, r *cloudv1.WaitsRequest) (*cloudv1.WaitsResponse, error) {
	return &cloudv1.WaitsResponse{Waits: s.c.Waits(job.Action(r.GetAction()), r.GetWait())}, nil
}

func (s *server) Shell(_ context.Context, r *cloudv1.ShellRequest) (*cloudv1.ShellResponse, error) {
	c, err := s.c.Shell(instanceFromPB(r.GetInstance()), r.GetCommand(), valuesFromPB(r.GetOpts()))
	if err != nil {
		return nil, err
	}
	return &cloudv1.ShellResponse{Command: commandToPB(c)}, nil
}

func (s *server) Destination(ctx context.Context, r *cloudv1.DestinationRequest) (*cloudv1.DestinationResponse, error) {
	f, err := s.c.Destination(ctx, forwardFromPB(r.GetForward()))
	if err != nil {
		return nil, err
	}
	return &cloudv1.DestinationResponse{Forward: forwardToPB(f)}, nil
}

func (s *server) ForwardCommand(_ context.Context, r *cloudv1.ForwardCommandRequest) (*cloudv1.ForwardCommandResponse, error) {
	c, err := s.c.ForwardCommand(instanceFromPB(r.GetInstance()), forwardFromPB(r.GetForward()))
	if err != nil {
		return nil, err
	}
	return &cloudv1.ForwardCommandResponse{Command: commandToPB(c)}, nil
}

func (s *server) Login(ctx context.Context, _ *cloudv1.LoginRequest) (*cloudv1.LoginResponse, error) {
	return &cloudv1.LoginResponse{}, s.c.Login(ctx)
}

func (s *server) CheckHost(_ context.Context, r *cloudv1.CheckHostRequest) (*cloudv1.CheckHostResponse, error) {
	return &cloudv1.CheckHostResponse{}, s.c.SSH().CheckHost(hostFromPB(r.GetHost()))
}

func (s *server) CheckCredentials(ctx context.Context, r *cloudv1.CheckCredentialsRequest) (*cloudv1.CheckCredentialsResponse, error) {
	return &cloudv1.CheckCredentialsResponse{}, s.c.SSH().CheckCredentials(ctx, hostFromPB(r.GetHost()))
}

func (s *server) LookupIP(ctx context.Context, r *cloudv1.LookupIPRequest) (*cloudv1.LookupIPResponse, error) {
	ip, err := s.c.SSH().LookupIP(ctx, hostFromPB(r.GetHost()))
	if err != nil {
		return nil, err
	}
	return &cloudv1.LookupIPResponse{Address: ip.Address, Private: ip.Private}, nil
}

func (s *server) Addresses(ctx context.Context, r *cloudv1.AddressesRequest) (*cloudv1.AddressesResponse, error) {
	a, err := s.c.SSH().Addresses(ctx, hostFromPB(r.GetHost()))
	if err != nil {
		return nil, err
	}
	return &cloudv1.AddressesResponse{Private: a.Private, Public: a.Public}, nil
}

func (s *server) PushKey(ctx context.Context, r *cloudv1.PushKeyRequest) (*cloudv1.PushKeyResponse, error) {
	return &cloudv1.PushKeyResponse{}, s.c.SSH().PushKey(ctx, hostFromPB(r.GetHost()), r.GetUser(), r.GetPublicKey())
}

func (s *server) KeyFile(context.Context, *cloudv1.KeyFileRequest) (*cloudv1.KeyFileResponse, error) {
	return &cloudv1.KeyFileResponse{Path: s.c.SSH().KeyFile()}, nil
}

func (s *server) DefaultHost(_ context.Context, r *cloudv1.DefaultHostRequest) (*cloudv1.DefaultHostResponse, error) {
	return &cloudv1.DefaultHostResponse{Host: s.c.DefaultHost(r.GetTunnel())}, nil
}

func (s *server) DefaultUser(_ context.Context, r *cloudv1.DefaultUserRequest) (*cloudv1.DefaultUserResponse, error) {
	user, note, err := s.c.DefaultUser(r.GetTunnel())
	if err != nil {
		return nil, err
	}
	return &cloudv1.DefaultUserResponse{User: user, Note: note}, nil
}

func (s *server) HostPlan(ctx context.Context, r *cloudv1.HostPlanRequest) (*cloudv1.HostPlanResponse, error) {
	p := r.GetParams()
	plan, err := s.c.HostPlan(ctx, instanceFromPB(r.GetInstance()), job.HostParams{
		Host: p.GetHost(), User: p.GetUser(), Tunnel: p.GetTunnel(), Port: int(p.GetPort()),
	})
	if err != nil {
		return nil, err
	}
	return &cloudv1.HostPlanResponse{
		Entry: entryToPB(plan.Entry), KeyFile: plan.KeyFile, Note: plan.Note, Warning: plan.Warning,
	}, nil
}

// errNoPart answers a call for an optional part that the plugin does not have.
// A correct client never sends one, because Describe lists the parts.
var errNoPart = errors.New("the plugin does not have this part")

func (s *server) Script(_ context.Context, r *cloudv1.ScriptRequest) (*cloudv1.ScriptResponse, error) {
	p, ok := s.c.(job.Preparer)
	if !ok {
		return nil, errNoPart
	}
	script, err := p.Script(job.PrepareParams{User: r.GetParams().GetUser(), Port: int(r.GetParams().GetPort())})
	if err != nil {
		return nil, err
	}
	return &cloudv1.ScriptResponse{Script: script}, nil
}

// Prepare stores the prepared run under a new token. The Run func cannot cross
// gRPC, so RunSetup finds it again by that token.
func (s *server) Prepare(ctx context.Context, r *cloudv1.PrepareRequest) (*cloudv1.PrepareResponse, error) {
	p, ok := s.c.(job.Preparer)
	if !ok {
		return nil, errNoPart
	}
	setup, err := p.Prepare(ctx, instanceFromPB(r.GetInstance()), job.PrepareParams{User: r.GetParams().GetUser(), Port: int(r.GetParams().GetPort())})
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.n++
	token := strconv.Itoa(s.n)
	s.setups[token] = setup
	s.mu.Unlock()
	return &cloudv1.PrepareResponse{Token: token, Script: setup.Script, Plan: setup.Plan, Place: setup.Place, Policy: setup.Policy}, nil
}

func (s *server) RunSetup(ctx context.Context, r *cloudv1.RunSetupRequest) (*cloudv1.RunSetupResponse, error) {
	s.mu.Lock()
	setup, ok := s.setups[r.GetToken()]
	delete(s.setups, r.GetToken())
	s.mu.Unlock()
	if !ok || setup.Run == nil {
		return nil, errors.New("no prepared run for this token")
	}
	stdout, stderr, err := setup.Run(ctx)
	if err != nil {
		return nil, err
	}
	return &cloudv1.RunSetupResponse{Stdout: stdout, Stderr: stderr}, nil
}

func (s *server) Proxy(ctx context.Context, r *cloudv1.ProxyRequest) (*cloudv1.ProxyResponse, error) {
	p, ok := s.c.(job.Proxier)
	if !ok {
		return nil, errNoPart
	}
	c, err := p.Proxy(ctx, r.GetInstance(), r.GetPort(), r.GetUser(), r.GetPublicKey())
	if err != nil {
		return nil, err
	}
	return &cloudv1.ProxyResponse{Command: commandToPB(c)}, nil
}

func (s *server) CheckProxy(_ context.Context, r *cloudv1.CheckProxyRequest) (*cloudv1.CheckProxyResponse, error) {
	p, ok := s.c.(job.Proxier)
	if !ok {
		return nil, errNoPart
	}
	return &cloudv1.CheckProxyResponse{}, p.CheckProxy(r.GetInstance(), r.GetPort())
}

// HostNameProblem asks the optional HostNamer part. A plugin without it has
// no naming rule, so every name passes.
func (s *server) HostNameProblem(_ context.Context, r *cloudv1.HostNameProblemRequest) (*cloudv1.HostNameProblemResponse, error) {
	if h, ok := s.c.(HostNamer); ok {
		return &cloudv1.HostNameProblemResponse{Problem: h.HostNameProblem(r.GetName())}, nil
	}
	return &cloudv1.HostNameProblemResponse{}, nil
}

func (s *server) ExplainPower(_ context.Context, r *cloudv1.ExplainPowerRequest) (*cloudv1.ExplainResponse, error) {
	steps, err := s.c.ExplainPower(instanceFromPB(r.GetInstance()), job.Action(r.GetAction()), r.GetWait())
	if err != nil {
		return nil, err
	}
	return &cloudv1.ExplainResponse{Steps: stepsToPB(steps)}, nil
}

func (s *server) ExplainList(_ context.Context, r *cloudv1.ExplainListRequest) (*cloudv1.ExplainResponse, error) {
	steps, err := s.c.ExplainList(job.ListFilter{State: r.GetState(), Opts: valuesFromPB(r.GetOpts())})
	if err != nil {
		return nil, err
	}
	return &cloudv1.ExplainResponse{Steps: stepsToPB(steps)}, nil
}

func (s *server) ExplainFind(_ context.Context, r *cloudv1.ExplainFindRequest) (*cloudv1.ExplainFindResponse, error) {
	inst, ok := s.c.ExplainFind(r.GetRef())
	if !ok {
		return &cloudv1.ExplainFindResponse{}, nil
	}
	return &cloudv1.ExplainFindResponse{Enough: true, Instance: instanceToPB(inst)}, nil
}

// HostNamer is the optional part that lets a plugin cloud reject a HostName in
// a host entry. `ck doctor` uses it. Without it, any name passes.
type HostNamer interface {
	// HostNameProblem names the fault in the name, or returns "" for a good name.
	HostNameProblem(name string) string
}
