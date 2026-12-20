package sshrun

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// Reacher is the part of a tunnel or a sync that depends on the cloud: it
// checks the host entry and the credentials, and finds the address of the
// instance. Each cloud implements it, so this package knows no cloud.
type Reacher interface {
	// CheckHost checks that the entry names an instance of this cloud.
	CheckHost(h Host) error
	// CheckCredentials checks the credentials that the ProxyCommand uses,
	// and logs in when the session has expired. A login can take long, and
	// it must run before the first try, because ssh has no terminal for it.
	CheckCredentials(ctx context.Context, h Host) error
	// LookupIP finds the IP address of the instance. The banner shows it,
	// so the user sees where the tunnel goes. A failure is not fatal.
	LookupIP(ctx context.Context, h Host) (IP, error)
	// Addresses finds the private and the public IP of the instance, for
	// a sync with --direct. A field is empty when the instance has none.
	Addresses(ctx context.Context, h Host) (Addresses, error)
	// PushKey makes the instance accept the public key for the OS user, for
	// a short time. A cloud that puts the key on the instance by itself does
	// nothing.
	PushKey(ctx context.Context, h Host, user, publicKey string) error
	// KeyFile is the private key of the entry when the cloud sets it. Empty
	// means the IdentityFile of the entry.
	KeyFile() string
}

// Addresses are the IP addresses of an instance. A field is empty when the
// instance has no such address.
type Addresses struct {
	Private, Public string
}

// IP is the address of an instance, as the banner shows it.
type IP struct {
	Address string
	Private bool // true when only a host inside the network can reach it
}

// Client runs tunnels and syncs over an SSH host entry. Every field with a
// real-world effect (runner, clock, folders) is a field, so a test sets a
// fake.
type Client struct {
	Runner run.Runner
	Cloud  Reacher
	Tools  []run.Tool // tools that the cloud needs, such as aws
	// Resolve picks the cloud part and its tools for each entry, from the
	// entry itself. When it is set, Cloud and Tools are not used. `ck sync`
	// sets it, because its two sides can be on different clouds.
	Resolve func(h Host) (Reacher, []run.Tool, error)
	// CacheDir is the cache folder of Cloud Kit. A sync between two hosts
	// keeps its relay folder under it.
	CacheDir string
	// Home is the home folder. It expands the ~ in the path of a key.
	Home string
	// AgentSocket is $SSH_AUTH_SOCK, the ssh-agent of this machine. A direct
	// sync needs it.
	AgentSocket string
	UI          *ui.UI
	Loop        *Loop
	// Clock drives the live status line. The zero value is the real time.
	Clock   ui.Clock
	LockDir string // empty means os.TempDir()
	// Timeout limits each short call, not a tunnel or a sync. 0 means
	// run.DefaultTimeout.
	Timeout time.Duration
	// Name is the command group for the title of the rail, such as "ec2" for
	// "ec2 tunnel". Empty means no group, as for `ck sync`.
	Name string
	// Verbose shows the output of rsync on the rail. Without it, the output
	// is held and only a failure shows it.
	Verbose bool
	// CloudOf names the cloud that owns the ProxyCommand of a host entry,
	// such as "aws", or returns "". The list of clouds supplies it, because
	// this package knows no cloud. A nil CloudOf names no cloud, so a badge
	// has no cloud name.
	CloudOf func(proxy string) string
	// Explain shows the commands that a tunnel or a sync would run, in order,
	// and closes the rail. When it is set, the client changes nothing: it takes
	// no lock, makes no folder, pushes no key, and starts no loop. The checks
	// that only read still run. A nil Explain runs the commands.
	Explain func(cmds ...run.Cmd) error
}

// cloudOf names the cloud of a ProxyCommand, or "".
func (c *Client) cloudOf(proxy string) string {
	if c.CloudOf == nil {
		return ""
	}
	return c.CloudOf(proxy)
}

// sshOptions keep a dead link from hanging. ssh sends a probe every 10
// seconds and ends the link after 3 missed ones, so about 30 seconds of
// silence end a try, and the loop can try again.
var sshOptions = []string{"-o", "ServerAliveInterval=10", "-o", "ServerAliveCountMax=3"}

// connectTimeout ends a connect that takes more than 20 seconds. Without it,
// ssh waits for the system TCP timeout.
const connectTimeout = "ConnectTimeout=20"

// portFailed is the text that ssh prints when the instance refuses the
// forward. With ExitOnForwardFailure, ssh then exits with 255, the same code
// as a dropped link, so the text is the only way to tell them apart.
const portFailed = "remote port forwarding failed"

// seenLimit is how much of the stderr of ssh a tunnel keeps. ssh prints the
// port failure at the start of a try, so the head is enough.
const seenLimit = 4096

// Tunnel opens the RemoteForward of the entry and reconnects when the link
// drops. Ctrl+C is the normal close, so it returns nil.
func (c *Client) Tunnel(ctx context.Context, alias string) error {
	h, cloud, err := c.prepare(ctx, alias, run.SSH)
	if err != nil {
		return err
	}
	if len(h.RemoteForwards) == 0 {
		return fmt.Errorf("no RemoteForward found for %q in ~/.ssh/config. A tunnel needs one, such as: RemoteForward 0.0.0.0:8080 localhost:8080", alias)
	}
	if c.Explain == nil {
		lock, err := c.lock(TunnelLock(alias), "a tunnel for "+quoteName(alias))
		if err != nil {
			return err
		}
		defer func() { _ = lock.Release() }()
	}
	f := h.RemoteForwards[0]
	c.begin(h, "tunnel", alias+"  :"+f.Port+" → "+f.Target)
	if c.Explain != nil {
		// The check and the IP only say yes or no and fill the banner. Neither
		// is a word of the command, so --explain skips both.
		if f.Bind == "" || f.Bind == "localhost" || f.Bind == "127.0.0.1" {
			c.UI.Warn("the forward binds to the loopback of the instance only. Other hosts cannot reach it.")
		}
		return c.Explain(run.Cmd{Name: "ssh", Args: tunnelArgs(alias)})
	}
	if err := c.checkCredentials(ctx, cloud, h); err != nil {
		return err
	}

	ip := c.lookupIP(ctx, cloud, h)
	if c.UI.RailOpen() {
		c.UI.Info("%s:%s (%s) → %s", ip.Address, f.Port, ipKind(ip), f.Target)
	} else {
		c.UI.Info("\nStarting tunnel via %s (%s)", alias, c.describe(h))
		c.UI.Info("  %s:%s (%s) -> %s", ip.Address, f.Port, ipKind(ip), f.Target)
	}
	if f.Bind == "" || f.Bind == "localhost" || f.Bind == "127.0.0.1" {
		c.UI.Warn("the forward binds to the loopback of the instance only. Other hosts cannot reach it.")
	}
	if !c.UI.RailOpen() {
		c.UI.Info("  Press Ctrl+C to close.\n")
	}

	seen := &headBuffer{limit: seenLimit}
	// ssh writes through the status writer, so its output scrolls above the
	// live status line and does not tear it.
	st := c.UI.NewStatus(c.Clock)
	ports := ":" + f.Port + " → " + f.Target
	facts := ports
	if ip.Address != "" {
		facts = ip.Address + ports
	}
	st.Begin(c.cloudOf(h.ProxyCommand), "tunnel", alias, facts)
	stop := st.Start(ctx)
	defer stop()
	err = c.Loop.Run(ctx, Job{
		Name: "Tunnel", Tool: "ssh", Classify: SSHOutcome, Status: st,
		Try: func(ctx context.Context) error {
			st.Connecting(alias, ports, "  Connecting. The tunnel is up when no errors follow.")
			seen.Reset()
			return c.Runner.Run(ctx, run.Cmd{Name: "ssh", Args: tunnelArgs(alias), Stdin: c.UI.In, Stdout: st.Writer(), Stderr: io.MultiWriter(st.Writer(), seen)})
		},
		// A new try cannot fix a port that another session holds. A loop that
		// went on would take the port when the other session frees it.
		Fatal: func() error {
			if !strings.Contains(seen.String(), portFailed) {
				return nil
			}
			return fmt.Errorf("another session holds port %s on the instance. A dead session of your own closes within about 90 seconds. Ask your team if someone else has a tunnel open, then start the tunnel again", f.Port)
		},
	})
	st.Finish(err != nil && !errors.Is(err, context.Canceled))
	stop() // end the status line before the closing message
	if errors.Is(err, context.Canceled) {
		if c.UI.RailOpen() {
			_ = c.UI.End(ui.MarkStop, "closed", "")
		} else if !st.Live() {
			c.UI.Info("\nTunnel closed.")
		}
		return nil
	}
	return err
}

// tunnelArgs are the ssh arguments of one try of a tunnel. A forward that
// fails ends ssh, so the loop sees it.
func tunnelArgs(alias string) []string {
	args := append([]string{"-N"}, sshOptions...)
	return append(args, "-o", "ExitOnForwardFailure=yes", "-o", connectTimeout, alias)
}

// SyncOptions are the flags and paths of a sync. A path of the form
// host:path is remote.
type SyncOptions struct {
	Source, Dest string
	Watch        bool
	Delete       bool
	DryRun       bool
	Excludes     []string
	// Direct copies from the first instance to the second with rsync on
	// the first, so the data skips this machine. Via picks the address of
	// the second: "private" (the default, when empty) or "public".
	Direct bool
	Via    string
}

// remotePath matches the host: start of a remote path, as rsync reads it. A
// path that starts like this is remote, even a Windows path such as C:\x, so
// the user writes ./C:\x for a local one.
var remotePath = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*:`)

// IsRemote reports whether path has the form host:path, as rsync reads it. A
// local path with a colon needs a ./ prefix, such as ./a:b.
func IsRemote(path string) bool { return remotePath.MatchString(path) }

// Sync runs rsync between a local path and a path on the instance, and tries
// again when the link drops. With Watch, it runs again every 5 seconds until
// Ctrl+C, which is then the normal close. With two remote paths, it copies
// from one instance to the other: see syncTwo.
func (c *Client) Sync(ctx context.Context, o SyncOptions) error {
	if o.Watch && o.DryRun {
		return errors.New("--watch and --dry-run do not work together: a dry run changes nothing, so the watch never ends")
	}
	if err := checkDirect(o); err != nil {
		return err
	}
	var remote, local, direction string
	switch {
	case IsRemote(o.Source) && IsRemote(o.Dest):
		return c.syncTwo(ctx, o)
	case o.Direct:
		return errors.New("--direct needs two remote paths, <ssh-host>:<path> each. With one local path, ck has nothing to copy from one instance to another")
	case IsRemote(o.Source):
		remote, local, direction = o.Source, o.Dest, "pull"
	case IsRemote(o.Dest):
		remote, local, direction = o.Dest, o.Source, "push"
	default:
		return errors.New("source and destination are both local. One or both must be remote (<ssh-host>:<path>)")
	}
	if direction == "push" {
		if _, err := os.Stat(local); err != nil {
			return fmt.Errorf("the local path %q does not exist", local)
		}
	}
	alias, path, _ := strings.Cut(remote, ":")

	h, cloud, err := c.prepare(ctx, alias, run.SSH, run.Rsync)
	if err != nil {
		return err
	}
	if c.Explain == nil {
		lock, err := c.lock(SyncLock(alias, path), "a sync for "+quoteName(remote))
		if err != nil {
			return err
		}
		defer func() { _ = lock.Release() }()
	}
	job := "sync"
	if o.Watch {
		job = "sync --watch"
	}
	right := o.Source + " → " + o.Dest
	if o.Watch {
		right = alias + "  " + right
	}
	c.begin(h, job, right)
	// The check only says yes or no, so --explain skips it.
	if c.Explain == nil {
		if err := c.checkCredentials(ctx, cloud, h); err != nil {
			return err
		}
	}
	if c.Explain != nil {
		// One pass: with --watch, ck runs the same pass again every 5 seconds.
		return c.Explain(run.Cmd{Name: "rsync", Args: rsyncArgs(o, o.Source, o.Dest)})
	}

	if !c.UI.RailOpen() {
		c.UI.Info("\nStarting sync (%s) via %s (%s)", direction, alias, c.describe(h))
		c.UI.Info("  %s -> %s", o.Source, o.Dest)
		if o.Watch {
			c.UI.Info("  Watching: the sync runs again every 5 seconds. Press Ctrl+C to close.")
		}
		c.UI.Info("")
	}
	if o.DryRun && c.UI.RailOpen() {
		c.UI.Info("Dry run: nothing changes")
	}
	if c.UI.RailOpen() && !o.Watch {
		if err := c.railPass(ctx, "Syncing "+o.Source+" → "+o.Dest, "Synced "+o.Source+" → "+o.Dest, o, o.Source, o.Dest); err != nil {
			return err
		}
		return c.UI.End(ui.MarkNone, "", "")
	}

	args := rsyncArgs(o, o.Source, o.Dest)
	rj := Job{Name: "Sync", Tool: "rsync", Classify: RsyncOutcome, Watch: o.Watch}
	stop := func() {}
	var st *ui.Status
	if o.Watch {
		// --stats makes rsync print the files and bytes of a pass. A parser
		// reads the output, and the terminal never shows it.
		args = append([]string{"--stats"}, args...)
		st = c.UI.NewStatus(c.Clock)
		st.Begin(c.cloudOf(h.ProxyCommand), "sync --watch", alias, o.Source+" → "+o.Dest)
		stop = st.Start(ctx)
		rj.Status = st
		rj.Try = c.watchPass(st, alias, local, args)
	} else {
		rj.Try = func(ctx context.Context) error {
			return c.Runner.Run(ctx, run.Cmd{Name: "rsync", Args: args, Stdout: c.UI.Err, Stderr: c.UI.Err})
		}
	}
	err = c.Loop.Run(ctx, rj)
	if st != nil {
		st.Finish(err != nil && !errors.Is(err, context.Canceled))
	}
	stop() // end the status line before the closing message
	if o.Watch && errors.Is(err, context.Canceled) {
		if c.UI.RailOpen() {
			_ = c.UI.End(ui.MarkStop, "closed", "")
		} else if !st.Live() {
			c.UI.Info("\nSync closed.")
		}
		return nil
	}
	return err
}

// watchPass returns the try of a sync with --watch. A clean pass updates the
// status line with the time and the files and bytes that rsync reports. It
// counts code 24 as clean too, as RsyncOutcome does.
func (c *Client) watchPass(st *ui.Status, alias, path string, args []string) func(context.Context) error {
	return func(ctx context.Context) error {
		st.Watching(alias, path)
		var out headBuffer
		out.limit = statsLimit
		err := c.Runner.Run(ctx, run.Cmd{Name: "rsync", Args: args, Stdout: &out, Stderr: st.Writer()})
		if err == nil || RsyncOutcome(run.ExitCode(err)) == Done {
			files, size := parseStats(out.String())
			st.Synced(ui.SyncInfo{At: c.Clock.Time(), Files: files, Bytes: size})
		}
		return err
	}
}

// rsyncArgs are the arguments of one rsync run, with the flags of the sync.
// The remote shell has the keep-alive options, so a dead link ends the run.
func rsyncArgs(o SyncOptions, from, to string) []string {
	return rsyncArgsWith(o, "ssh "+strings.Join(append(sshOptions, "-o", connectTimeout), " "), from, to)
}

// rsyncArgsWith is rsyncArgs with the remote shell command of -e. --partial
// keeps a half sent file, so a try after a drop goes on from there.
func rsyncArgsWith(o SyncOptions, rsh, from, to string) []string {
	args := []string{"-az", "--partial", "-e", rsh}
	for _, e := range o.Excludes {
		args = append(args, "--exclude", e)
	}
	if o.Delete {
		args = append(args, "--delete")
	}
	if o.DryRun {
		args = append(args, "--dry-run")
	}
	return append(args, from, to)
}

// end is one side of a sync between two instances. A is the source and B is
// the destination in the comments of direct.go.
type end struct {
	alias, path string
	host        Host
	cloud       Reacher
}

// syncTwo copies from one instance to another. The paths are the contents of
// the source folder and the destination folder, as with a trailing slash.
// rsync cannot copy between two remote paths, so this function picks the way:
// through the cache folder (syncViaCache), or from the first instance to the
// second (syncDirect).
func (c *Client) syncTwo(ctx context.Context, o SyncOptions) error {
	if o.Watch {
		return errors.New("--watch does not work between two instances: nothing can watch a remote folder")
	}
	src, dst := &end{}, &end{}
	src.alias, src.path, _ = strings.Cut(o.Source, ":")
	dst.alias, dst.path, _ = strings.Cut(o.Dest, ":")
	if src.alias == dst.alias {
		return fmt.Errorf("source and destination both use the SSH host entry %q. A sync between two instances needs two different entries", src.alias)
	}
	if !o.Direct && c.CacheDir == "" {
		return errors.New("no cache folder: set HOME or XDG_CACHE_HOME")
	}
	for _, e := range []*end{src, dst} {
		var err error
		if e.host, e.cloud, err = c.prepare(ctx, e.alias, run.SSH, run.Rsync); err != nil {
			return err
		}
	}

	// Take both locks, in the order of the host names. Two runs that name
	// the same pair in opposite order then cannot each hold one lock and
	// wait for the other.
	ordered := []*end{src, dst}
	slices.SortFunc(ordered, func(x, y *end) int { return strings.Compare(x.alias, y.alias) })
	for _, e := range ordered {
		if c.Explain != nil {
			break // explaining changes nothing, so it takes no lock
		}
		lock, err := c.lock(SyncLock(e.alias, e.path), "a sync for "+quoteName(e.alias+":"+e.path))
		if err != nil {
			return err
		}
		defer func() { _ = lock.Release() }()
	}
	title := o.Source + " → " + o.Dest
	badge := ""
	if k := c.cloudOf(src.host.ProxyCommand); k == c.cloudOf(dst.host.ProxyCommand) {
		badge = strings.ToUpper(k)
	}
	_ = c.UI.Begin(badge, c.title("sync"), title)
	if c.UI.RailOpen() {
		_ = c.UI.Gap()
	}
	for _, e := range []*end{src, dst} {
		if c.Explain != nil {
			break // the checks only say yes or no
		}
		if err := c.checkEnd(ctx, e); err != nil {
			return err
		}
	}

	var err error
	if o.Direct {
		err = c.syncDirect(ctx, o, src, dst)
	} else {
		err = c.syncViaCache(ctx, o, src, dst)
	}
	if err != nil {
		return err
	}
	if c.UI.RailOpen() {
		return c.UI.End(ui.MarkNone, "", "")
	}
	return nil
}

// syncViaCache runs two rsync passes: the source to the relay folder on this
// machine, then the relay folder to the destination. The folder stays, so the
// next run sends only the changes. The instances never connect to each
// other, so it works across clouds and networks.
func (c *Client) syncViaCache(ctx context.Context, o SyncOptions, src, dst *end) error {
	relay := filepath.Join(c.CacheDir, "relay", RelayFolder(src.alias, src.path))
	passes := []struct{ name, from, to, doing, done string }{
		{"Sync of " + src.alias + " to the relay folder", src.alias + ":" + remoteDir(src.path), relay + "/",
			"Copying " + o.Source + " to the relay folder", "Copied " + o.Source + " to the relay folder"},
		{"Sync of the relay folder to " + dst.alias, relay + "/", dst.alias + ":" + remoteDir(dst.path),
			"Copying the relay folder to " + o.Dest, "Copied the relay folder to " + o.Dest},
	}
	if c.Explain != nil {
		var cmds []run.Cmd
		for _, p := range passes {
			cmds = append(cmds, run.Cmd{Name: "rsync", Args: rsyncArgs(o, p.from, p.to)})
		}
		return c.Explain(cmds...)
	}
	if err := os.MkdirAll(relay, 0o700); err != nil {
		return fmt.Errorf("make the relay folder: %w", err)
	}
	if !c.UI.RailOpen() {
		c.UI.Info("\nStarting sync (through %s) between two instances", relay)
		c.UI.Info("  %s (%s)", src.alias, c.describe(src.host))
		c.UI.Info("  %s (%s)\n", dst.alias, c.describe(dst.host))
	}

	for _, p := range passes {
		if c.UI.RailOpen() {
			if err := c.railPass(ctx, p.doing, p.done, o, p.from, p.to); err != nil {
				return err
			}
			continue
		}
		args := rsyncArgs(o, p.from, p.to)
		c.UI.Info("  %s -> %s", p.from, p.to)
		err := c.Loop.Run(ctx, Job{
			Name: p.name, Tool: "rsync", Classify: RsyncOutcome,
			Try: func(ctx context.Context) error {
				return c.Runner.Run(ctx, run.Cmd{Name: "rsync", Args: args, Stdout: c.UI.Err, Stderr: c.UI.Err})
			},
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// remoteDir is a remote folder path with a trailing slash, so rsync copies
// the contents and not the folder. An empty path is the home folder, which
// rsync names ./.
func remoteDir(path string) string {
	switch {
	case path == "":
		return "./"
	case strings.HasSuffix(path, "/"):
		return path
	}
	return path + "/"
}

// prepare checks the tools, reads the entry, and finds the cloud part for it.
// The cloud part checks that the entry names one of its instances. It does
// not check the credentials: the caller takes the lock first, because a login
// must not run in a process that then loses the lock.
func (c *Client) prepare(ctx context.Context, alias string, tools ...run.Tool) (Host, Reacher, error) {
	need := tools
	if c.Resolve == nil {
		need = append(need, c.Tools...)
	}
	if err := run.Need(c.Runner, need...); err != nil {
		return Host{}, nil, err
	}
	sctx, cancel := run.WithTimeout(ctx, c.Timeout)
	defer cancel()
	h, err := ReadHost(sctx, c.Runner, alias)
	if err != nil {
		return Host{}, nil, err
	}
	cloud := c.Cloud
	if c.Resolve != nil {
		var cloudTools []run.Tool
		if cloud, cloudTools, err = c.Resolve(h); err != nil {
			return Host{}, nil, fmt.Errorf("the SSH host entry %q: %w", alias, err)
		}
		if err := run.Need(c.Runner, cloudTools...); err != nil {
			return Host{}, nil, err
		}
	}
	if err := cloud.CheckHost(h); err != nil {
		return Host{}, nil, ui.Hint(fmt.Errorf("the SSH host entry %q: %w", alias, err), "ck doctor --host "+alias)
	}
	return h, cloud, nil
}

// lock takes the lock name in LockDir. A held lock gives an error that tells
// the user how to end the other run.
func (c *Client) lock(name, what string) (*Lock, error) {
	dir := c.LockDir
	if dir == "" {
		dir = os.TempDir()
	}
	l, err := Acquire(filepath.Join(dir, name))
	if held, ok := errors.AsType[*HeldError](err); ok {
		return nil, &runningError{held: held, msg: fmt.Sprintf("%s is already running (pid %d). Close it with Ctrl+C in its terminal, or run: %s", what, held.PID, killCommand(runtime.GOOS, held.PID))}
	}
	return l, err
}

// runningError is the message for a held lock. It wraps the *HeldError, so a
// caller can still find it with errors.As.
type runningError struct {
	held *HeldError
	msg  string
}

func (e *runningError) Error() string { return e.msg }
func (e *runningError) Unwrap() error { return e.held }

// headBuffer keeps the first limit bytes written to it and drops the rest. It
// never reports a short write, so a tool that writes more does not fail. The
// runner copies output in another goroutine, so it has a mutex.
type headBuffer struct {
	mu    sync.Mutex
	buf   []byte
	limit int
}

// Write keeps what fits and reports all of p as written.
func (b *headBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if room := b.limit - len(b.buf); room > 0 {
		b.buf = append(b.buf, p[:min(room, len(p))]...)
	}
	return len(p), nil
}

// String returns what the buffer holds.
func (b *headBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}

// Reset empties the buffer. A tunnel calls it before each try.
func (b *headBuffer) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = b.buf[:0]
}

// killCommand is the command that ends the process pid in a shell. It goes
// in the error for a held lock.
func killCommand(goos string, pid int) string {
	if goos == "windows" {
		return fmt.Sprintf("taskkill /PID %d", pid)
	}
	return fmt.Sprintf("kill %d", pid)
}

// lookupIP finds the IP for the banner. A failure gives a placeholder and no
// error, because the tunnel works without the banner.
func (c *Client) lookupIP(ctx context.Context, cloud Reacher, h Host) IP {
	ctx, cancel := run.WithTimeout(ctx, c.Timeout)
	defer cancel()
	ip, err := cloud.LookupIP(ctx, h)
	if err != nil || ip.Address == "" {
		return IP{Address: "<unknown>"}
	}
	return ip
}

// ipKind describes the IP for the banner.
func ipKind(ip IP) string {
	switch {
	case ip.Address == "<unknown>":
		return "IP lookup failed"
	case ip.Private:
		return "private, reachable only inside the network"
	default:
		return "public"
	}
}

// describe names the instance and the account for the banner.
func (c *Client) describe(h Host) string {
	parts := []string{h.HostName}
	if p := ProxyFlag(h.ProxyCommand, "--profile"); p != "" {
		parts = append(parts, "profile: "+p)
	}
	if p := ProxyFlag(h.ProxyCommand, "--project"); p != "" {
		parts = append(parts, "project: "+p)
	}
	return strings.Join(parts, ", ")
}

// quoteName puts s in single quotes for a message.
func quoteName(s string) string { return "'" + s + "'" }

// title is the command path in the title of the rail, such as "ec2 sync".
func (c *Client) title(job string) string {
	if c.Name == "" {
		return job
	}
	return c.Name + " " + job
}

// begin opens the rail with the badge of the cloud of the entry, and writes
// the empty line under the title. It has no effect when the rail is off, for
// example when stderr is a pipe.
func (c *Client) begin(h Host, job, right string) {
	_ = c.UI.Begin(strings.ToUpper(c.cloudOf(h.ProxyCommand)), c.title(job), right)
	if c.UI.RailOpen() {
		_ = c.UI.Gap()
	}
}

// checkCredentials checks the credentials of the entry. The cloud part may
// log in, so the call can take long. It runs through ui.Wait to show a
// spinner.
func (c *Client) checkCredentials(ctx context.Context, cloud Reacher, h Host) error {
	return c.UI.Wait(ctx, "Checking the credentials", func(ctx context.Context, p *ui.Progress) error {
		p.Result("Checked the credentials  " + c.describe(h))
		return cloud.CheckCredentials(ctx, h)
	})
}

// checkEnd checks the credentials of one side of a sync between two
// instances. The done line has the badge of the cloud of the side, because
// the two sides can belong to two clouds.
func (c *Client) checkEnd(ctx context.Context, e *end) error {
	return c.UI.Wait(ctx, "Checking the credentials of "+e.alias, func(ctx context.Context, p *ui.Progress) error {
		p.Result(c.UI.Badge(strings.ToUpper(c.cloudOf(e.host.ProxyCommand))) + " " + e.alias + "  Checked the credentials  " + c.describe(e.host))
		return e.cloud.CheckCredentials(ctx, e.host)
	})
}

// railPass runs one rsync pass in the reconnect loop, inside ui.Wait. It asks
// rsync for --stats and reads the totals, so the done line says how many
// files and bytes it sent. The output of rsync is held. A failure puts its
// first lines in the error, and --verbose shows it on the rail.
func (c *Client) railPass(ctx context.Context, doing, done string, o SyncOptions, from, to string) error {
	args := append([]string{"--stats"}, rsyncArgs(o, from, to)...)
	return c.railRsync(ctx, doing, done, func(ctx context.Context, stats, held io.Writer) error {
		return c.Runner.Run(ctx, run.Cmd{Name: "rsync", Args: args, Stdout: stats, Stderr: held})
	})
}

// railRsync runs one rsync, or a tool that runs rsync (ssh, for a direct
// sync), in the reconnect loop inside ui.Wait. try gets one writer for the
// stats and one for the output that is held. The stats reset before each
// try, so the totals are those of the last pass.
func (c *Client) railRsync(ctx context.Context, doing, done string, try func(ctx context.Context, stats, held io.Writer) error) error {
	return c.UI.Wait(ctx, doing, func(ctx context.Context, p *ui.Progress) error {
		held := p.Output(c.Verbose)
		stats := &headBuffer{limit: statsLimit}
		err := c.Loop.Run(ctx, Job{
			Name: doing, Tool: "rsync", Classify: RsyncOutcome,
			Try: func(ctx context.Context) error {
				stats.Reset()
				return try(ctx, stats, held)
			},
		})
		if err != nil {
			if first := held.FirstLines(5); first != "" {
				return fmt.Errorf("%w\n%s", err, first)
			}
			return err
		}
		text := done
		if files, size := parseStats(stats.String()); files >= 0 && size >= 0 {
			text += "  " + fmt.Sprintf("%d files · %s", files, ui.FormatBytes(size))
		}
		p.Result(text)
		return nil
	})
}
