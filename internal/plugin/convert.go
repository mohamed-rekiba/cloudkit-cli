package plugin

import (
	"maps"
	"slices"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/job"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/plugin/cloudv1"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshrun"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshsetup"
)

// The functions below map the types of package job to protocol messages and
// back. The server and the client share them, so both sides read a message
// the same way.

func instanceToPB(i job.Instance) *cloudv1.Instance {
	p := &cloudv1.Instance{
		Cloud: i.Cloud, Name: i.Name, Id: i.ID, State: string(i.State), Type: i.Type,
		PrivateIp: i.PrivateIP, PublicIp: i.PublicIP, Zone: i.Zone, Labels: i.Labels,
	}
	if !i.Created.IsZero() {
		p.Created = timestamppb.New(i.Created)
	}
	return p
}

func instanceFromPB(p *cloudv1.Instance) job.Instance {
	i := job.Instance{
		Cloud: p.GetCloud(), Name: p.GetName(), ID: p.GetId(), State: job.State(p.GetState()), Type: p.GetType(),
		PrivateIP: p.GetPrivateIp(), PublicIP: p.GetPublicIp(), Zone: p.GetZone(),
	}
	if p.GetCreated() != nil {
		i.Created = p.GetCreated().AsTime()
	}
	if len(p.GetLabels()) > 0 {
		i.Labels = maps.Clone(p.GetLabels())
	}
	return i
}

func instancesToPB(list []job.Instance) []*cloudv1.Instance {
	out := make([]*cloudv1.Instance, len(list))
	for i, inst := range list {
		out[i] = instanceToPB(inst)
	}
	return out
}

func instancesFromPB(list []*cloudv1.Instance) []job.Instance {
	out := make([]job.Instance, len(list))
	for i, inst := range list {
		out[i] = instanceFromPB(inst)
	}
	return out
}

func valuesToPB(v job.Values) *cloudv1.Values {
	p := &cloudv1.Values{Flags: map[string]*cloudv1.StringList{}}
	for k, l := range v {
		p.Flags[k] = &cloudv1.StringList{Values: slices.Clone(l)}
	}
	return p
}

func valuesFromPB(p *cloudv1.Values) job.Values {
	v := job.Values{}
	for k, l := range p.GetFlags() {
		v[k] = slices.Clone(l.GetValues())
	}
	return v
}

func commandToPB(c job.Command) *cloudv1.Command {
	return &cloudv1.Command{Tool: c.Tool, Args: c.Args}
}

func commandFromPB(p *cloudv1.Command) job.Command {
	return job.Command{Tool: p.GetTool(), Args: slices.Clone(p.GetArgs())}
}

func stepsToPB(steps []job.Step) []*cloudv1.Step {
	out := make([]*cloudv1.Step, len(steps))
	for i, s := range steps {
		out[i] = &cloudv1.Step{Tool: s.Tool, Args: s.Args, Note: s.Note}
	}
	return out
}

func stepsFromPB(p []*cloudv1.Step) []job.Step {
	out := make([]job.Step, len(p))
	for i, s := range p {
		out[i] = job.Step{Tool: s.GetTool(), Args: slices.Clone(s.GetArgs()), Note: s.GetNote()}
	}
	return out
}

func forwardToPB(f job.Forward) *cloudv1.Forward {
	return &cloudv1.Forward{Remote: int64(f.Remote), Local: int64(f.Local), Host: f.Host, Opts: valuesToPB(f.Opts)}
}

func forwardFromPB(p *cloudv1.Forward) job.Forward {
	return job.Forward{Remote: int(p.GetRemote()), Local: int(p.GetLocal()), Host: p.GetHost(), Opts: valuesFromPB(p.GetOpts())}
}

func hostToPB(h sshrun.Host) *cloudv1.Host {
	p := &cloudv1.Host{
		Alias: h.Alias, HostName: h.HostName, User: h.User, ProxyCommand: h.ProxyCommand,
		IdentityFiles: h.IdentityFiles,
	}
	for _, f := range h.RemoteForwards {
		p.RemoteForwards = append(p.RemoteForwards, &cloudv1.RemoteForward{Bind: f.Bind, Port: f.Port, Target: f.Target})
	}
	return p
}

func hostFromPB(p *cloudv1.Host) sshrun.Host {
	h := sshrun.Host{
		Alias: p.GetAlias(), HostName: p.GetHostName(), User: p.GetUser(), ProxyCommand: p.GetProxyCommand(),
		IdentityFiles: slices.Clone(p.GetIdentityFiles()),
	}
	for _, f := range p.GetRemoteForwards() {
		h.RemoteForwards = append(h.RemoteForwards, sshrun.Forward{Bind: f.GetBind(), Port: f.GetPort(), Target: f.GetTarget()})
	}
	return h
}

func changeToPB(c job.Change) *cloudv1.Change {
	p := &cloudv1.Change{Previous: string(c.Previous), Current: string(c.Current), Note: c.Note}
	for _, f := range c.Fields {
		pf := &cloudv1.ChangeField{Key: f.Key, Header: f.Header}
		switch v := f.Value.(type) {
		case bool:
			pf.Value = &cloudv1.ChangeField_Flag{Flag: v}
		case int:
			pf.Value = &cloudv1.ChangeField_Integer{Integer: int64(v)}
		case int64:
			pf.Value = &cloudv1.ChangeField_Integer{Integer: v}
		case float64:
			pf.Value = &cloudv1.ChangeField_Number{Number: v}
		case string:
			pf.Value = &cloudv1.ChangeField_Text{Text: v}
		default:
			// The oneof has no case for other types. Send empty text, not a
			// failure, so one odd field does not break the whole answer.
			pf.Value = &cloudv1.ChangeField_Text{Text: ""}
		}
		p.Fields = append(p.Fields, pf)
	}
	return p
}

func changeFromPB(p *cloudv1.Change) job.Change {
	c := job.Change{Previous: job.State(p.GetPrevious()), Current: job.State(p.GetCurrent()), Note: p.GetNote()}
	for _, f := range p.GetFields() {
		cf := job.ChangeField{Key: f.GetKey(), Header: f.GetHeader()}
		switch v := f.GetValue().(type) {
		case *cloudv1.ChangeField_Flag:
			cf.Value = v.Flag
		case *cloudv1.ChangeField_Integer:
			cf.Value = v.Integer
		case *cloudv1.ChangeField_Number:
			cf.Value = v.Number
		case *cloudv1.ChangeField_Text:
			cf.Value = v.Text
		}
		c.Fields = append(c.Fields, cf)
	}
	return c
}

func infoToPB(i job.Info) *cloudv1.Info {
	p := &cloudv1.Info{
		Key: i.Key, Badge: i.Badge, Group: i.Group, Path: i.Path, Short: i.Short, Long: i.Long,
		CallsTool: i.CallsTool, CompleteIds: i.CompleteIDs, OwnKey: i.OwnKey,
		HostHelp: i.HostHelp, UserHelp: i.UserHelp, PortVia: i.PortVia,
		Via: i.Via, Text: map[string]*cloudv1.Text{},
	}
	for _, t := range i.Tools {
		p.Tools = append(p.Tools, &cloudv1.Tool{Name: t.Name, Hint: t.Hint})
	}
	for k, t := range i.Text {
		p.Text[k] = &cloudv1.Text{Short: t.Short, Long: t.Long, Example: t.Example, Wait: t.Wait}
	}
	return p
}

func infoFromPB(p *cloudv1.Info) job.Info {
	i := job.Info{
		Key: p.GetKey(), Badge: p.GetBadge(), Group: p.GetGroup(), Path: p.GetPath(), Short: p.GetShort(), Long: p.GetLong(),
		CallsTool: p.GetCallsTool(), CompleteIDs: p.GetCompleteIds(), OwnKey: p.GetOwnKey(),
		HostHelp: p.GetHostHelp(), UserHelp: p.GetUserHelp(), PortVia: p.GetPortVia(),
		Via: p.GetVia(), Text: map[string]job.Text{},
	}
	i.Tools = toolsFromPB(p.GetTools())
	for k, t := range p.GetText() {
		i.Text[k] = job.Text{Short: t.GetShort(), Long: t.GetLong(), Example: t.GetExample(), Wait: t.GetWait()}
	}
	return i
}

func toolsFromPB(list []*cloudv1.Tool) []run.Tool {
	var out []run.Tool
	for _, t := range list {
		out = append(out, run.Tool{Name: t.GetName(), Hint: t.GetHint()})
	}
	return out
}

func flagsToPB(list []job.Flag) []*cloudv1.Flag {
	var out []*cloudv1.Flag
	for _, f := range list {
		out = append(out, &cloudv1.Flag{
			Job: f.Job, Name: f.Name, Usage: f.Usage, Type: string(f.Type), Default: f.Default, Exclusive: f.Exclusive,
		})
	}
	return out
}

func flagsFromPB(list []*cloudv1.Flag) []job.Flag {
	var out []job.Flag
	for _, f := range list {
		out = append(out, job.Flag{
			Job: f.GetJob(), Name: f.GetName(), Usage: f.GetUsage(), Type: job.FlagType(f.GetType()),
			Default: f.GetDefault(), Exclusive: slices.Clone(f.GetExclusive()),
		})
	}
	return out
}

func entryToPB(e sshsetup.Entry) *cloudv1.HostEntry {
	p := &cloudv1.HostEntry{Host: e.Host}
	for _, o := range e.Options {
		p.Options = append(p.Options, &cloudv1.Option{Key: o.Key, Value: o.Value})
	}
	return p
}

func entryFromPB(p *cloudv1.HostEntry) sshsetup.Entry {
	e := sshsetup.Entry{Host: p.GetHost()}
	for _, o := range p.GetOptions() {
		e.Options = append(e.Options, sshsetup.Option{Key: o.GetKey(), Value: o.GetValue()})
	}
	return e
}

// callTimeout bounds a call whose cloud part method takes no context. Without
// it, a stuck plugin would block ck forever.
const callTimeout = 30 * time.Second
