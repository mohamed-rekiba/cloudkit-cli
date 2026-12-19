package sshrun

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// fakeLoop builds a Loop that needs no real time. A try moves the fake clock
// by tryTime. Jitter is 0, so each wait equals the base wait.
type fakeLoop struct {
	now     time.Time
	tryTime time.Duration
	sleeps  []time.Duration
	errOut  bytes.Buffer
}

func (f *fakeLoop) loop() *Loop {
	return &Loop{
		UI:     &ui.UI{Out: &bytes.Buffer{}, Err: &f.errOut},
		Now:    func() time.Time { return f.now },
		Jitter: func() float64 { return 0 },
		Sleep: func(ctx context.Context, d time.Duration) error {
			f.sleeps = append(f.sleeps, d)
			f.now = f.now.Add(d)
			return ctx.Err()
		},
	}
}

// exits returns a try that ends with each code in turn. The counter shows how
// many tries ran.
func (f *fakeLoop) exits(tries *int, codes ...int) func(context.Context) error {
	return func(context.Context) error {
		f.now = f.now.Add(f.tryTime)
		code := codes[min(*tries, len(codes)-1)]
		*tries++
		if code == 0 {
			return nil
		}
		return &run.ExitError{Code: code, Err: fmt.Errorf("exit %d", code)}
	}
}

func seconds(ds []time.Duration) string {
	var s []string
	for _, d := range ds {
		s = append(s, fmt.Sprint(d.Seconds()))
	}
	return strings.Join(s, ",")
}

func TestLoopRecoversAfterADrop(t *testing.T) {
	t.Parallel()
	f := &fakeLoop{tryTime: time.Second}
	tries := 0

	err := f.loop().Run(context.Background(), Job{Name: "Tunnel", Tool: "ssh", Try: f.exits(&tries, 255, 255, 0), Classify: SSHOutcome})

	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if tries != 3 {
		t.Errorf("tries = %d, want 3", tries)
	}
	if got := seconds(f.sleeps); got != "5,10" {
		t.Errorf("waits = %s, want 5,10", got)
	}
	if !strings.Contains(f.errOut.String(), "Tunnel dropped (ssh exit 255). Reconnecting in 5s") {
		t.Errorf("stderr = %q", f.errOut.String())
	}
}

func TestLoopStopsAfterFiveFailedTriesWithTheLastCode(t *testing.T) {
	t.Parallel()
	f := &fakeLoop{tryTime: time.Second}
	tries := 0

	err := f.loop().Run(context.Background(), Job{Name: "Sync", Tool: "rsync", Try: f.exits(&tries, 12, 12, 12, 12, 255, 0), Classify: RsyncOutcome})

	if run.ExitCode(err) != 255 {
		t.Errorf("exit code = %d, want 255 (the last try)", run.ExitCode(err))
	}
	if tries != 5 {
		t.Errorf("tries = %d, want 5", tries)
	}
	if got := seconds(f.sleeps); got != "5,10,20,30" {
		t.Errorf("waits = %s, want 5,10,20,30", got)
	}
	if !strings.Contains(f.errOut.String(), "Giving up after 5 failed tries") {
		t.Errorf("stderr = %q", f.errOut.String())
	}
}

func TestLoopResetsAfterATryOfSixtySeconds(t *testing.T) {
	t.Parallel()
	f := &fakeLoop{tryTime: 61 * time.Second}
	tries := 0

	// Each try runs long before it drops, so each one resets the wait and the
	// count. The loop must not give up.
	codes := []int{255, 255, 255, 255, 255, 255, 255, 255, 255, 255, 0}
	err := f.loop().Run(context.Background(), Job{Name: "Tunnel", Tool: "ssh", Try: f.exits(&tries, codes...), Classify: SSHOutcome})

	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if tries != 11 {
		t.Errorf("tries = %d, want 11", tries)
	}
	for _, d := range f.sleeps {
		if d != 5*time.Second {
			t.Fatalf("waits = %s, want each wait reset to 5", seconds(f.sleeps))
		}
	}
}

func TestLoopJitterStaysInsideItsBounds(t *testing.T) {
	t.Parallel()
	for _, j := range []float64{0, 0.5, 0.999} {
		t.Run(strconv.FormatFloat(j, 'f', -1, 64), func(t *testing.T) {
			t.Parallel()
			f := &fakeLoop{tryTime: time.Second}
			l := f.loop()
			l.Jitter = func() float64 { return j }
			tries := 0

			_ = l.Run(context.Background(), Job{Name: "Sync", Tool: "rsync", Try: f.exits(&tries, 12), Classify: RsyncOutcome})

			bases := []time.Duration{5, 10, 20, 30}
			for i, d := range f.sleeps {
				hi := bases[i] * time.Second
				lo := hi * 8 / 10
				if d < lo || d > hi {
					t.Errorf("jitter %v: wait %d = %v, want in [%v, %v]", j, i, d, lo, hi)
				}
			}
		})
	}
}

func TestRsyncExitCodes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		codes    []int
		wantErr  int
		wantTry  int
		describe string
	}{
		{[]int{0}, 0, 1, "0 is success"},
		{[]int{24}, 0, 1, "24 is success"},
		{[]int{10, 0}, 0, 2, "10 starts another try"},
		{[]int{12, 0}, 0, 2, "12 starts another try"},
		{[]int{30, 0}, 0, 2, "30 starts another try"},
		{[]int{35, 0}, 0, 2, "35 starts another try"},
		{[]int{255, 0}, 0, 2, "255 starts another try"},
		{[]int{23, 0}, 23, 1, "23 stops the sync"},
		{[]int{1, 0}, 1, 1, "1 stops the sync"},
	}
	for _, tt := range tests {
		t.Run(tt.describe, func(t *testing.T) {
			t.Parallel()
			f := &fakeLoop{tryTime: time.Second}
			tries := 0

			err := f.loop().Run(context.Background(), Job{Name: "Sync", Tool: "rsync", Try: f.exits(&tries, tt.codes...), Classify: RsyncOutcome})

			if run.ExitCode(err) != tt.wantErr || tries != tt.wantTry {
				t.Errorf("exit = %d after %d tries, want %d after %d", run.ExitCode(err), tries, tt.wantErr, tt.wantTry)
			}
		})
	}
}

func TestLoopWatchRunsAgainAfterACleanPass(t *testing.T) {
	t.Parallel()
	f := &fakeLoop{tryTime: time.Second}
	tries := 0

	// A drop in the middle of a watch must not end it. Only the stop code
	// does.
	err := f.loop().Run(context.Background(), Job{Name: "Sync", Tool: "rsync", Watch: true, Try: f.exits(&tries, 0, 0, 12, 0, 99), Classify: RsyncOutcome})

	if run.ExitCode(err) != 99 {
		t.Errorf("exit = %d, want 99", run.ExitCode(err))
	}
	if got := seconds(f.sleeps); got != "5,5,5,5" {
		t.Errorf("waits = %s, want 5,5,5,5", got)
	}
}

func TestLoopACleanPassResetsTheCountOfFailedTries(t *testing.T) {
	t.Parallel()
	f := &fakeLoop{tryTime: time.Second}
	tries := 0

	// A clean pass resets the count. Without the reset, the 5th drop in total
	// would end the loop.
	codes := []int{12, 12, 12, 12, 0, 12, 12, 12, 12, 99}
	err := f.loop().Run(context.Background(), Job{Name: "Sync", Tool: "rsync", Watch: true, Try: f.exits(&tries, codes...), Classify: RsyncOutcome})

	if run.ExitCode(err) != 99 || strings.Contains(f.errOut.String(), "Giving up") {
		t.Errorf("exit = %d, stderr = %q; want 99 and no give-up", run.ExitCode(err), f.errOut.String())
	}
}

func TestLoopRunsBeforeEachTry(t *testing.T) {
	t.Parallel()
	f := &fakeLoop{tryTime: time.Second}
	tries, befores := 0, 0

	_ = f.loop().Run(context.Background(), Job{
		Name: "Tunnel", Tool: "ssh", Classify: SSHOutcome,
		Before: func(context.Context) { befores++ },
		Try:    f.exits(&tries, 255, 255, 0),
	})

	if befores != 3 {
		t.Errorf("before ran %d times, want 3", befores)
	}
}

func TestLoopStopsOnCtrlC(t *testing.T) {
	t.Parallel()
	f := &fakeLoop{tryTime: time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	tries := 0

	err := f.loop().Run(ctx, Job{Name: "Tunnel", Tool: "ssh", Classify: SSHOutcome, Try: func(context.Context) error {
		tries++
		cancel()
		return fmt.Errorf("ssh: %w", context.Canceled)
	}})

	if !errors.Is(err, context.Canceled) || tries != 1 {
		t.Errorf("err = %v after %d tries, want context.Canceled after 1", err, tries)
	}
}
