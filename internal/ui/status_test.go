package ui

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// statusRig builds a live status line on a fake terminal. It has a fake clock
// and a ticker that the test fires by hand.
type statusRig struct {
	errOut bytes.Buffer
	mu     sync.Mutex
	now    time.Time
	ticks  chan time.Time
	width  int // width of the fake terminal. 0 means unknown.
	s      *Status
}

func newStatusRig(progress, jsonOut, color bool) *statusRig {
	r := &statusRig{now: time.Date(2026, 1, 2, 10, 42, 0, 0, time.UTC), ticks: make(chan time.Time)}
	u := &UI{Out: &bytes.Buffer{}, Err: &syncWriter{r: r}, Progress: progress, JSON: jsonOut, Color: color,
		Width: func() int {
			r.mu.Lock()
			defer r.mu.Unlock()
			return r.width
		}}
	r.s = u.NewStatus(Clock{
		Now: func() time.Time {
			r.mu.Lock()
			defer r.mu.Unlock()
			return r.now
		},
		Tick: func(time.Duration) (<-chan time.Time, func()) { return r.ticks, func() {} },
	})
	return r
}

// syncWriter is a buffer with a lock. The test reads it while the ticker
// goroutine writes.
type syncWriter struct{ r *statusRig }

func (w *syncWriter) Write(p []byte) (int, error) { return w.r.errOut.Write(p) }

func (r *statusRig) resize(cols int) {
	r.mu.Lock()
	r.width = cols
	r.mu.Unlock()
}

func (r *statusRig) advance(d time.Duration) {
	r.mu.Lock()
	r.now = r.now.Add(d)
	r.mu.Unlock()
}

// tick fires the ticker once. The goroutine draws a little later, so a test
// must call waitScreen before it checks the result.
func (r *statusRig) tick() { r.ticks <- r.nowValue() }

func (r *statusRig) nowValue() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.now
}

// waitScreen waits until the last line of the screen is want.
func (r *statusRig) waitScreen(t *testing.T, want string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		if got := r.screen(); got == want {
			return
		} else if time.Now().After(deadline) {
			t.Fatalf("screen = %q, want %q", got, want)
		}
		time.Sleep(time.Millisecond)
	}
}

// lastLine returns what the screen shows on its last line: the text after
// the last \r\x1b[K.
func (r *statusRig) screen() string {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	out := r.errOut.String()
	if i := strings.LastIndex(out, clearLine); i >= 0 {
		return out[i+len(clearLine):]
	}
	return out
}

func TestStatusShowsEachStateInPlace(t *testing.T) {
	t.Parallel()
	r := newStatusRig(true, false, false)
	stop := r.s.Start(context.Background())
	defer stop()

	r.s.Connecting("my-host", ":8080 → localhost:8080", "log")
	if got, want := r.screen(), "◐ my-host  connecting  :8080 → localhost:8080"; got != want {
		t.Errorf("connecting = %q, want %q", got, want)
	}

	r.s.Waiting(5*time.Second, 3)
	if got, want := r.screen(), "◐ my-host  reconnecting in 5s  (try 3)"; got != want {
		t.Errorf("waiting = %q, want %q", got, want)
	}

	// The ticker alone must redraw the countdown, with no call from the
	// loop.
	r.advance(2 * time.Second)
	r.tick()
	r.waitScreen(t, "◐ my-host  reconnecting in 3s  (try 3)")

	r.s.Connecting("my-host", ":8080 → localhost:8080", "")
	r.advance(12*time.Minute + 5*time.Second)
	r.tick()
	r.waitScreen(t, "● my-host  connected  :8080 → localhost:8080  up 12m")
}

func TestStatusUpdatesWithCarriageReturnAndErase(t *testing.T) {
	t.Parallel()
	r := newStatusRig(true, false, false)
	stop := r.s.Start(context.Background())
	defer stop()

	r.s.Connecting("h", "", "")
	r.s.Waiting(time.Second, 2)

	want := clearLine + "◐ h  connecting" + clearLine + "◐ h  reconnecting in 1s  (try 2)"
	if got := r.errOut.String(); got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}
}

func TestStatusWatchingLine(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		info *SyncInfo
		want string
	}{
		{"before the first sync", nil, "● web  watching ./src"},
		{"time, files, size", &SyncInfo{Files: 12, Bytes: 3_565_158}, "● web  watching ./src  last sync 10:42  12 files  3.4 MB"},
		{"one file", &SyncInfo{Files: 1, Bytes: 812}, "● web  watching ./src  last sync 10:42  1 file  812 B"},
		{"time only", &SyncInfo{Files: -1, Bytes: -1}, "● web  watching ./src  last sync 10:42"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := newStatusRig(true, false, false)
			stop := r.s.Start(context.Background())
			defer stop()

			r.s.Watching("web", "./src")
			if tt.info != nil {
				info := *tt.info
				info.At = r.nowValue()
				r.s.Synced(info)
			}

			if got := r.screen(); got != tt.want {
				t.Errorf("line = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestStatusColors(t *testing.T) {
	t.Parallel()
	r := newStatusRig(true, false, true)
	stop := r.s.Start(context.Background())
	defer stop()

	r.s.Connecting("h", "", "")
	yellow := r.screen()
	r.s.Waiting(time.Second, 2)
	waiting := r.screen()
	r.s.Fail("dropped")
	failLine := r.errOut.String()
	r.s.Connecting("h", "", "")
	r.advance(5 * time.Second)
	r.s.Waiting(time.Second, 2) // forces a redraw
	r.s.Connecting("h", "", "")
	r.advance(5 * time.Second)
	r.s.Fail("x") // forces a redraw after the grace time
	connected := r.screen()

	if !strings.Contains(yellow, "\x1b[33m") {
		t.Errorf("connecting has no yellow: %q", yellow)
	}
	if !strings.Contains(waiting, "\x1b[33m") {
		t.Errorf("waiting has no yellow: %q", waiting)
	}
	if !strings.Contains(failLine, "\x1b[31m") {
		t.Errorf("the failure line has no red: %q", failLine)
	}
	if !strings.Contains(connected, "\x1b[32m") {
		t.Errorf("connected has no green: %q", connected)
	}
}

func TestStatusWithoutATerminalWritesLogLines(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name          string
		progress, jsn bool
	}{{"no terminal", false, false}, {"json", true, true}} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := newStatusRig(tt.progress, tt.jsn, false)
			stop := r.s.Start(context.Background())

			r.s.Connecting("h", ":1 → x:1", "  Connecting. The tunnel is up when no errors follow.")
			r.s.Waiting(5*time.Second, 2)
			r.s.Watching("h", "p")
			r.s.Synced(SyncInfo{At: r.nowValue()})
			r.s.Fail("Tunnel dropped. Reconnecting in 5s...")
			_, _ = r.s.Writer().Write([]byte("child line\n"))
			stop()

			want := "  Connecting. The tunnel is up when no errors follow.\nWarning: Tunnel dropped. Reconnecting in 5s...\nchild line\n"
			if got := r.errOut.String(); got != want {
				t.Errorf("stderr = %q, want %q", got, want)
			}
			if strings.Contains(r.errOut.String(), "\x1b") || strings.Contains(r.errOut.String(), "\r") {
				t.Errorf("escape codes without a terminal: %q", r.errOut.String())
			}
		})
	}
}

func TestStatusClearsTheLineBeforeChildOutput(t *testing.T) {
	t.Parallel()
	r := newStatusRig(true, false, false)
	stop := r.s.Start(context.Background())
	defer stop()
	r.s.Connecting("h", "", "")

	_, _ = r.s.Writer().Write([]byte("ssh: warning\n"))

	want := clearLine + "◐ h  connecting" + clearLine + "ssh: warning\n" + clearLine + "◐ h  connecting"
	if got := r.errOut.String(); got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}
}

func TestStatusWaitsForTheEndOfAPartialChildLine(t *testing.T) {
	t.Parallel()
	r := newStatusRig(true, false, false)
	stop := r.s.Start(context.Background())
	r.s.Connecting("h", "", "")

	_, _ = r.s.Writer().Write([]byte("partial"))
	r.s.Waiting(time.Second, 2) // must not draw: a line of the child is open
	_, _ = r.s.Writer().Write([]byte(" line\n"))
	stop()

	want := clearLine + "◐ h  connecting" + clearLine + "partial" + " line\n" + clearLine + "◐ h  reconnecting in 1s  (try 2)" + clearLine
	if got := r.errOut.String(); got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}
}

func TestStatusStopClearsTheLineAndSecondStopIsSafe(t *testing.T) {
	t.Parallel()
	r := newStatusRig(true, false, false)
	stop := r.s.Start(context.Background())
	r.s.Connecting("h", "", "")

	stop()
	stop()
	r.s.Waiting(time.Second, 2) // must not draw after stop

	want := clearLine + "◐ h  connecting" + clearLine
	if got := r.errOut.String(); got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}
}

func TestStatusCtrlCClearsTheLine(t *testing.T) {
	t.Parallel()
	r := newStatusRig(true, false, false)
	ctx, cancel := context.WithCancel(context.Background())
	stop := r.s.Start(ctx)
	r.s.Connecting("h", "", "")

	cancel()
	stop() // returns after the goroutine ends

	if got := r.screen(); got != "" {
		t.Errorf("screen = %q, want an empty line", got)
	}
	if !strings.HasSuffix(r.errOut.String(), clearLine) {
		t.Errorf("stderr = %q, want it to end with the erase", r.errOut.String())
	}
}

func TestFormatUpAndBytes(t *testing.T) {
	t.Parallel()
	for in, want := range map[time.Duration]string{
		42 * time.Second: "42s", 12 * time.Minute: "12m", 65 * time.Minute: "1h05m", 51 * time.Hour: "2d3h",
	} {
		t.Run("formatUp "+in.String(), func(t *testing.T) {
			if got := formatUp(in); got != want {
				t.Errorf("formatUp(%s) = %q, want %q", in, got, want)
			}
		})
	}
	for in, want := range map[int64]string{0: "0 B", 1023: "1023 B", 1024: "1.0 KB", 3565158: "3.4 MB"} {
		t.Run("FormatBytes "+strconv.FormatInt(in, 10), func(t *testing.T) {
			if got := FormatBytes(in); got != want {
				t.Errorf("FormatBytes(%d) = %q, want %q", in, got, want)
			}
		})
	}
}

func TestStatusLineHasTheBadgeBeforeTheName(t *testing.T) {
	t.Parallel()
	t.Run("color", func(t *testing.T) {
		t.Parallel()
		r := newStatusRig(true, false, true)
		stop := r.s.Start(context.Background())
		defer stop()

		r.s.Begin("aws", "tunnel", "my-host", ":2222 → :22")
		r.s.Connecting("my-host", ":2222 → :22", "")
		if got, want := ansi.Strip(r.screen()), "◐  AWS  my-host  connecting  :2222 → :22"; got != want {
			t.Errorf("connecting = %q, want %q", got, want)
		}
		r.advance(12*time.Minute + 5*time.Second)
		r.s.Fail("x") // a redraw, after the grace time
		if got, want := ansi.Strip(r.screen()), "●  AWS  my-host  connected  :2222 → :22  up 12m"; got != want {
			t.Errorf("connected = %q, want %q", got, want)
		}
	})
	t.Run("no color", func(t *testing.T) {
		t.Parallel()
		r := newStatusRig(true, false, false)
		stop := r.s.Start(context.Background())
		defer stop()

		r.s.Begin("gcp", "port-forward", "my-vm", "")
		r.s.Watching("my-vm", "./app")
		if got, want := r.screen(), "● GCP  my-vm  watching ./app"; got != want {
			t.Errorf("line = %q, want %q", got, want)
		}
	})
	t.Run("unknown cloud has no badge", func(t *testing.T) {
		t.Parallel()
		r := newStatusRig(true, false, true)
		stop := r.s.Start(context.Background())
		defer stop()

		r.s.Begin("", "tunnel", "my-host", "")
		r.s.Connecting("my-host", "", "")
		if got, want := ansi.Strip(r.screen()), "◐ my-host  connecting"; got != want {
			t.Errorf("line = %q, want %q", got, want)
		}
	})
}

func TestStatusBeginWritesNothingWithColorOnStdoutOnly(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name                 string
		progress, jsn, color bool
		want                 bool
	}{
		{"color on stdout only", true, false, true, false},
		{"no color", true, false, false, false},
		{"json", true, true, true, false},
		{"no terminal", false, false, true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := newStatusRig(tt.progress, tt.jsn, tt.color)
			r.s.Begin("aws", "port-forward", "my-host", "localhost:8080 → :80")
			got := r.errOut.String()
			if !tt.want {
				if got != "" {
					t.Errorf("banner = %q, want none", got)
				}
				return
			}
			plain := ansi.Strip(got)
			for _, s := range []string{"◆  AWS  port-forward  my-host", "localhost:8080 → :80", "╭", "╰"} {
				if !strings.Contains(plain, s) {
					t.Errorf("banner does not contain %q:\n%s", s, plain)
				}
			}
			for _, l := range strings.Split(strings.TrimRight(plain, "\n"), "\n") {
				if w := ansi.StringWidth(l); w > 80 {
					t.Errorf("banner line is %d columns: %q", w, l)
				}
			}
		})
	}
}

func TestStatusLineIsCutToTheWidth(t *testing.T) {
	t.Parallel()
	for _, color := range []bool{false, true} {
		for _, cols := range []int{40, 60, 100, 160} {
			t.Run(fmt.Sprintf("color=%v width=%d", color, cols), func(t *testing.T) {
				r := newStatusRig(true, false, color)
				r.resize(cols)
				stop := r.s.Start(context.Background())
				r.s.Begin("aws", "tunnel", "my-host", "")
				r.s.Connecting("my-long-host-name-for-a-test", ":2222 → i-0123456789abcdef0.us-east-1.compute.internal:22", "")
				r.advance(time.Hour)
				r.s.Fail("x") // a redraw, after the grace time
				line := ansi.Strip(r.screen())
				stop()

				if w := ansi.StringWidth(line); w > cols-1 {
					t.Errorf("line is %d columns: %q", w, line)
				}
				if cols < 160 && !strings.HasSuffix(line, "…") {
					t.Errorf("a cut line must end with …: %q", line)
				}
				if cols == 160 && strings.Contains(line, "…") {
					t.Errorf("a line that fits was cut: %q", line)
				}
			})
		}
	}
}

func TestStatusLineFollowsAResize(t *testing.T) {
	t.Parallel()
	r := newStatusRig(true, false, false)
	r.resize(100)
	stop := r.s.Start(context.Background())
	defer stop()
	r.s.Connecting("my-host", ":8080 → localhost:8080 and a long tail of text", "")
	full := r.screen()

	r.resize(35)
	r.advance(time.Second)
	r.tick()
	deadline := time.Now().Add(2 * time.Second)
	for ansi.StringWidth(r.screen()) >= 35 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}

	if got := r.screen(); ansi.StringWidth(got) > 34 || !strings.HasSuffix(got, "…") {
		t.Errorf("after the resize, line = %q, want at most 34 columns ending with … (was %q)", got, full)
	}
}

func TestStatusCutKeepsColorsClosed(t *testing.T) {
	t.Parallel()
	r := newStatusRig(true, false, true)
	r.resize(30)
	stop := r.s.Start(context.Background())
	defer stop()
	r.s.Begin("aws", "tunnel", "my-host", "")
	r.s.Connecting("my-long-host-name-for-a-test", ":2222 → :22", "")

	line := r.screen()
	if !strings.HasSuffix(line, "\x1b[m") && !strings.HasSuffix(line, "\x1b[0m") {
		t.Errorf("a cut line must end with a reset: %q", line)
	}
}

func TestStatusStopLine(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		cancel bool
		failed bool
		syncs  bool
		want   string
	}{
		{"closed", false, false, false, "■  AWS  my-host  closed after 1h02m · 3 drops\n"},
		{"closed by Ctrl+C", true, false, false, "■  AWS  my-host  closed after 1h02m · 3 drops\n"},
		{"gave up", false, true, false, "✗  AWS  my-host  gave up after 1h02m · 3 drops\n"},
		{"watch", false, false, true, "■  AWS  my-host  closed after 1h02m · 2 syncs · 3 drops\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := newStatusRig(true, false, true)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			stop := r.s.Start(ctx)
			r.s.Begin("aws", "tunnel", "my-host", "")
			if tt.syncs {
				r.s.Watching("my-host", "./app")
				r.s.Synced(SyncInfo{At: r.nowValue(), Files: 1, Bytes: 1})
				r.s.Synced(SyncInfo{At: r.nowValue(), Files: 1, Bytes: 1})
			} else {
				r.s.Connecting("my-host", ":2222 → :22", "")
			}
			for range 3 {
				r.s.Fail("Tunnel dropped")
			}
			r.advance(time.Hour + 2*time.Minute)
			if tt.cancel {
				cancel()
			}

			r.s.Finish(tt.failed)
			stop()

			out := r.errOut.String()
			if got := ansi.Strip(r.screen()); got != tt.want {
				t.Errorf("last line = %q, want %q", got, tt.want)
			}
			wantTone := "\x1b[90m" // bright black, the dim style
			if tt.failed {
				wantTone = "\x1b[31m"
			}
			last := out[strings.LastIndex(out, clearLine):]
			if !strings.Contains(last, wantTone) {
				t.Errorf("the stop line has no %q: %q", wantTone, last)
			}
			// A second Finish and a later draw must change nothing.
			before := r.errOut.String()
			r.s.Finish(true)
			r.s.Waiting(time.Second, 9)
			if r.errOut.String() != before {
				t.Errorf("output after the stop line: %q", r.errOut.String()[len(before):])
			}
		})
	}
}

func TestStatusStopLineWithoutDropsAndWithoutALiveLine(t *testing.T) {
	t.Parallel()
	r := newStatusRig(true, false, false)
	stop := r.s.Start(context.Background())
	r.s.Connecting("my-host", "", "")
	r.advance(42 * time.Second)
	r.s.Finish(false)
	stop()
	if got, want := r.screen(), "■ my-host  closed after 42s\n"; got != want {
		t.Errorf("stop line = %q, want %q", got, want)
	}

	for _, tt := range []struct{ progress, jsn bool }{{false, false}, {true, true}} {
		r := newStatusRig(tt.progress, tt.jsn, true)
		stop := r.s.Start(context.Background())
		r.s.Connecting("my-host", "", "")
		r.s.Finish(true)
		stop()
		if got := r.errOut.String(); got != "" {
			t.Errorf("progress=%v json=%v: stderr = %q, want nothing", tt.progress, tt.jsn, got)
		}
	}
}
