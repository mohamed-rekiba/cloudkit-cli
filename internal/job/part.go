package job

import (
	"context"
	"strconv"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshrun"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshsetup"
)

// A cloud part is a small interface. Its types hold plain data only (strings,
// numbers, and lists of them), because a plugin must send them over gRPC.
// Each part converts the types of its own SDK into the types of this package.
// A part never exists only to forward a call: the builder would gain nothing
// from it.

// Values holds the flags that a cloud declared, by flag name. A flag that the
// user did not set has no key. A flag the user repeated has one item for each
// use, in order.
type Values map[string][]string

// String returns the last value, so a later flag wins over an earlier one.
// It returns "" for a flag that was not set.
func (v Values) String(name string) string {
	if l := v[name]; len(l) > 0 {
		return l[len(l)-1]
	}
	return ""
}

// Strings returns all values in the order of the command line.
func (v Values) Strings(name string) []string { return v[name] }

// Bool reads a FlagBool flag. It returns false for a flag that was not set,
// and for a value that is not a bool.
func (v Values) Bool(name string) bool {
	b, err := strconv.ParseBool(v.String(name))
	return err == nil && b
}

// FlagType tells the builder which cobra flag to add.
type FlagType string

// The flag types that a cloud part can ask for.
const (
	FlagString  FlagType = "string"
	FlagStrings FlagType = "strings"
	FlagBool    FlagType = "bool"
	FlagInt     FlagType = "int"
)

// Flag describes one extra flag of a cloud. It is plain data, so a plugin can
// send it over gRPC.
type Flag struct {
	// Job names the command that gets the flag, such as "ls" or "ssh".
	Job   string
	Name  string
	Usage string
	Type  FlagType
	// Default is the value as text, such as "8080". Empty means no default.
	Default string
	// Exclusive lists the flags of the same command that the user must not set
	// together with this one.
	Exclusive []string
	// Pick lists the values of a string flag that names a cloud object, such
	// as --rds. The flag then completes from it, and a bare flag shows it as a
	// pick list. Nil makes a plain flag. A plugin cannot set it yet.
	Pick *Lookup
}

// Info describes how a cloud looks in the commands and the help text.
type Info struct {
	// Key is the id of the cloud, such as "aws".
	Key string
	// Badge is the label at the top of a screen, such as "AWS".
	Badge string
	// Group is the name of the command group, such as "ec2".
	Group string
	// Path is the full command line of the group, such as "ck aws ec2". Hints
	// and examples start with it.
	Path string
	// Short is the one-line help of the group.
	Short string
	// Long is the full help of the group.
	Long string
	// Tools lists the programs on PATH that the cloud needs.
	Tools []run.Tool
	// CallsTool is true when each call to the cloud starts a tool, as GCP does
	// with gcloud. Then every instance command checks Tools first. Otherwise
	// the cloud uses an SDK, and only the commands that start a tool (ssh,
	// port-forward, tunnel, sync, and proxy) check Tools.
	CallsTool bool
	// CompleteIDs adds the instance ID to the completions next to the name.
	CompleteIDs bool
	// OwnKey is true when Cloud Kit owns the key of an entry: host add makes a
	// key pair and host rm deletes it. When false, the cloud tool owns the key
	// (gcloud does), and Cloud Kit never touches it.
	OwnKey bool
	// HostHelp and UserHelp are the usage text of --host and --user for host add.
	HostHelp, UserHelp string
	// PortVia ends the done line of a port forward, such as " through IAP".
	PortVia string
	// Text holds help for the commands whose words depend on the cloud. The key
	// is the job: "restart", "ssh", "port-forward", "tunnel", "sync", and so on.
	Text map[string]Text
	// Via names the way in to an instance, for the help text, such as "SSM".
	Via string
}

// Text is the help of one command. A cloud sets it where the shared help text
// would be wrong.
type Text struct {
	Short, Long, Example string
	// Wait is the usage text of --wait. Only power commands have the flag.
	Wait string
}

// Finder lets the builder see the instances of a cloud. Each instance command
// needs it.
type Finder interface {
	// List returns the instances that match f. A zero filter matches all.
	List(ctx context.Context, f ListFilter) ([]Instance, error)
	// Find returns every instance that ref names, by name or by ID. A cloud
	// may answer from what ref already tells it, with only the name and the
	// zone, when that saves a round trip.
	Find(ctx context.Context, ref string) ([]Instance, error)
	// Place says which account and region the cloud looks at, such as
	// "my-profile · us-east-1". Screens show it. It makes no call and may be
	// empty.
	Place() string
}

// ListFilter narrows the instances that ls shows.
type ListFilter struct {
	State string
	// Opts holds the flags that the cloud added to ls.
	Opts Values
}

// Action is one of the three power changes.
type Action string

// The power actions that the builder offers.
const (
	ActionStart   Action = "start"
	ActionStop    Action = "stop"
	ActionRestart Action = "restart"
)

// Change is what a power action did. Fields sets the columns of the table
// and the keys of the JSON, in the same order.
type Change struct {
	Previous, Current State
	// Note is one sentence for the user, or "" for none.
	Note   string
	Fields []ChangeField
}

// ChangeField is one value of a Change. It is a table column and a JSON key.
type ChangeField struct {
	Key, Header string
	// Value is a string, a bool, or a number, so both outputs can show it.
	Value any
}

// Power lets the builder change the state of an instance.
type Power interface {
	// Power runs a on inst. With wait it blocks until the instance reaches
	// the end state of the action.
	Power(ctx context.Context, inst Instance, a Action, wait bool) (Change, error)
	// Waits says that the call itself blocks until the work is done. A long
	// wait needs no deadline, so the user ends it with Ctrl+C.
	Waits(a Action, wait bool) bool
}

// Command is a program and its arguments, ready to run.
type Command struct {
	Tool string
	Args []string
}

// Step is the --explain step of c.
func (c Command) Step() Step { return Step{Tool: c.Tool, Args: c.Args} }

// Shell lets the builder open a shell on an instance.
type Shell interface {
	// Shell returns the command that opens a shell. With a non-empty command it
	// runs that command instead.
	Shell(inst Instance, command string, opts Values) (Command, error)
}

// Forward is the plan of one port forward.
type Forward struct {
	Remote, Local int
	// Host is a remote host that the instance connects to, or "" to forward to
	// the instance.
	Host string
	Opts Values
}

// Forwarder lets the builder forward a port through an instance.
type Forwarder interface {
	// Destination fills in the host and the ports from the flags. It may call
	// the cloud, for example to look up a database by name.
	Destination(ctx context.Context, in Forward) (Forward, error)
	// ForwardCommand returns the command that runs forward f through inst.
	ForwardCommand(inst Instance, f Forward) (Command, error)
	// Login makes sure that the credentials work. It signs in when they do not.
	Login(ctx context.Context) error
}

// SSH lets the builder start a tunnel and a sync through the cloud.
type SSH interface {
	SSH() sshrun.Reacher
}

// HostParams is what the user chose for host add.
type HostParams struct {
	Host, User string
	Tunnel     bool
	Port       int
}

// HostPlan is the part of host add that only the cloud knows: the entry, and
// the key check and the notes that go with it.
type HostPlan struct {
	Entry sshsetup.Entry
	// KeyFile is a key that the cloud tool owns, such as the key of gcloud. Host
	// add warns when the file is missing, and Warning says how to fix it.
	KeyFile string
	// Note is one sentence for the end of the screen, or "" for none.
	Note string
	// Warning is the fix to show when KeyFile does not exist.
	Warning string
}

// Hoster lets the builder plan a host entry.
type Hoster interface {
	// DefaultHost gives the default of --host. For a tunnel it is also the
	// entry that `tunnel` uses when the user names none, such as
	// "ec2-tunnel".
	DefaultHost(tunnel bool) string
	// DefaultUser gives the default of --user and a note on how it chose, or
	// "". The cloud reads its own environment. A plugin reads the one it
	// inherits from ck.
	DefaultUser(tunnel bool) (user, note string, err error)
	// HostPlan makes the entry for inst. It may call the cloud.
	HostPlan(ctx context.Context, inst Instance, p HostParams) (HostPlan, error)
}

// Preparer is an optional part. It sets up an instance for a tunnel. Only EC2
// has it: gcloud puts the key on a GCE instance by itself. The builder finds
// it with a type assertion.
type Preparer interface {
	// Script returns the setup script and makes no cloud call, so a dry run can
	// print it.
	Script(p PrepareParams) (string, error)
	// Prepare checks inst and returns a Setup. It does not run the script. The
	// caller runs it after the user agrees.
	Prepare(ctx context.Context, inst Instance, p PrepareParams) (Setup, error)
}

// PrepareParams holds the flags of the prepare command.
type PrepareParams struct {
	User string
	Port int
}

// Setup is a checked run of the script that waits for the user to agree.
type Setup struct {
	// Script is the text that Run sends to the instance.
	Script string
	// Plan lists the changes that the script makes, one for each line.
	Plan []string
	// Place names the account and region for the title of the screen.
	Place string
	// Run sends the script and returns what it printed.
	Run func(ctx context.Context) (stdout, stderr string, err error)
	// Policy is the IAM policy text for the developers who use the instance.
	Policy string
}

// Proxier is an optional part. It is the ProxyCommand of a host entry. Only
// EC2 has it: gcloud and IAP do this for GCE. The builder finds it with a type
// assertion.
type Proxier interface {
	// Proxy pushes the public key to the instance, then returns the command that
	// carries the ssh traffic.
	Proxy(ctx context.Context, instance, port, user, publicKey string) (Command, error)
	// CheckProxy validates the arguments before any cloud call, so a bad entry
	// fails fast.
	CheckProxy(instance, port string) error
}

// Flagger is an optional part. A cloud implements it to add flags.
type Flagger interface {
	Flags() []Flag
}

// Step is one thing that a job would do under --explain: a native command,
// or a note for a job with none.
type Step = app.Step

// Explainer is a core part. It says what a job of the cloud would do, for
// --explain, and makes no call. Each cloud gives its own steps, and the
// builder decides when to stop and how to print them.
type Explainer interface {
	// ExplainPower says what Power would do for inst.
	ExplainPower(inst Instance, a Action, wait bool) ([]Step, error)
	// ExplainList says what List would call for f.
	ExplainList(f ListFilter) ([]Step, error)
	// ExplainFind says whether ref alone fills in the command, such as a
	// full instance ID. Then it returns the instance, and the builder makes no
	// lookup. An empty ref is never enough.
	ExplainFind(ref string) (Instance, bool)
}
