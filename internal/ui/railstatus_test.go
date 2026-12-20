package ui

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// newRailStatusRig builds a status rig whose stderr has color, so Begin
// opens a rail.
func newRailStatusRig(cols int) *statusRig {
	r := newStatusRig(true, false, true)
	r.s.u.ErrColor = true
	r.resize(cols)
	return r
}

func TestStatusBeginOpensTheRailWithTheBadgeAndTheFacts(t *testing.T) {
	t.Parallel()
	r := newRailStatusRig(100)
	stop := r.s.Start(context.Background())
	defer stop()
	r.s.Begin("aws", "tunnel", "my-host", "203.0.113.7:8080 → localhost:8080")
	if !r.s.u.RailOpen() {
		t.Error("Begin did not open the rail")
	}
	got := ansi.Strip(r.errOut.String())
	if want := "╭  AWS  tunnel  my-host  203.0.113.7:8080 → localhost:8080\n"; got != want {
		t.Errorf("title = %q, want %q", got, want)
	}
}

func TestStatusBeginKeepsTheRailThatTheCommandOpened(t *testing.T) {
	t.Parallel()
	r := newRailStatusRig(100)
	if err := r.s.u.Begin("aws", "ec2 tunnel", "my-host"); err != nil {
		t.Fatal(err)
	}
	before := r.errOut.String()
	r.s.Begin("aws", "tunnel", "my-host", "facts")
	if r.errOut.String() != before {
		t.Errorf("Begin wrote a second title: %q", r.errOut.String()[len(before):])
	}
}

func TestStatusLiveLineIsOnTheRailWithTheLiveMarks(t *testing.T) {
	t.Parallel()
	r := newRailStatusRig(100)
	stop := r.s.Start(context.Background())
	defer stop()
	r.s.Begin("aws", "tunnel", "my-host", ":2222 → :22")
	r.s.Connecting("my-host", ":2222 → :22", "")
	if got, want := ansi.Strip(r.screen()), "│ ◐ my-host  connecting  :2222 → :22"; got != want {
		t.Errorf("connecting = %q, want %q", got, want)
	}
	if !strings.Contains(r.screen(), ansiYellow+"◐") {
		t.Errorf("the connecting mark is not yellow: %q", r.screen())
	}
	r.advance(12*time.Minute + 5*time.Second)
	r.s.Synced(SyncInfo{}) // forces a redraw after the grace time
	if got, want := ansi.Strip(r.screen()), "│ ● my-host  connected  :2222 → :22  up 12m"; got != want {
		t.Errorf("connected = %q, want %q", got, want)
	}
	if !strings.Contains(r.screen(), ansiGreen+"●") {
		t.Errorf("the connected mark is not green: %q", r.screen())
	}
}

func TestStatusFailLineIsAFailureLineOnTheRail(t *testing.T) {
	t.Parallel()
	r := newRailStatusRig(100)
	stop := r.s.Start(context.Background())
	defer stop()
	r.s.Begin("aws", "tunnel", "my-host", "")
	r.s.Connecting("my-host", "", "")
	r.s.Fail("Tunnel dropped: %s", "exit 255")
	if got := ansi.Strip(r.errOut.String()); !strings.Contains(got, "│ ✘ Tunnel dropped: exit 255\n") {
		t.Errorf("no failure line on the rail: %q", got)
	}
}

func TestStatusStopLineClosesTheRailThroughEnd(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		failed bool
		want   string
		tone   string
	}{
		{"closed", false, "╰ ■ my-host  closed after 1h02m · 3 drops\n", ansiGray + "■"},
		{"gave up", true, "╰ ✘ my-host  gave up after 1h02m · 3 drops\n", ansiRed + "✘"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := newRailStatusRig(100)
			stop := r.s.Start(context.Background())
			r.s.Begin("aws", "tunnel", "my-host", "")
			r.s.Connecting("my-host", ":2222 → :22", "")
			for range 3 {
				r.s.Fail("Tunnel dropped")
			}
			r.advance(time.Hour + 2*time.Minute)
			r.s.Finish(tt.failed)
			stop()
			if got := ansi.Strip(r.screen()); got != tt.want {
				t.Errorf("stop line = %q, want %q", got, tt.want)
			}
			if !strings.Contains(r.screen(), tt.tone) {
				t.Errorf("the mark has no %q: %q", tt.tone, r.screen())
			}
			if r.s.u.RailOpen() {
				t.Error("Finish left the rail open")
			}
			before := r.errOut.String()
			r.s.Finish(true)
			if r.errOut.String() != before {
				t.Errorf("a second Finish wrote %q", r.errOut.String()[len(before):])
			}
		})
	}
}

func TestStatusChildOutputHangsOnTheRailAndTheLineComesBack(t *testing.T) {
	t.Parallel()
	r := newRailStatusRig(100)
	stop := r.s.Start(context.Background())
	defer stop()
	r.s.Begin("aws", "tunnel", "my-host", "")
	r.s.Connecting("my-host", "", "")
	_, _ = r.s.Writer().Write([]byte("Warning: permanently added\n"))
	out := ansi.Strip(r.errOut.String())
	if !strings.Contains(out, "│   Warning: permanently added\n") {
		t.Errorf("the child output is not on the rail: %q", out)
	}
	if !strings.HasSuffix(out, "│ ◐ my-host  connecting") {
		t.Errorf("the live line did not come back: %q", out)
	}
}

func TestStatusRailLinesFitTheTerminalAt60And100And120(t *testing.T) {
	t.Parallel()
	for _, cols := range []int{60, 100, 120} {
		t.Run(strconv.Itoa(cols), func(t *testing.T) {
			t.Parallel()
			r := newRailStatusRig(cols)
			stop := r.s.Start(context.Background())
			r.s.Begin("aws", "port-forward", "my-host-with-a-long-name", "203.0.113.7:8080 → localhost:8080 and more facts")
			r.s.Connecting("my-host-with-a-long-name", ":8080 → localhost:8080 and more facts here", "")
			r.advance(time.Hour)
			r.s.Fail("A long failure text that goes past the edge of the terminal for sure, %s", strings.Repeat("x", 80))
			r.s.Synced(SyncInfo{}) // a redraw
			r.s.Finish(false)
			stop()
			for i, l := range strings.Split(ansi.Strip(strings.ReplaceAll(r.errOut.String(), clearLine, "\n")), "\n") {
				if w := ansi.StringWidth(l); w > cols-1 {
					t.Errorf("line %d is %d columns, want at most %d: %q", i, w, cols-1, l)
				}
			}
		})
	}
}

func TestStatusUIDrawsRailLinesWithoutHangingThemTwice(t *testing.T) {
	t.Parallel()
	r := newRailStatusRig(100)
	stop := r.s.Start(context.Background())
	defer stop()
	r.s.Begin("aws", "tunnel", "my-host", "")
	r.s.Connecting("my-host", "", "")
	r.s.UI().Info("Key written")
	if out := ansi.Strip(r.errOut.String()); !strings.Contains(out, "│ ● Key written\n") || strings.Contains(out, "│   │") {
		t.Errorf("the info line is wrong: %q", out)
	}
}
