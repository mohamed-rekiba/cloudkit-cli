package sshrun

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/text"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// The values of --via: which address of the second instance the first one
// uses.
const (
	ViaPrivate = "private"
	ViaPublic  = "public"
)

// innerSSH is the remote shell of the rsync that runs on A. accept-new adds
// the host key of B to the known_hosts of A on the first visit, and refuses
// a key that changed. A has no user to answer a prompt, so a plain ask would
// hang. The forwarded agent holds the key for B.
const innerSSH = "ssh -o StrictHostKeyChecking=accept-new -o " + connectTimeout

// portWait is how many seconds A gets to reach port 22 of B.
const portWait = 5

// osUser matches a user name that is safe in a command line. The name goes
// into the rsync target, which a shell on A reads.
var osUser = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)

// checkDirect checks --direct and --via before any connection, so a wrong
// flag fails at once and not after a login.
func checkDirect(o SyncOptions) error {
	if o.Via != "" && !o.Direct {
		return errors.New("--via works only with --direct")
	}
	if o.Via != "" && o.Via != ViaPrivate && o.Via != ViaPublic {
		return fmt.Errorf("--via %q is not an address kind. Use private or public", o.Via)
	}
	return nil
}

// syncDirect runs rsync on A, with B as the destination, so the data goes
// from A to B and not through this machine. The private key for B stays on
// this machine: A uses it through the forwarded agent (ssh -A). That is why
// the user gets a warning: root on A can use the agent while the sync runs.
func (c *Client) syncDirect(ctx context.Context, o SyncOptions, src, dst *end) error {
	if err := run.Need(c.Runner, run.SSHAdd); err != nil {
		return err
	}
	via := o.Via
	if via == "" {
		via = ViaPrivate
	}

	rail := c.UI.RailOpen()
	var addr string
	err := c.UI.Wait(ctx, "Finding the "+via+" address of "+dst.alias, func(ctx context.Context, p *ui.Progress) error {
		var err error
		if addr, err = c.addressOf(ctx, dst, via); err == nil {
			p.Result("Found the " + via + " address of " + dst.alias + "  " + addr)
		}
		return err
	})
	if err != nil {
		return err
	}
	if !osUser.MatchString(dst.host.User) {
		return fmt.Errorf("the SSH host entry %q has no usable user (got %q). Set User in the entry", dst.alias, dst.host.User)
	}
	// The address is a word of the command, so it is looked up above even under
	// --explain. The port and the agent checks only say yes or no.
	if c.Explain == nil {
		err = c.UI.Wait(ctx, "Checking from "+src.alias+" that port 22 of "+dst.alias+" answers", func(ctx context.Context, p *ui.Progress) error {
			p.Result("Checked from " + src.alias + " that port 22 of " + dst.alias + " answers  " + addr)
			return c.checkPort(ctx, src, dst, addr)
		})
		if err != nil {
			return err
		}
	}
	keyPath, pub, err := c.publicKey(ctx, dst)
	if err != nil {
		return err
	}
	if c.Explain == nil {
		err = c.UI.Wait(ctx, "Checking the ssh-agent", func(ctx context.Context, p *ui.Progress) error {
			p.Result("Checked the ssh-agent  it holds the key for " + dst.alias)
			return c.checkAgent(ctx, keyPath, pub)
		})
		if err != nil {
			return err
		}
	}

	if !rail {
		c.UI.Info("\nStarting sync (direct, from %s to %s over the %s address %s) between two instances", src.alias, dst.alias, via, addr)
		c.UI.Info("  %s (%s)", src.alias, c.describe(src.host))
		c.UI.Info("  %s (%s)", dst.alias, c.describe(dst.host))
	}
	c.UI.Warn("the forwarded ssh-agent is open to root on %s while the sync runs.", src.alias)
	to := dst.host.User + "@" + bracket(addr) + ":" + remoteDir(dst.path)
	if c.Explain != nil {
		c.UI.Info("Before each try, the cloud of %s gets the public key of %s", dst.alias, keyPath)
		return c.Explain(run.Cmd{Name: "ssh", Args: directArgs(o, src, to, false)})
	}
	args := directArgs(o, src, to, rail)

	push := func(ctx context.Context) error {
		// EC2 Instance Connect keeps a pushed key for 60 seconds. A new try
		// after a drop may come later, so each try pushes the key again.
		pctx, cancel := run.WithTimeout(ctx, c.Timeout)
		defer cancel()
		return dst.cloud.PushKey(pctx, dst.host, dst.host.User, pub)
	}
	if rail {
		if o.DryRun {
			c.UI.Info("Dry run: nothing changes")
		}
		return c.railRsync(ctx, "Copying "+o.Source+" to "+o.Dest, "Copied "+o.Source+" to "+o.Dest, func(ctx context.Context, stats, held io.Writer) error {
			if err := push(ctx); err != nil {
				return err
			}
			return c.Runner.Run(ctx, run.Cmd{Name: "ssh", Args: args, Stdout: stats, Stderr: held})
		})
	}
	c.UI.Info("  rsync on %s -> %s\n", src.alias, to)
	return c.Loop.Run(ctx, Job{
		Name: "Sync of " + src.alias + " to " + dst.alias, Tool: "ssh", Classify: RsyncOutcome,
		Try: func(ctx context.Context) error {
			if err := push(ctx); err != nil {
				return err
			}
			return c.Runner.Run(ctx, run.Cmd{Name: "ssh", Args: args, Stdout: c.UI.Err, Stderr: c.UI.Err})
		},
	})
}

// directArgs are the ssh arguments that run rsync on A with to on B as the
// destination. stats adds --stats, which the rail reads for its done line.
func directArgs(o SyncOptions, src *end, to string, stats bool) []string {
	flags := rsyncArgsWith(o, innerSSH, "", "")
	flags = flags[:len(flags)-2] // drop the two empty paths. The command line adds the real ones.
	if stats {
		flags = append([]string{"--stats"}, flags...)
	}
	quoted := make([]string, 0, len(flags)+3)
	quoted = append(quoted, "rsync")
	for _, f := range flags {
		quoted = append(quoted, run.Quote(f))
	}
	quoted = append(quoted, quoteSource(remoteDir(src.path)), run.Quote(to))
	args := append([]string{"-A"}, sshOptions...)
	return append(args, "-o", connectTimeout, src.alias, strings.Join(quoted, " "))
}

// addressOf finds the address of B for via, and checks that it is an IP. The
// cloud answer goes into a command line, so it must be an address and
// nothing else. An IPv6 address with a %zone is not allowed.
func (c *Client) addressOf(ctx context.Context, b *end, via string) (string, error) {
	lctx, cancel := run.WithTimeout(ctx, c.Timeout)
	defer cancel()
	all, err := b.cloud.Addresses(lctx, b.host)
	if err != nil {
		return "", fmt.Errorf("find the address of %s: %w", b.alias, err)
	}
	got, other := all.Private, ViaPublic
	if via == ViaPublic {
		got, other = all.Public, ViaPrivate
	}
	if got == "" {
		return "", fmt.Errorf("%s has no %s IP address. Try: --via %s", b.alias, via, other)
	}
	ip, err := netip.ParseAddr(got)
	if err != nil || ip.Zone() != "" {
		return "", fmt.Errorf("the %s address of %s is not an IP address (got %q)", via, b.alias, got)
	}
	return ip.String(), nil
}

// checkPort checks from A that port 22 of B answers. It uses bash on A and
// its /dev/tcp, because A may have no nc. The address is an IP that
// addressOf checked, and it sits in single quotes.
func (c *Client) checkPort(ctx context.Context, a, b *end, addr string) error {
	command := fmt.Sprintf("timeout %d bash -c %s", portWait, run.Quote("</dev/tcp/"+addr+"/22"))
	sctx, cancel := run.WithTimeout(ctx, c.Timeout)
	defer cancel()
	var stderr bytes.Buffer
	args := append(slices.Clone(sshOptions), "-o", connectTimeout, a.alias, command)
	if !c.UI.RailOpen() {
		c.UI.Info("Checking from %s that port 22 of %s (%s) answers...", a.alias, b.alias, addr)
	}
	err := c.Runner.Run(sctx, run.Cmd{Name: "ssh", Args: args, Stderr: &stderr})
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	switch run.ExitCode(err) {
	case 255:
		return fmt.Errorf("cannot connect to %s to test the port: %w. %s", a.alias, err, strings.TrimSpace(stderr.String()))
	case 124:
		// timeout(1) ended the check: the port did not answer in time.
	default:
		// A bash built with no network redirection prints "No such file or
		// directory". A closed port gives "Connection refused", and that
		// falls through to the network message below.
		if strings.Contains(stderr.String(), "No such file or directory") {
			return fmt.Errorf("the bash on %s cannot open /dev/tcp, so ck cannot test the port. Install a bash that supports it, or sync through the cache folder (no --direct)", a.alias)
		}
	}
	return fmt.Errorf("port 22 of %s (%s) does not answer from %s within %d seconds. %s needs a network path to %s. In one VPC the path exists. Across regions it needs VPC peering or a VPN. Across clouds it needs a VPN, or a public IP on %s with port 22 open to %s (--via public)",
		b.alias, addr, a.alias, portWait, a.alias, b.alias, b.alias, a.alias)
}

// publicKey reads the public key next to the key of B. It never reads the
// private key. It returns the path of the private key for the messages. When
// the cloud sets no key file, the key is the IdentityFile of the entry that
// is not a default of ssh (see ReadDefaults).
func (c *Client) publicKey(ctx context.Context, b *end) (keyPath, pub string, err error) {
	keyPath = b.cloud.KeyFile()
	if keyPath == "" {
		sctx, cancel := run.WithTimeout(ctx, c.Timeout)
		defer cancel()
		defaults, derr := ReadDefaults(sctx, c.Runner, b.alias)
		if derr != nil {
			return "", "", derr
		}
		for _, f := range b.host.IdentityFiles {
			if !slices.Contains(defaults.IdentityFiles, f) {
				keyPath = f
				break
			}
		}
	}
	if keyPath == "" {
		return "", "", fmt.Errorf("the SSH host entry %q has no IdentityFile of its own. Add one, with a .pub file next to it", b.alias)
	}
	file, err := text.ExpandHome(c.Home, keyPath+".pub")
	if err != nil {
		return "", "", err
	}
	data, err := os.ReadFile(file) //nolint:gosec // G304: the path is the IdentityFile of the entry, plus .pub
	if err != nil {
		return "", "", fmt.Errorf("read the public key of %s: %w. A direct sync needs the .pub file next to %s", b.alias, err, keyPath)
	}
	pub = strings.TrimSpace(string(data))
	if len(strings.Fields(pub)) < 2 {
		return "", "", fmt.Errorf("%s is not a public key", file)
	}
	return keyPath, pub, nil
}

// checkAgent checks that the local ssh-agent holds the key, because A can
// use only keys that the forwarded agent has. ssh-add -L exits 0 with the
// list, 1 when the agent has no keys, and 2 when it cannot reach the agent
// (ssh-add(1)). On Windows the agent is a named pipe, so an empty
// SSH_AUTH_SOCK is not an error there.
func (c *Client) checkAgent(ctx context.Context, keyPath, pub string) error {
	add := "ssh-add " + keyPath
	if c.AgentSocket == "" && runtime.GOOS != "windows" {
		return fmt.Errorf("no ssh-agent is running (SSH_AUTH_SOCK is empty). Start one, then run: %s", add)
	}
	sctx, cancel := run.WithTimeout(ctx, c.Timeout)
	defer cancel()
	out, err := c.Runner.Output(sctx, run.Cmd{Name: "ssh-add", Args: []string{"-L"}})
	switch code := run.ExitCode(err); {
	case err == nil:
	case code == 2:
		return fmt.Errorf("ssh-add cannot reach the ssh-agent. Start one, then run: %s", add)
	case code == 1:
		// The agent has no keys. The key check below gives the message.
	default:
		return fmt.Errorf("ssh-add -L: %w", err)
	}
	want := strings.Fields(pub)[:2]
	for line := range strings.Lines(string(out)) {
		if f := strings.Fields(line); len(f) >= 2 && f[0] == want[0] && f[1] == want[1] {
			return nil
		}
	}
	return fmt.Errorf("the ssh-agent does not hold the key for the instance. Run: %s", add)
}

// bracket wraps an IPv6 address in [] for rsync, which reads a colon as the
// end of the host.
func bracket(addr string) string {
	if strings.Contains(addr, ":") {
		return "[" + addr + "]"
	}
	return addr
}

// quoteSource quotes a path on A. A leading ~/ stays outside the quotes,
// because a shell does not expand a tilde inside quotes.
func quoteSource(path string) string {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return "~/" + run.Quote(rest)
	}
	return run.Quote(path)
}
