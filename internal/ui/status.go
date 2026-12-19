package ui

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/text"
)

const (
	// statusInterval is how often the live line redraws. The up time and the
	// countdown change each second.
	statusInterval = time.Second
	// connectGrace is how long a try must run before the line says
	// "connected". ssh and session-manager-plugin print nothing when the link
	// is up, but they exit within seconds when it is not.
	connectGrace = 3 * time.Second

	clearLine = "\r\x1b[K" // go to the start of the line, then erase it
)

// Clock is the time source of a Status and of Wait. A nil field means the real
// one. A test sets both, so no test waits for real time.
type Clock struct {
	Now func() time.Time
	// Tick returns a channel that fires every d, and a function that stops it.
	Tick func(d time.Duration) (ticks <-chan time.Time, stop func())
}

// Time is the current time of the clock.
func (c Clock) Time() time.Time { return c.now() }

// now returns the fake time, or the real time when Now is nil.
func (c Clock) now() time.Time {
	if c.Now == nil {
		return time.Now()
	}
	return c.Now()
}

// tick returns a ticker from the clock, or a real one when Tick is nil.
func (c Clock) tick(d time.Duration) (<-chan time.Time, func()) {
	if c.Tick == nil {
		t := time.NewTicker(d)
		return t.C, t.Stop
	}
	return c.Tick(d)
}

// SyncInfo is the result of one sync pass. Files and Bytes are -1 when rsync
// did not report them.
type SyncInfo struct {
	At    time.Time
	Files int64
	Bytes int64
}

// statusState is what the live line shows now.
type statusState int

const (
	stateIdle statusState = iota
	stateConnecting
	stateWaiting
	stateWatching
)

// Status keeps one line on stderr up to date for a command that runs until
// Ctrl+C: a tunnel, a port forward, or a sync with --watch.
//
// The line is live only when Progress is true and JSON is false. Otherwise
// each method writes a log line, or nothing when the log already has the
// text, so a pipe or a log file gets one line for each change of state.
//
// A child process writes to stderr too. The child must write to Writer, not
// to Err. Writer erases the status line, writes the output, and draws the
// line again below it, so the two never overwrite each other.
type Status struct {
	u     *UI
	clock Clock
	live  bool

	mu      sync.Mutex
	started bool
	stopped bool
	drawn   bool // the status line is on the screen now
	midLine bool // the child wrote text with no newline yet

	state   statusState
	name    string
	detail  string
	since   time.Time // start of the try, for the up time
	until   time.Time // end of the wait
	try     int
	path    string
	last    SyncInfo
	hasLast bool

	// hang is the child output on the rail. It is made on first use.
	hang     *HangWriter // the child output on the rail, made on first use
	cloud    string      // "aws", "gcp", or empty: the badge before the name
	began    time.Time   // start of the job, for the stop line
	drops    int         // failed tries, for the stop line
	syncs    int         // finished sync passes, for the stop line
	finished bool        // the stop line is written
}

// NewStatus returns a status line for this UI.
func (u *UI) NewStatus(clock Clock) *Status {
	return &Status{u: u, clock: clock, live: u.Progress && !u.JSON}
}

// Live reports whether the line updates in place.
func (s *Status) Live() bool { return s.live }

// Begin names the job before it starts. cloud is "aws", "gcp", or empty when
// the cloud is not known: an empty value shows no badge. job is "tunnel",
// "port-forward", or "sync --watch", and facts are the key facts of the job,
// such as "localhost:8080 → :80".
//
// With a live line and a rail that can show (stderr has color), Begin opens
// the rail, as UI.Begin does: "╭ AWS  tunnel  my-host  facts". When the
// command opened the rail already, Begin writes nothing more. With no live
// line, it writes nothing. Call Begin before Start.
func (s *Status) Begin(cloud, job, name, facts string) {
	if !s.live {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cloud = cloud
	if s.began.IsZero() {
		s.began = s.clock.now()
	}
	switch {
	case s.onRail():
		// The command opened the rail and wrote the title already.
	case s.u.railStyled():
		_ = s.u.Begin(cloud, job+"  "+name, facts)
	}
}

// onRail reports whether the live line hangs on an open rail.
func (s *Status) onRail() bool { return s.u.RailOpen() && s.u.styled() }

// Finish turns the live line into the stop line, which stays on the screen:
// "■  AWS  my-host  closed after 1h02m · 3 drops" in dim, or, with failed,
// "✗  AWS  my-host  gave up after ..." with a red mark. On a rail, the stop
// line is the end of the rail: "╰ ■ my-host  closed after 1h02m", or with a red
// ✘ for a give-up, and the rail is closed. Call it after the job ends,
// whether the user pressed Ctrl+C or not, and before stop. It does nothing
// without a live line, before the first state, or a second time.
func (s *Status) Finish(failed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.live || s.finished || s.state == stateIdle {
		return
	}
	s.finished, s.stopped = true, true
	verb, mark, railMark := "closed", s.u.Paint(ToneDim, "■"), MarkStop
	if failed {
		verb, mark, railMark = "gave up", s.u.Paint(ToneFail, "✗"), MarkFail
	}
	parts := []string{verb + " after " + formatUp(s.clock.now().Sub(s.began))}
	if s.syncs > 0 {
		parts = append(parts, fmt.Sprintf("%d %s", s.syncs, text.Plural(s.syncs, "sync")))
	}
	if s.drops > 0 {
		parts = append(parts, fmt.Sprintf("%d %s", s.drops, text.Plural(s.drops, "drop")))
	}
	text := s.u.Paint(ToneDim, s.name+"  "+strings.Join(parts, " · "))
	start := ""
	switch {
	case s.midLine:
		start = "\n" // the child left a partial line: end it first
	case s.drawn:
		start = clearLine
	}
	if s.onRail() {
		// The stop line is the end of the rail.
		_, _ = io.WriteString(s.u.Err, start)
		_ = s.u.End(railMark, text, "")
	} else {
		_, _ = io.WriteString(s.u.Err, start+s.cut(s.head(mark)+text)+"\n")
	}
	s.drawn, s.midLine = false, false
}

// Start begins the redraw ticker. The returned stop function erases the line,
// ends the ticker, and waits for it. The ticker also ends when ctx ends, so
// Ctrl+C leaves the cursor at the start of an empty line. Call stop before
// the closing message.
func (s *Status) Start(ctx context.Context) (stop func()) {
	if !s.live {
		return func() {}
	}
	s.mu.Lock()
	s.started = true
	s.mu.Unlock()

	ticks, stopTicks := s.clock.tick(statusInterval)
	quit := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer stopTicks()
		for {
			select {
			case <-ticks:
				s.mu.Lock()
				s.draw()
				s.mu.Unlock()
			case <-quit:
				s.finish()
				return
			case <-ctx.Done():
				s.finish()
				return
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() { close(quit) })
		<-done
	}
}

// finish erases the line and ends the drawing.
func (s *Status) finish() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped = true
	switch {
	case s.midLine:
		// The child left a partial line. End it, so the cursor is at the
		// start of a new line.
		_, _ = io.WriteString(s.u.Err, "\n")
		s.midLine = false
	case s.drawn:
		_, _ = io.WriteString(s.u.Err, clearLine)
	}
	s.drawn = false
}

// Writer is the stream for the stdout and stderr of a child process. Without
// a live line, it is the plain Err of the UI. On a rail, each line of the
// child hangs on the rail in dim text.
func (s *Status) Writer() io.Writer {
	if !s.live {
		return s.u.Err
	}
	if s.onRail() {
		// The output of a child hangs on the rail, dim, a line at a time.
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.hang == nil {
			s.hang = s.u.Hang(statusWriter{s})
		}
		return s.hang
	}
	return statusWriter{s}
}

// UI returns a copy of the UI whose Err keeps the status line whole, so Info
// and Warn lines do not break it. On a rail, these lines are rail lines
// already, so they do not go through the writer that hangs child output.
func (s *Status) UI() *UI {
	c := *s.u
	if s.live {
		c.Err = statusWriter{s}
	}
	return &c
}

// statusWriter is the stream that keeps the status line whole: it erases the
// line, writes the text, and draws the line again. It records whether the
// text ended with a line break, because the line must not draw over a part
// line.
type statusWriter struct{ s *Status }

func (w statusWriter) Write(p []byte) (int, error) {
	s := w.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(p) == 0 {
		return 0, nil
	}
	if s.drawn {
		_, _ = io.WriteString(s.u.Err, clearLine)
		s.drawn = false
	}
	n, err := s.u.Err.Write(p)
	s.midLine = p[len(p)-1] != '\n'
	s.draw()
	return n, err
}

// Connecting shows that a try starts. detail is the ports, such as
// ":8080 → localhost:8080". Without a live line, it writes log as an info
// line, unless log is empty.
func (s *Status) Connecting(name, detail, log string) {
	if !s.live {
		if log != "" {
			s.u.Info("%s", log)
		}
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state, s.name, s.detail = stateConnecting, name, detail
	s.since = s.clock.now()
	if s.began.IsZero() {
		s.began = s.since
	}
	s.draw()
}

// Waiting shows the wait before the next try. try is the number of that try.
// Without a live line, it writes nothing: the Fail line before it has the
// wait.
func (s *Status) Waiting(d time.Duration, try int) {
	if !s.live {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state, s.try = stateWaiting, try
	s.until = s.clock.now().Add(d)
	s.draw()
}

// Watching shows that a sync runs again and again for path. A second call
// with the same name and path keeps the last sync. Without a live line, it
// writes nothing: the banner of the command says so.
func (s *Status) Watching(name, path string) {
	if !s.live {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.name != name || s.path != path {
		s.hasLast = false
	}
	s.state, s.name, s.path = stateWatching, name, path
	if s.began.IsZero() {
		s.began = s.clock.now()
	}
	s.draw()
}

// Synced records a finished sync pass. Without a live line, it writes
// nothing: a log line every 5 seconds would bury the output.
func (s *Status) Synced(info SyncInfo) {
	if !s.live {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last, s.hasLast = info, true
	s.syncs++
	s.draw()
}

// Fail writes a line that stays on the screen, in red with color. Without a
// live line, it is a warning. It counts as a drop for the stop line.
func (s *Status) Fail(format string, args ...any) {
	if !s.live {
		s.u.Warn(format, args...)
		return
	}
	text := fmt.Sprintf(format, args...)
	msg := "● " + text
	if s.u.Color {
		msg = redStyle.Render(msg)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rail := s.onRail()
	s.drops++
	if s.drawn {
		_, _ = io.WriteString(s.u.Err, clearLine)
		s.drawn = false
	}
	if s.midLine {
		_, _ = io.WriteString(s.u.Err, "\n")
		s.midLine = false
	}
	if rail {
		_ = s.u.Line(MarkFail, text)
	} else {
		_, _ = io.WriteString(s.u.Err, msg+"\n")
	}
	s.draw()
}

// draw writes the line. The caller holds the mutex. It does nothing before
// Start, after stop, with no state, or while a line of the child is open.
func (s *Status) draw() {
	if !s.started || s.stopped || s.midLine || s.state == stateIdle {
		return
	}
	_, _ = io.WriteString(s.u.Err, clearLine+s.cut(s.render()))
	s.drawn = true
}

// cut shortens a line so it never wraps, which would break the redraw in
// place. It leaves one column free, because some terminals wrap a line that is
// as wide as the terminal. The width is read on each call, so a resize shows
// at the next draw. A cut line ends with …, and with a reset when it has
// colors, so a cut style does not run on into the next line.
func (s *Status) cut(line string) string {
	width := s.u.Columns() - 1
	if ansi.StringWidth(line) <= width {
		return line
	}
	line = ansi.Truncate(line, width, "…")
	if strings.Contains(line, "\x1b") {
		line += "\x1b[m"
	}
	return line
}

// head returns the mark, then the badge of the cloud when it is known, and
// the space before the text. A badge with color has its own padding, so the
// two forms line up.
func (s *Status) head(mark string) string {
	if s.onRail() {
		// The title has the badge. The line has the rail and the mark.
		return s.u.rail("│") + " " + mark + " "
	}
	if s.cloud == "" {
		return mark + " "
	}
	sep := "  "
	if s.u.styled() {
		sep = " "
	}
	return mark + " " + s.u.Badge(s.cloud) + sep
}

// render returns the text of the line for the state and the clock.
func (s *Status) render() string {
	now := s.clock.now()
	var dot, line string
	switch s.state {
	case stateConnecting:
		if now.Sub(s.since) >= connectGrace {
			dot = s.green("●")
			line = text.Join("  ", s.name, "connected", s.detail, "up "+formatUp(now.Sub(s.since)))
		} else {
			dot = s.yellow("◐")
			line = text.Join("  ", s.name, "connecting", s.detail)
		}
	case stateWaiting:
		dot = s.yellow("◐")
		line = text.Join("  ", s.name, "reconnecting in "+formatWait(s.until.Sub(now)), fmt.Sprintf("(try %d)", s.try))
	case stateWatching:
		dot = s.green("●")
		parts := []string{s.name, "watching " + s.path}
		if s.hasLast {
			parts = append(parts, "last sync "+s.last.At.Format("15:04"))
			if s.last.Files >= 0 {
				parts = append(parts, fmt.Sprintf("%d %s", s.last.Files, text.Plural(int(s.last.Files), "file")))
			}
			if s.last.Bytes >= 0 {
				parts = append(parts, FormatBytes(s.last.Bytes))
			}
		}
		line = text.Join("  ", parts...)
	}
	return s.head(dot) + line
}

// green, yellow, and color paint a mark when the output has color. On a
// rail the mark always has color.
func (s *Status) green(t string) string  { return s.color(greenStyle.Render, t) }
func (s *Status) yellow(t string) string { return s.color(yellowStyle.Render, t) }

func (s *Status) color(render func(...string) string, t string) string {
	if !s.u.Color && !s.onRail() {
		return t
	}
	return render(t)
}

// formatUp writes an up time as "42s", "12m", "1h05m", or "2d3h".
func formatUp(d time.Duration) string {
	d = max(d, 0)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%dd%dh", int(d.Hours())/24, int(d.Hours())%24)
}

// formatWait writes the time left as whole seconds, rounded up, so the
// countdown ends at 1s and not at 0s.
func formatWait(d time.Duration) string {
	secs := int((max(d, 0) + time.Second - 1) / time.Second)
	return fmt.Sprintf("%ds", secs)
}

// FormatBytes writes a size as "812 B" or "3.4 MB", with 1024 for each step.
func FormatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	f, i := float64(n), 0
	units := []string{"KB", "MB", "GB", "TB"}
	f /= unit
	for f >= unit && i < len(units)-1 {
		f /= unit
		i++
	}
	return fmt.Sprintf("%.1f %s", f, units[i])
}
