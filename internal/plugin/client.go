package plugin

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/plugin/cloudv1"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshrun"
)

// caller hands a call a connection to the plugin. It decides when the plugin
// starts and stops, so the client code does not.
type caller interface {
	do(ctx context.Context, fn func(context.Context, cloudv1.CloudClient) error) error
}

// call runs fn on the plugin, maps a gRPC error with clean, and returns the value.
func call[T any](ctx context.Context, c caller, fn func(context.Context, cloudv1.CloudClient) (T, error)) (T, error) {
	var out T
	err := c.do(ctx, func(ctx context.Context, rpc cloudv1.CloudClient) error {
		var err error
		out, err = fn(ctx, rpc)
		return clean(err)
	})
	return out, err
}

// clean strips the gRPC wrapper from an error. The user must read the text
// that the plugin sent, not a status line. A cancel or a deadline keeps its
// standard error, so errors.Is still works on it.
func clean(err error) error {
	if err == nil {
		return nil
	}
	st, ok := status.FromError(err)
	if !ok {
		return err
	}
	switch st.Code() { //nolint:exhaustive // every other code is a message of the plugin
	case codes.Canceled:
		return context.Canceled
	case codes.DeadlineExceeded:
		return context.DeadlineExceeded
	}
	return errors.New(st.Message())
}

// short makes the context for a method that takes none, with callTimeout as the limit.
func short() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), callTimeout)
}

// client is the job.Parts of a plugin. It keeps the answer of Describe, so
// Info and Flags need no call, and sends every other method over gRPC.
type client struct {
	c     caller
	info  job.Info
	flags []job.Flag
}

// newClient builds the cloud of a plugin. The builder tests for the optional
// parts with a type assertion, so the result must hold exactly the parts that
// the description claims. A struct with all of them would claim too many.
func newClient(c caller, d *cloudv1.DescribeResponse) job.Parts {
	base := &client{c: c, info: infoFromPB(d.GetInfo()), flags: flagsFromPB(d.GetFlags())}
	prep, prox := preparerPart{base}, proxierPart{base}
	switch {
	case d.GetHasPreparer() && d.GetHasProxier():
		return struct {
			*client
			preparerPart
			proxierPart
		}{base, prep, prox}
	case d.GetHasPreparer():
		return struct {
			*client
			preparerPart
		}{base, prep}
	case d.GetHasProxier():
		return struct {
			*client
			proxierPart
		}{base, prox}
	}
	return base
}

func (c *client) Info() job.Info    { return c.info }
func (c *client) Flags() []job.Flag { return c.flags }

func (c *client) List(ctx context.Context, f job.ListFilter) ([]job.Instance, error) {
	r, err := call(ctx, c.c, func(ctx context.Context, rpc cloudv1.CloudClient) (*cloudv1.ListResponse, error) {
		return rpc.List(ctx, &cloudv1.ListRequest{State: f.State, Opts: valuesToPB(f.Opts)})
	})
	return instancesFromPB(r.GetInstances()), err
}

func (c *client) Find(ctx context.Context, ref string) ([]job.Instance, error) {
	r, err := call(ctx, c.c, func(ctx context.Context, rpc cloudv1.CloudClient) (*cloudv1.FindResponse, error) {
		return rpc.Find(ctx, &cloudv1.FindRequest{Ref: ref})
	})
	return instancesFromPB(r.GetInstances()), err
}

// Place returns "" when the plugin fails. Place has no error result, and the
// next call shows the real error.
func (c *client) Place() string {
	ctx, cancel := short()
	defer cancel()
	r, _ := call(ctx, c.c, func(ctx context.Context, rpc cloudv1.CloudClient) (*cloudv1.PlaceResponse, error) {
		return rpc.Place(ctx, &cloudv1.PlaceRequest{})
	})
	return r.GetPlace()
}

func (c *client) Power(ctx context.Context, inst job.Instance, a job.Action, wait bool) (job.Change, error) {
	r, err := call(ctx, c.c, func(ctx context.Context, rpc cloudv1.CloudClient) (*cloudv1.PowerResponse, error) {
		return rpc.Power(ctx, &cloudv1.PowerRequest{Instance: instanceToPB(inst), Action: string(a), Wait: wait})
	})
	if err != nil {
		return job.Change{}, err
	}
	return changeFromPB(r.GetChange()), nil
}

// Waits returns false when the plugin fails. The Power call that follows
// shows the real error.
func (c *client) Waits(a job.Action, wait bool) bool {
	ctx, cancel := short()
	defer cancel()
	r, _ := call(ctx, c.c, func(ctx context.Context, rpc cloudv1.CloudClient) (*cloudv1.WaitsResponse, error) {
		return rpc.Waits(ctx, &cloudv1.WaitsRequest{Action: string(a), Wait: wait})
	})
	return r.GetWaits()
}

func (c *client) Shell(inst job.Instance, command string, opts job.Values) (job.Command, error) {
	ctx, cancel := short()
	defer cancel()
	r, err := call(ctx, c.c, func(ctx context.Context, rpc cloudv1.CloudClient) (*cloudv1.ShellResponse, error) {
		return rpc.Shell(ctx, &cloudv1.ShellRequest{Instance: instanceToPB(inst), Command: command, Opts: valuesToPB(opts)})
	})
	return commandFromPB(r.GetCommand()), err
}

func (c *client) Destination(ctx context.Context, in job.Forward) (job.Forward, error) {
	r, err := call(ctx, c.c, func(ctx context.Context, rpc cloudv1.CloudClient) (*cloudv1.DestinationResponse, error) {
		return rpc.Destination(ctx, &cloudv1.DestinationRequest{Forward: forwardToPB(in)})
	})
	if err != nil {
		return job.Forward{}, err
	}
	return forwardFromPB(r.GetForward()), nil
}

func (c *client) ForwardCommand(inst job.Instance, f job.Forward) (job.Command, error) {
	ctx, cancel := short()
	defer cancel()
	r, err := call(ctx, c.c, func(ctx context.Context, rpc cloudv1.CloudClient) (*cloudv1.ForwardCommandResponse, error) {
		return rpc.ForwardCommand(ctx, &cloudv1.ForwardCommandRequest{Instance: instanceToPB(inst), Forward: forwardToPB(f)})
	})
	return commandFromPB(r.GetCommand()), err
}

func (c *client) Login(ctx context.Context) error {
	_, err := call(ctx, c.c, func(ctx context.Context, rpc cloudv1.CloudClient) (*cloudv1.LoginResponse, error) {
		return rpc.Login(ctx, &cloudv1.LoginRequest{})
	})
	return err
}

func (c *client) SSH() sshrun.Reacher { return sshPart{c.c} }

func (c *client) DefaultHost(tunnel bool) string {
	ctx, cancel := short()
	defer cancel()
	r, _ := call(ctx, c.c, func(ctx context.Context, rpc cloudv1.CloudClient) (*cloudv1.DefaultHostResponse, error) {
		return rpc.DefaultHost(ctx, &cloudv1.DefaultHostRequest{Tunnel: tunnel})
	})
	return r.GetHost()
}

// DefaultUser asks the plugin, so the plugin reads its own environment. The
// plugin process inherits the environment of ck, so the answer matches.
func (c *client) DefaultUser(tunnel bool) (user, note string, err error) {
	ctx, cancel := short()
	defer cancel()
	r, err := call(ctx, c.c, func(ctx context.Context, rpc cloudv1.CloudClient) (*cloudv1.DefaultUserResponse, error) {
		return rpc.DefaultUser(ctx, &cloudv1.DefaultUserRequest{Tunnel: tunnel})
	})
	return r.GetUser(), r.GetNote(), err
}

func (c *client) HostPlan(ctx context.Context, inst job.Instance, p job.HostParams) (job.HostPlan, error) {
	r, err := call(ctx, c.c, func(ctx context.Context, rpc cloudv1.CloudClient) (*cloudv1.HostPlanResponse, error) {
		return rpc.HostPlan(ctx, &cloudv1.HostPlanRequest{
			Instance: instanceToPB(inst),
			Params:   &cloudv1.HostParams{Host: p.Host, User: p.User, Tunnel: p.Tunnel, Port: int64(p.Port)},
		})
	})
	if err != nil {
		return job.HostPlan{}, err
	}
	return job.HostPlan{
		Entry: entryFromPB(r.GetEntry()), KeyFile: r.GetKeyFile(), Note: r.GetNote(), Warning: r.GetWarning(),
	}, nil
}

// HostNameProblem returns "" (no problem) when the plugin fails. The other
// checks of `ck doctor` report a broken plugin.
func (c *client) HostNameProblem(name string) string {
	ctx, cancel := short()
	defer cancel()
	r, _ := call(ctx, c.c, func(ctx context.Context, rpc cloudv1.CloudClient) (*cloudv1.HostNameProblemResponse, error) {
		return rpc.HostNameProblem(ctx, &cloudv1.HostNameProblemRequest{Name: name})
	})
	return r.GetProblem()
}

// errTooOld marks the answer of a plugin built before a call of the protocol.
var errTooOld = errors.New("the plugin has no such call")

// callNew is call for a method that an older plugin may lack. gRPC then says
// Unimplemented, and callNew returns errTooOld.
func callNew[T any](ctx context.Context, c caller, fn func(context.Context, cloudv1.CloudClient) (T, error)) (T, error) {
	var out T
	err := c.do(ctx, func(ctx context.Context, rpc cloudv1.CloudClient) error {
		var err error
		out, err = fn(ctx, rpc)
		if status.Code(err) == codes.Unimplemented {
			return errTooOld
		}
		return clean(err)
	})
	return out, err
}

// tooOld words errTooOld for the job, with the fix.
func (c *client) tooOld(job string, err error) error {
	if errors.Is(err, errTooOld) {
		return fmt.Errorf("the plugin %s is too old to explain %s: update it, or run the command without --explain", c.info.Key, job)
	}
	return err
}

func (c *client) ExplainPower(inst job.Instance, a job.Action, wait bool) ([]job.Step, error) {
	ctx, cancel := short()
	defer cancel()
	r, err := callNew(ctx, c.c, func(ctx context.Context, rpc cloudv1.CloudClient) (*cloudv1.ExplainResponse, error) {
		return rpc.ExplainPower(ctx, &cloudv1.ExplainPowerRequest{Instance: instanceToPB(inst), Action: string(a), Wait: wait})
	})
	if err != nil {
		return nil, c.tooOld(string(a), err)
	}
	return stepsFromPB(r.GetSteps()), nil
}

func (c *client) ExplainList(f job.ListFilter) ([]job.Step, error) {
	ctx, cancel := short()
	defer cancel()
	r, err := callNew(ctx, c.c, func(ctx context.Context, rpc cloudv1.CloudClient) (*cloudv1.ExplainResponse, error) {
		return rpc.ExplainList(ctx, &cloudv1.ExplainListRequest{State: f.State, Opts: valuesToPB(f.Opts)})
	})
	if err != nil {
		return nil, c.tooOld("ls", err)
	}
	return stepsFromPB(r.GetSteps()), nil
}

// ExplainFind only saves a lookup. Any failure, an old plugin too, gives
// false, so the builder looks the instance up.
func (c *client) ExplainFind(ref string) (job.Instance, bool) {
	ctx, cancel := short()
	defer cancel()
	r, err := callNew(ctx, c.c, func(ctx context.Context, rpc cloudv1.CloudClient) (*cloudv1.ExplainFindResponse, error) {
		return rpc.ExplainFind(ctx, &cloudv1.ExplainFindRequest{Ref: ref})
	})
	if err != nil || !r.GetEnough() {
		return job.Instance{}, false
	}
	return instanceFromPB(r.GetInstance()), true
}

// preparerPart adds job.Preparer to a client whose plugin has that part.
type preparerPart struct{ c *client }

func (p preparerPart) Script(params job.PrepareParams) (string, error) {
	ctx, cancel := short()
	defer cancel()
	r, err := call(ctx, p.c.c, func(ctx context.Context, rpc cloudv1.CloudClient) (*cloudv1.ScriptResponse, error) {
		return rpc.Script(ctx, &cloudv1.ScriptRequest{Params: &cloudv1.PrepareParams{User: params.User, Port: int64(params.Port)}})
	})
	return r.GetScript(), err
}

func (p preparerPart) Prepare(ctx context.Context, inst job.Instance, params job.PrepareParams) (job.Setup, error) {
	r, err := call(ctx, p.c.c, func(ctx context.Context, rpc cloudv1.CloudClient) (*cloudv1.PrepareResponse, error) {
		return rpc.Prepare(ctx, &cloudv1.PrepareRequest{
			Instance: instanceToPB(inst), Params: &cloudv1.PrepareParams{User: params.User, Port: int64(params.Port)},
		})
	})
	if err != nil {
		return job.Setup{}, err
	}
	token := r.GetToken()
	return job.Setup{
		Script: r.GetScript(), Plan: r.GetPlan(), Place: r.GetPlace(), Policy: r.GetPolicy(),
		Run: func(ctx context.Context) (string, string, error) {
			out, err := call(ctx, p.c.c, func(ctx context.Context, rpc cloudv1.CloudClient) (*cloudv1.RunSetupResponse, error) {
				return rpc.RunSetup(ctx, &cloudv1.RunSetupRequest{Token: token})
			})
			return out.GetStdout(), out.GetStderr(), err
		},
	}, nil
}

// proxierPart adds job.Proxier to a client whose plugin has that part.
type proxierPart struct{ c *client }

func (p proxierPart) Proxy(ctx context.Context, instance, port, user, publicKey string) (job.Command, error) {
	r, err := call(ctx, p.c.c, func(ctx context.Context, rpc cloudv1.CloudClient) (*cloudv1.ProxyResponse, error) {
		return rpc.Proxy(ctx, &cloudv1.ProxyRequest{Instance: instance, Port: port, User: user, PublicKey: publicKey})
	})
	return commandFromPB(r.GetCommand()), err
}

func (p proxierPart) CheckProxy(instance, port string) error {
	ctx, cancel := short()
	defer cancel()
	_, err := call(ctx, p.c.c, func(ctx context.Context, rpc cloudv1.CloudClient) (*cloudv1.CheckProxyResponse, error) {
		return rpc.CheckProxy(ctx, &cloudv1.CheckProxyRequest{Instance: instance, Port: port})
	})
	return err
}

// forHost is call for a request that holds a host entry, so each method need not convert it.
func forHost[T any](ctx context.Context, c caller, h sshrun.Host, fn func(context.Context, cloudv1.CloudClient, *cloudv1.Host) (T, error)) (T, error) {
	pb := hostToPB(h)
	return call(ctx, c, func(ctx context.Context, rpc cloudv1.CloudClient) (T, error) { return fn(ctx, rpc, pb) })
}

// sshPart is the sshrun.Reacher of a plugin. A tunnel or sync loop keeps no
// handle that it could close, so the caller decides when the plugin stops.
type sshPart struct{ c caller }

func (s sshPart) CheckHost(h sshrun.Host) error {
	ctx, cancel := short()
	defer cancel()
	_, err := call(ctx, s.c, func(ctx context.Context, rpc cloudv1.CloudClient) (*cloudv1.CheckHostResponse, error) {
		return rpc.CheckHost(ctx, &cloudv1.CheckHostRequest{Host: hostToPB(h)})
	})
	return err
}

func (s sshPart) CheckCredentials(ctx context.Context, h sshrun.Host) error {
	_, err := call(ctx, s.c, func(ctx context.Context, rpc cloudv1.CloudClient) (*cloudv1.CheckCredentialsResponse, error) {
		return rpc.CheckCredentials(ctx, &cloudv1.CheckCredentialsRequest{Host: hostToPB(h)})
	})
	return err
}

func (s sshPart) LookupIP(ctx context.Context, h sshrun.Host) (sshrun.IP, error) {
	r, err := forHost(ctx, s.c, h, func(ctx context.Context, rpc cloudv1.CloudClient, pb *cloudv1.Host) (*cloudv1.LookupIPResponse, error) {
		return rpc.LookupIP(ctx, &cloudv1.LookupIPRequest{Host: pb})
	})
	return sshrun.IP{Address: r.GetAddress(), Private: r.GetPrivate()}, err
}

func (s sshPart) Addresses(ctx context.Context, h sshrun.Host) (sshrun.Addresses, error) {
	r, err := forHost(ctx, s.c, h, func(ctx context.Context, rpc cloudv1.CloudClient, pb *cloudv1.Host) (*cloudv1.AddressesResponse, error) {
		return rpc.Addresses(ctx, &cloudv1.AddressesRequest{Host: pb})
	})
	if err != nil {
		return sshrun.Addresses{}, err
	}
	return sshrun.Addresses{Private: r.GetPrivate(), Public: r.GetPublic()}, nil
}

func (s sshPart) PushKey(ctx context.Context, h sshrun.Host, user, publicKey string) error {
	_, err := call(ctx, s.c, func(ctx context.Context, rpc cloudv1.CloudClient) (*cloudv1.PushKeyResponse, error) {
		return rpc.PushKey(ctx, &cloudv1.PushKeyRequest{Host: hostToPB(h), User: user, PublicKey: publicKey})
	})
	return err
}

func (s sshPart) KeyFile() string {
	ctx, cancel := short()
	defer cancel()
	r, _ := call(ctx, s.c, func(ctx context.Context, rpc cloudv1.CloudClient) (*cloudv1.KeyFileResponse, error) {
		return rpc.KeyFile(ctx, &cloudv1.KeyFileRequest{})
	})
	return r.GetPath()
}

// perCall starts a fresh plugin for each call and stops it after the call.
type perCall struct{ open func() (*Process, error) }

func (p perCall) do(ctx context.Context, fn func(context.Context, cloudv1.CloudClient) error) error {
	proc, err := p.open()
	if err != nil {
		return err
	}
	defer proc.Close()
	return fn(ctx, proc.RPC)
}

// shared starts the plugin at the first call and keeps it until Close. One
// command then talks to one plugin process, not one for each call.
type shared struct {
	open func() (*Process, error)
	mu   sync.Mutex
	proc *Process
}

func (s *shared) do(ctx context.Context, fn func(context.Context, cloudv1.CloudClient) error) error {
	s.mu.Lock()
	if s.proc == nil {
		p, err := s.open()
		if err != nil {
			s.mu.Unlock()
			return err
		}
		s.proc = p
	}
	rpc := s.proc.RPC
	s.mu.Unlock()
	return fn(ctx, rpc)
}

// Close stops the plugin. The next call starts a new process.
func (s *shared) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.proc != nil {
		s.proc.Close()
		s.proc = nil
	}
}
