// Package apptest runs one command tree of a cloud with fakes. It builds a
// root with the global flags, so the tree behaves as it does under `ck`.
package apptest

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/sshsetup"
)

// Execute runs args on the tree and returns the exit code. Unlike Run, it
// takes the context and the writers of deps as given, and it needs no
// testing.T. A nil writer discards.
func Execute(ctx context.Context, deps app.Deps, build func(*app.Factory) *cobra.Command, args []string) int {
	root, f := Root(deps, build)
	// The same rewrite as cli.Execute, so a bare pick flag parses the same.
	root.SetArgs(app.RewriteBarePicks(root, args))
	err := root.ExecuteContext(ctx)
	if err != nil {
		f.UI().Error(err)
	}
	return run.ExitCode(err)
}

// Root makes the same root command as `ck`: the global flags plus the tree
// that build returns. A tree test walks it. A nil writer discards its output,
// and a nil Runner becomes a run.Fake, so a test never starts a real tool.
func Root(deps app.Deps, build func(*app.Factory) *cobra.Command) (*cobra.Command, *app.Factory) {
	if deps.Stdout == nil {
		deps.Stdout = io.Discard
	}
	if deps.Stderr == nil {
		deps.Stderr = io.Discard
	}
	if deps.Stdin == nil {
		deps.Stdin = strings.NewReader("")
	}
	if deps.Runner == nil {
		// A tree test must never start a real tool.
		deps.Runner = &run.Fake{}
	}
	f := app.New(deps)
	root := &cobra.Command{
		Use:           "ck",
		SilenceErrors: true,
		SilenceUsage:  true,
		PersistentPreRunE: func(*cobra.Command, []string) error {
			return f.CheckFlags()
		},
	}
	f.BindFlags(root)
	root.SetOut(deps.Stdout)
	root.SetErr(deps.Stderr)
	root.SetIn(deps.Stdin)
	root.AddCommand(build(f))
	return root, f
}

// Run runs args on the tree and returns the exit code, stdout, and stderr. An
// error prints as it does in `ck`, so a test sees the real message.
func Run(t *testing.T, deps app.Deps, build func(*app.Factory) *cobra.Command, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	deps.Stdout = &out
	deps.Stderr = &errOut
	code := Execute(context.Background(), deps, build, args)
	return code, out.String(), errOut.String()
}

// EscapeCodes matches the color codes of a terminal. A test strips them to
// compare text.
var EscapeCodes = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// railWrap matches the break where the rail wraps a long line: the next line
// starts with the bar and the indent of a wrapped line, not with a mark.
var railWrap = regexp.MustCompile(`\n[ \t]*│ {3}`)

// Unwrap joins the lines that the rail wrapped, so a test can look for a
// phrase in a line that holds a path. The length of a temp folder differs by
// machine, so the place of a wrap differs too. Pass text with no color codes.
func Unwrap(s string) string { return railWrap.ReplaceAllString(s, " ") }

// LocalDir makes a folder that sync reads as a local path on every OS. A
// t.TempDir path on Windows starts with C:\, and sync reads that as the host
// C, as rsync does. A relative name has no colon, so it stays local. The
// folder is under the folder of the test, and the test removes it at the end.
func LocalDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp(".", "local-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	// Windows reads ./x as well, and a path with no backslash needs no quotes
	// in the rsync command that a test compares.
	return filepath.ToSlash(dir)
}

// ColorDeps makes a test behave as if stdout were a color terminal, with a
// width of cols columns.
func ColorDeps(d app.Deps, cols int) app.Deps {
	d.Color, d.Progress = true, true
	d.Width = func() int { return cols }
	return d
}

// RailDeps adds color on stderr to ColorDeps. A command draws its rail only
// when stderr has color.
func RailDeps(d app.Deps, cols int) app.Deps {
	d = ColorDeps(d, cols)
	d.ErrColor = true
	return d
}

// CheckRailWidth fails when a line of plain has more than cols-1 columns. A
// line of cols columns can wrap in a terminal of that width.
func CheckRailWidth(t *testing.T, cols int, plain string) {
	t.Helper()
	for _, l := range strings.Split(plain, "\n") {
		if n := ansi.StringWidth(l); n > cols-1 {
			t.Errorf("width %d: the line %q has %d columns", cols, l, n)
		}
	}
}

// BothCloudsHostFile is the text of a Cloud Kit SSH file with a sync host
// entry and a tunnel host entry for EC2, and a sync host entry for GCE.
const BothCloudsHostFile = `Host ec2-sync
    HostName i-0123456789abcdef0
    User ec2-user
    ProxyCommand ck aws ec2 proxy %h %p --user %r --key ~/.ssh/cloudkit/ec2-sync.pub

Host ec2-tunnel
    HostName i-0123456789abcdef0
    User tunnel
    RemoteForward 0.0.0.0:8080 localhost:8080
    ProxyCommand ck aws ec2 proxy %h %p --user %r --key ~/.ssh/cloudkit/ec2-tunnel.pub

Host gce-sync
    HostName my-instance
    User me
    ProxyCommand gcloud compute start-iap-tunnel %h 22 --listen-on-stdin --zone us-central1-a --project my-project
`

// HostDirs returns the SSH folders that ck uses for a test with HOME set to
// home. It asks the product, so the paths follow the rules of the OS that runs
// the test: %APPDATA% on Windows, ~/.config elsewhere.
func HostDirs(t *testing.T, home string) sshsetup.Dirs {
	t.Helper()
	d, err := sshsetup.NewDirs(runtime.GOOS, func(k string) string {
		if k == "HOME" {
			return home
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// WriteHostFile writes text as the Cloud Kit SSH file under home.
func WriteHostFile(t *testing.T, home, text string) {
	t.Helper()
	file := HostDirs(t, home).HostFile()
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// CallsStarting returns the calls of r whose command line starts with prefix,
// as text.
func CallsStarting(r *run.Fake, prefix string) []string {
	var out []string
	for _, c := range r.Calls() {
		if strings.HasPrefix(c.String(), prefix) {
			out = append(out, c.String())
		}
	}
	return out
}

// TableValue reads one row of a two-column table. It finds the first line of
// out that starts with key and returns the rest of the line, trimmed. It
// returns "" when no line starts with key.
func TableValue(out, key string) string {
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) >= 2 && strings.HasPrefix(line, key) {
			return strings.TrimSpace(strings.TrimPrefix(line, key))
		}
	}
	return ""
}

// Complete asks for completions the way a shell does on Tab, through the
// hidden __complete command. The last word of words is under the cursor, and
// "" means the cursor is on a new word. It returns the values without their
// descriptions, the directive line, and the full output.
func Complete(t *testing.T, exec func(args ...string) (int, string, string), words ...string) (values []string, directive string, stdout string) {
	t.Helper()
	code, out, _ := exec(append([]string{"__complete"}, words...)...)
	if code != 0 {
		t.Fatalf("__complete %q: code = %d\n%s", words, code, out)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	directive = lines[len(lines)-1]
	for _, l := range lines[:len(lines)-1] {
		v, _, _ := strings.Cut(l, "\t")
		values = append(values, v)
	}
	return values, directive, out
}

// NoFileComp is the directive line that tells the shell to offer no file
// names.
const NoFileComp = ":4"

// AssertValues fails when got and want hold different values. Order does not
// matter.
func AssertValues(t *testing.T, got []string, want ...string) {
	t.Helper()
	got = slices.Clone(got)
	slices.Sort(got)
	want = slices.Clone(want)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("values = %q, want %q", got, want)
	}
}
