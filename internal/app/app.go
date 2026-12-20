// Package app holds the Factory, the one value that every command of a run
// shares, and the helpers that the cloud commands call. It has no command of
// its own. Only cmd/ck/main.go builds the real parts, so a test can swap each
// outside effect for a fake.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/shellinit"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// Deps holds every outside effect: streams, the runner, the environment, and
// the clock. main fills it with real values and a test fills it with fakes,
// so no command reads the real process on its own.
type Deps struct {
	Stdout io.Writer
	Stderr io.Writer
	Stdin  io.Reader
	Runner run.Runner
	Getenv func(string) string
	Now    func() time.Time
	// Terminal is true when stdin and stderr are both a terminal, so the user
	// can answer a prompt. Stdout does not count: `ck ... | cat` must still
	// prompt.
	Terminal bool
	// Color says that stdout can show color. ui.DetectStreams decides it.
	Color bool
	// ErrColor says the same for stderr, which can differ when only one stream
	// is redirected.
	ErrColor bool
	// Progress says that a spinner can draw. A spinner goes to stderr, so it
	// needs a terminal there.
	Progress bool
	// Width returns the terminal width in columns. When it is nil or returns 0,
	// the width is unknown and the output uses 80.
	Width func() int
	// Sleep stands in for the pause of the reconnect loop. A test sets it so
	// that it does not wait in real time.
	Sleep func(ctx context.Context, d time.Duration) error
	// Select stands in for the pick list. The real list needs a terminal, so a
	// test sets this.
	Select func(ctx context.Context, title string, options []string) (int, error)
	// Answer stands in for the yes or no question. The real question needs a
	// terminal, so a test sets this.
	Answer func(ctx context.Context, question string) (bool, error)
	// Alive stands in for the check that a shell still runs. The session store
	// uses it to delete the files of closed shells. When nil, the store asks
	// the OS. A test sets it.
	Alive func(pid int) bool
	// GOOS picks the path rules for the session, the SSH files, and the
	// plugins folder. Empty means the OS that runs the program. A test sets it
	// to check the Windows paths on any machine.
	GOOS string
}

// Format is the output form that -o chooses.
type Format string

// The forms that -o accepts.
const (
	FormatTable Format = "table"
	FormatJSON  Format = "json"
)

// JSON is true for the JSON form.
func (o Format) JSON() bool { return o == FormatJSON }

// Valid is true for a form that -o accepts. Flag checks use it.
func (o Format) Valid() bool { return o == FormatTable || o == FormatJSON }

// Globals holds the flags on the root command, so every command reads them in
// one place.
type Globals struct {
	Output  Format
	Yes     bool
	Verbose bool
	Timeout time.Duration
	// Explain makes a command change nothing and start no tool. It shows what
	// it would do instead: the native command, or a note. See Explain.
	Explain bool
	// ExportFormat chooses the shell that --export writes for: posix or
	// powershell. The shell hook sets it, so help hides the flag.
	ExportFormat string
}

// Factory is what all commands of one run share. The fields are plain data,
// and New fills in the parts.
type Factory struct {
	Deps Deps
	G    Globals
	// CloudOf finds which cloud owns a ProxyCommand, or returns "". The root
	// command sets it from the list of clouds. The SSH client uses it to pick
	// the badge. When nil, no cloud is named.
	CloudOf func(proxy string) string
	ui      *ui.UI
	// The parts group the methods by job. Only New fills them in, so a
	// Factory built as a literal has empty parts.
	Sessions    Sessions
	PassThrough PassThroughs
	SSH         SSH
	Completion  Completion
	// ShellOffer asks the user to load the prompt hook. After a no it calls
	// remember, so Cloud Kit asks only once. When it cannot ask, it calls hint.
	// The root command sets it. When nil, ShellHint prints the hint and does not
	// ask.
	ShellOffer func(ctx context.Context, u *ui.UI, remember func(), hint func() error) error
}

// New builds the Factory and its parts. It panics when Deps.Runner is nil, so
// a missing runner shows at once. A default runner would start real tools in
// a test.
func New(deps Deps) *Factory {
	if deps.Runner == nil {
		panic("app.New: Deps.Runner is nil. Pass run.Exec in main, or a fake in a test")
	}
	f := &Factory{Deps: deps}
	f.Sessions = Sessions{f}
	f.PassThrough = PassThroughs{f}
	f.SSH = SSH{f}
	f.Completion = Completion{f}
	return f
}

// GOOS returns the OS that decides the paths: Deps.GOOS, else the running OS.
func (f *Factory) GOOS() string {
	if f.Deps.GOOS != "" {
		return f.Deps.GOOS
	}
	return runtime.GOOS
}

// BindFlags adds the global flags to the root command.
func (f *Factory) BindFlags(root *cobra.Command) {
	flags := root.PersistentFlags()
	flags.StringVarP((*string)(&f.G.Output), "output", "o", string(FormatTable), "output format: table or json")
	flags.BoolVar(&f.G.Yes, "yes", false, "answer yes to every question")
	flags.BoolVar(&f.G.Verbose, "verbose", false, "log each system tool call to stderr")
	flags.DurationVar(&f.G.Timeout, "timeout", 30*time.Second, "time limit for each short call")
	flags.BoolVar(&f.G.Explain, "explain", false, "show what the command would do, and change nothing")

	flags.StringVar(&f.G.ExportFormat, "export-format", shellinit.POSIX, "shell code that --export prints: posix or powershell")
	_ = flags.MarkHidden("export-format") // cannot fail: the flag is defined above
}

// CheckFlags fails on a global flag value that no command accepts. The root
// calls it before each command runs.
func (f *Factory) CheckFlags() error {
	if !f.G.Output.Valid() {
		return fmt.Errorf("-o %q: use table or json", f.G.Output)
	}
	if f.G.ExportFormat != shellinit.POSIX && f.G.ExportFormat != shellinit.PowerShell {
		return fmt.Errorf("--export-format %q: use posix or powershell", f.G.ExportFormat)
	}
	return nil
}

// UI returns the printer for this run. Every call returns the same value, so
// the part that opens the rail is the part that closes it. The error handler
// of the root also closes an open rail before it prints an error. A caller
// that needs another form uses Copy, as ExportUI does: the copy shares the
// rail.
func (f *Factory) UI() *ui.UI {
	if f.ui == nil {
		f.ui = &ui.UI{
			Out:      f.Deps.Stdout,
			Err:      f.Deps.Stderr,
			In:       f.Deps.Stdin,
			Terminal: f.Deps.Terminal,
			Color:    f.Deps.Color,
			ErrColor: f.Deps.ErrColor,
			Progress: f.Deps.Progress,
			Clock:    f.Clock(),
			Width:    f.Deps.Width,
			Select:   f.Deps.Select,
			Answer:   f.Deps.Answer,
		}
	}
	// The first call can come before cobra parses the flags, so read -o on
	// each call. Write it only on a change: a spinner on another goroutine
	// reads it, and a write on each call would be a data race.
	if json := f.G.Output.JSON(); f.ui.JSON != json {
		f.ui.JSON = json
	}
	return f.ui
}

// ExportUI returns the printer of a command that runs with --export. The
// shell evaluates stdout, so every message goes to stderr, with the color of
// stderr. The copy shares the rail of the run, so the root can close it when
// the command fails.
func (f *Factory) ExportUI() *ui.UI {
	u := f.UI().Copy()
	u.Out = u.Err
	u.Color = f.Deps.ErrColor
	return u
}

// ScreenUI returns ExportUI when export is true, else UI. A session command
// calls it, so it prints the same way in both forms.
func (f *Factory) ScreenUI(export bool) *ui.UI {
	if export {
		return f.ExportUI()
	}
	return f.UI()
}

// Runner returns the runner. With --verbose it wraps the runner so that each
// call is printed to stderr.
func (f *Factory) Runner() run.Runner {
	if f.G.Verbose {
		return run.Logged{Runner: f.Deps.Runner, Log: f.Deps.Stderr}
	}
	return f.Deps.Runner
}

// Timeout is the value of --timeout. It reads the flag on each call, so a
// lookup that holds the method value sees the flag after cobra parses it.
func (f *Factory) Timeout() time.Duration { return f.G.Timeout }

// Short returns a context for one short call, limited by --timeout. The
// caller must call the cancel function.
func (f *Factory) Short(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, f.Timeout())
}

// Getenv returns the variable, or "" when Deps has no Getenv.
func (f *Factory) Getenv(key string) string {
	if f.Deps.Getenv == nil {
		return ""
	}
	return f.Deps.Getenv(key)
}

// Now returns the time from Deps, or the real time when Deps has none.
func (f *Factory) Now() time.Time {
	if f.Deps.Now == nil {
		return time.Now()
	}
	return f.Deps.Now()
}

// Clock is the time source of the live status line. Tick is nil, so the
// ticker is real. No command test needs a fake ticker.
func (f *Factory) Clock() ui.Clock { return ui.Clock{Now: f.Deps.Now} }

// TimedOut adds the fix to a deadline error of a short call. It returns other
// errors as they are.
func (f *Factory) TimedOut(err error) error {
	var done *timedOutError
	if errors.As(err, &done) || !errors.Is(err, context.DeadlineExceeded) {
		return err // wrapped once already, or no time limit
	}
	return &timedOutError{limit: f.G.Timeout, err: err}
}

// timedOutError is the error of TimedOut. Its type lets TimedOut see that an
// error has the text already, because a call and the lookup in it both wrap.
type timedOutError struct {
	limit time.Duration
	err   error
}

func (e *timedOutError) Error() string {
	return fmt.Sprintf("the call timed out after %s. Pass a longer --timeout to give it more time: %v", e.limit, e.err)
}

func (e *timedOutError) Unwrap() error { return e.err }

// LockDir is the folder for lock files: TMPDIR, else the temp folder of the OS.
func (f *Factory) LockDir() string {
	if d := f.Getenv("TMPDIR"); d != "" {
		return d
	}
	return os.TempDir()
}

// HomeDir is $HOME, else $USERPROFILE, because Windows sets only the second.
func (f *Factory) HomeDir() (string, error) {
	home := f.Getenv("HOME")
	if home == "" {
		home = f.Getenv("USERPROFILE")
	}
	if home == "" {
		return "", errors.New("cannot find the home folder: set HOME (USERPROFILE on Windows)")
	}
	return home, nil
}

// CacheDir is the cache folder of Cloud Kit. It follows XDG_CACHE_HOME, else
// the home folder. It returns "" when neither is set.
func (f *Factory) CacheDir() string {
	if x := f.Getenv("XDG_CACHE_HOME"); x != "" {
		return filepath.Join(x, "cloudkit")
	}
	for _, name := range []string{"HOME", "USERPROFILE"} {
		if h := f.Getenv(name); h != "" {
			return filepath.Join(h, ".cache", "cloudkit")
		}
	}
	return ""
}
