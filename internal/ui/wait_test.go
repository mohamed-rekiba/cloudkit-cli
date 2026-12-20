package ui

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// waitRig builds a UI on a fake terminal with a fake clock. The test fires
// each timer by hand, so no test waits for real time.
type waitRig struct {
	t     *testing.T
	u     *UI
	mu    sync.Mutex
	buf   bytes.Buffer
	now   time.Time
	ticks map[time.Duration]chan time.Time
	wrote chan struct{}
}

func newWaitRig(t *testing.T, color bool) *waitRig {
	t.Helper()
	r := &waitRig{
		t:     t,
		now:   time.Date(2026, 1, 2, 10, 42, 0, 0, time.UTC),
		ticks: map[time.Duration]chan time.Time{},
		wrote: make(chan struct{}, 1000),
	}
	r.u = &UI{Out: &bytes.Buffer{}, Err: r, Progress: true, Color: color, Clock: Clock{
		Now: func() time.Time {
			r.mu.Lock()
			defer r.mu.Unlock()
			return r.now
		},
		Tick: func(d time.Duration) (<-chan time.Time, func()) { return r.timer(d), func() {} },
	}}
	return r
}

func (r *waitRig) Write(p []byte) (int, error) {
	r.mu.Lock()
	n, err := r.buf.Write(p)
	r.mu.Unlock()
	select {
	case r.wrote <- struct{}{}:
	default:
	}
	return n, err
}

func (r *waitRig) timer(d time.Duration) chan time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ticks[d] == nil {
		r.ticks[d] = make(chan time.Time)
	}
	return r.ticks[d]
}

// fire sends one tick of the timer of d and waits until the code takes it.
func (r *waitRig) fire(d time.Duration) {
	r.t.Helper()
	select {
	case r.timer(d) <- r.Time():
	case <-time.After(5 * time.Second):
		r.t.Fatalf("nobody waits for the timer of %v", d)
	}
}

func (r *waitRig) advance(d time.Duration) {
	r.mu.Lock()
	r.now = r.now.Add(d)
	r.mu.Unlock()
}

func (r *waitRig) Time() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.now
}

func (r *waitRig) out() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buf.String()
}

// waitFor blocks until the output holds s, or fails the test after a time
// limit.
func (r *waitRig) waitFor(s string) {
	r.t.Helper()
	deadline := time.After(5 * time.Second)
	for !strings.Contains(r.out(), s) {
		select {
		case <-r.wrote:
		case <-deadline:
			r.t.Fatalf("the output never held %q: %q", s, r.out())
		}
	}
}

// run calls Wait in a goroutine. The function under test runs until the test
// sends on release.
func (r *waitRig) run(ctx context.Context, fn func(context.Context, *Progress) error) <-chan error {
	res := make(chan error, 1)
	go func() { res <- r.u.Wait(ctx, "Find `my-instance`", fn) }()
	return res
}

func release(ch chan struct{}) func(context.Context, *Progress) error {
	return func(ctx context.Context, _ *Progress) error {
		select {
		case <-ch:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func TestWaitStartsShowingOnlyAfterTheDelayAndLeavesTheTimeOnSuccess(t *testing.T) {
	t.Parallel()
	r := newWaitRig(t, true)
	gate := make(chan struct{})
	res := r.run(context.Background(), release(gate))

	if got := r.out(); got != "" {
		t.Fatalf("Wait wrote %q before the delay", got)
	}
	r.fire(waitDelay)
	r.waitFor("my-instance")
	frame := r.out()
	if !strings.Contains(frame, "\x1b[?25l") {
		t.Errorf("the cursor is not hidden: %q", frame)
	}
	if !strings.Contains(frame, ansiCyan+"⠂") {
		t.Errorf("the first frame is not a cyan braille mark: %q", frame)
	}

	r.advance(1250 * time.Millisecond)
	close(gate)
	if err := <-res; err != nil {
		t.Fatal(err)
	}
	got := r.out()
	if !strings.Contains(got, "\x1b[?25h") {
		t.Errorf("the cursor is not shown again: %q", got)
	}
	if want := "✔ Find my-instance 1.25s\n"; !strings.HasSuffix(stripCodes(got), want) {
		t.Errorf("the last line = %q, want it to end with %q", stripCodes(got), want)
	}
	if !strings.Contains(got, ansiGreen+"✔") || !strings.Contains(got, ansiGray+"1.25s") {
		t.Errorf("the result line has no green mark or dim time: %q", got)
	}
}

func TestWaitWritesNothingForACallThatEndsBeforeTheDelay(t *testing.T) {
	t.Parallel()
	r := newWaitRig(t, true)
	err := r.u.Wait(context.Background(), "label", func(context.Context, *Progress) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if got := r.out(); got != "" {
		t.Errorf("Wait wrote %q for a fast call", got)
	}
}

func TestWaitLeavesNoLineOnFailureAndReturnsTheError(t *testing.T) {
	t.Parallel()
	r := newWaitRig(t, true)
	boom := errors.New("boom")
	gate := make(chan struct{})
	res := r.run(context.Background(), func(context.Context, *Progress) error {
		<-gate
		return boom
	})
	r.fire(waitDelay)
	r.waitFor("my-instance")
	close(gate)
	if err := <-res; !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
	got := r.out()
	if strings.Contains(got, "✔") {
		t.Errorf("a failed wait left a done line: %q", got)
	}
	if !strings.HasSuffix(got, "\x1b[?25h\r\x1b[K") {
		t.Errorf("a failed wait did not clear the line and show the cursor: %q", got)
	}
}

func TestWaitStopsCleanlyWhenTheContextEnds(t *testing.T) {
	t.Parallel()
	r := newWaitRig(t, true)
	ctx, cancel := context.WithCancel(context.Background())
	res := r.run(ctx, release(make(chan struct{})))
	r.fire(waitDelay)
	r.waitFor("my-instance")
	cancel()
	if err := <-res; !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	got := r.out()
	if strings.Contains(got, "✔") || !strings.HasSuffix(got, "\x1b[?25h\r\x1b[K") {
		t.Errorf("a canceled wait left %q", got)
	}
}

func TestWaitCanceledBeforeTheDelayWritesNothing(t *testing.T) {
	t.Parallel()
	r := newWaitRig(t, true)
	ctx, cancel := context.WithCancel(context.Background())
	res := r.run(ctx, release(make(chan struct{})))
	cancel()
	if err := <-res; !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if got := r.out(); got != "" {
		t.Errorf("Wait wrote %q before it showed", got)
	}
}

func TestWaitIsSilentWithoutProgressOrWithJSON(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]func(*UI){
		"no progress": func(u *UI) { u.Progress = false },
		"json":        func(u *UI) { u.JSON = true },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newWaitRig(t, true)
			set(r.u)
			want := errors.New("from fn")
			var got *Progress
			err := r.u.Wait(context.Background(), "label", func(_ context.Context, p *Progress) error {
				got = p
				p.Label("more")
				p.Step(Row{Result: ResultOK, Name: "x"})
				p.Summary("done")
				return want
			})
			if !errors.Is(err, want) {
				t.Errorf("err = %v, want the error of fn", err)
			}
			if got != nil {
				t.Error("fn got a Progress while nothing shows")
			}
			if out := r.out(); out != "" {
				t.Errorf("Wait wrote %q", out)
			}
		})
	}
}

func TestProgressMethodsAreSafeOnANilValue(t *testing.T) {
	t.Parallel()
	var p *Progress
	p.Label("text")
	p.Step(Row{Result: ResultOK, Name: "x"})
	p.Summary("line")
}

func TestWaitShowsTheNewLabelOnTheNextFrame(t *testing.T) {
	t.Parallel()
	r := newWaitRig(t, true)
	gate := make(chan struct{})
	relabel := make(chan struct{})
	labeled := make(chan struct{})
	res := r.run(context.Background(), func(ctx context.Context, p *Progress) error {
		// The function runs in its own goroutine. The test lets it change the
		// label only after the first frame, and waits until it has, so the new
		// label can show only on the next frame.
		select {
		case <-relabel:
		case <-ctx.Done():
			return ctx.Err()
		}
		p.Label("Waiting for the state running")
		close(labeled)
		return release(gate)(ctx, p)
	})
	r.fire(waitDelay)
	r.waitFor("my-instance")
	close(relabel)
	<-labeled
	r.fire(spinnerInterval)
	r.waitFor("Waiting for the state running")
	close(gate)
	if err := <-res; err != nil {
		t.Error(err)
	}
}

func TestWaitPrintsLiveStepsAboveTheSpinnerAndTheSummaryAfterTheStop(t *testing.T) {
	t.Parallel()
	r := newWaitRig(t, true)
	gate := make(chan struct{})
	res := r.run(context.Background(), func(ctx context.Context, p *Progress) error {
		p.Step(Row{Result: ResultOK, Name: "check", Detail: "running"}) // the spinner has not shown yet
		p.Summary("12 files, 3.4 MB")
		return release(gate)(ctx, p)
	})
	r.fire(waitDelay)
	r.waitFor("check")
	if got := stripCodes(r.out()); !strings.Contains(got, "ok  check") {
		t.Errorf("the step line is missing: %q", got)
	}
	close(gate)
	if err := <-res; err != nil {
		t.Error(err)
	}
	got := stripCodes(r.out())
	if !strings.HasSuffix(got, "✔ Find my-instance 0.0ms\n12 files, 3.4 MB\n") {
		t.Errorf("output ends with %q, want the done line and the summary", got)
	}
}

func TestWaitPrintsNoColorCodesWithoutColor(t *testing.T) {
	t.Parallel()
	r := newWaitRig(t, false)
	gate := make(chan struct{})
	res := r.run(context.Background(), release(gate))
	r.fire(waitDelay)
	r.waitFor("my-instance")
	r.advance(2 * time.Second)
	close(gate)
	if err := <-res; err != nil {
		t.Error(err)
	}
	got := r.out()
	for _, color := range []string{ansiCyan, ansiGreen, ansiGray, ansiRed, ansiYellow} {
		if strings.Contains(got, color) {
			t.Errorf("the output holds the color %q: %q", color, got)
		}
	}
	if !strings.Contains(got, "`my-instance`") || !strings.HasSuffix(got, "✔ Find `my-instance` 2.00s\n") {
		t.Errorf("plain output = %q", got)
	}
}
