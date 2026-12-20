package ui

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// newRailWaitRig builds a wait rig with a rail open on stderr.
func newRailWaitRig(t *testing.T) *waitRig {
	t.Helper()
	r := newWaitRig(t, true)
	r.u.ErrColor = true
	r.u.Width = func() int { return 100 }
	if err := r.u.Begin("aws", "ec2 stop", ""); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRailWaitDrawsTheSpinnerOnTheRailAndLeavesTheDoneLine(t *testing.T) {
	t.Parallel()
	r := newRailWaitRig(t)
	gate := make(chan struct{})
	res := r.run(context.Background(), release(gate))
	r.fire(waitDelay)
	r.waitFor("⠂")
	if got := stripCodes(r.out()); !strings.Contains(got, "\r\x1b[K│ ⠂ Find my-instance") && !strings.Contains(got, "│ ⠂ Find my-instance") {
		t.Errorf("the spinner is not on the rail: %q", got)
	}
	r.advance(1250 * time.Millisecond)
	close(gate)
	if err := <-res; err != nil {
		t.Fatal(err)
	}
	if got := stripCodes(r.out()); !strings.HasSuffix(got, "│ ✔ Find my-instance 1.25s\n") {
		t.Errorf("output ends with %q, want the done line on the rail", got)
	}
}

func TestRailWaitLeavesADoneLineEvenForAQuickCall(t *testing.T) {
	t.Parallel()
	r := newRailWaitRig(t)
	if err := r.u.Wait(context.Background(), "Find `my-instance`", func(context.Context, *Progress) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if got := stripCodes(r.out()); !strings.HasSuffix(got, "│ ✔ Find my-instance 0.0ms\n") {
		t.Errorf("output = %q, want the done line of a quick call", got)
	}
}

func TestRailWaitLeavesNoLineOnFailure(t *testing.T) {
	t.Parallel()
	r := newRailWaitRig(t)
	before := r.out()
	want := errors.New("boom")
	err := r.u.Wait(context.Background(), "Find `my-instance`", func(context.Context, *Progress) error { return want })
	if !errors.Is(err, want) {
		t.Errorf("err = %v", err)
	}
	if r.out() != before {
		t.Errorf("a failed call left %q", strings.TrimPrefix(r.out(), before))
	}
}

func TestProgressResultSetsTheDoneLine(t *testing.T) {
	t.Parallel()
	wantRailAfterWait(t, "Finding `my-instance`", func(p *Progress) { p.Result("Found `my-instance`  i-0123456789abcdef0 · us-east-1") },
		"│ ✔ Found my-instance  i-0123456789abcdef0 · us-east-1 0.0ms\n")
}

func TestProgressResultIsSafeOnANilValue(t *testing.T) {
	t.Parallel()
	var p *Progress
	p.Result("text")
}

func TestWaitWithNoRailLeavesNothingForAQuickCallAndKeepsItsForm(t *testing.T) {
	t.Parallel()
	r := newWaitRig(t, true)
	err := r.u.Wait(context.Background(), "Find `my-instance`", func(_ context.Context, p *Progress) error {
		p.Result("Found")
		return nil
	})
	if err != nil || r.out() != "" {
		t.Errorf("err = %v, output = %q, want nothing", err, r.out())
	}
}

func TestWaitSummaryHangsOffTheRail(t *testing.T) {
	t.Parallel()
	wantRailAfterWait(t, "Sync", func(p *Progress) { p.Summary("12 files, 3.4 MB") }, "│ ✔ Sync 0.0ms\n│   12 files, 3.4 MB\n")
}

func TestHeldOutputOfAToolStaysBehindTheSpinnerAndIsAvailableToTheError(t *testing.T) {
	t.Parallel()
	r := newRailWaitRig(t)
	var held *Held
	err := r.u.Wait(context.Background(), "Stop", func(_ context.Context, p *Progress) error {
		held = p.Output(false)
		_, _ = held.Write([]byte("line one\nline two\nline three\n"))
		return errors.New("gcloud exited with code 1")
	})
	if err == nil {
		t.Fatal("no error")
	}
	if strings.Contains(r.out(), "line one") {
		t.Errorf("the held output reached the screen: %q", r.out())
	}
	if got := held.FirstLines(2); got != "line one\nline two" {
		t.Errorf("FirstLines(2) = %q", got)
	}
	if got := held.String(); got != "line one\nline two\nline three\n" {
		t.Errorf("String() = %q", got)
	}
}

func TestHeldOutputOnANilProgressIsStillHeld(t *testing.T) {
	t.Parallel()
	var p *Progress
	h := p.Output(true)
	_, _ = h.Write([]byte("a\nb\n"))
	if h.String() != "a\nb\n" {
		t.Errorf("held = %q", h.String())
	}
}

func TestVerboseOutputOfAToolHangsOnTheRailAboveTheSpinner(t *testing.T) {
	t.Parallel()
	r := newRailWaitRig(t)
	gate := make(chan struct{})
	res := r.run(context.Background(), func(ctx context.Context, p *Progress) error {
		out := p.Output(true)
		_, _ = out.Write([]byte("Opening the browser\npartial"))
		return release(gate)(ctx, p)
	})
	r.fire(waitDelay)
	r.waitFor("Opening the browser")
	close(gate)
	if err := <-res; err != nil {
		t.Fatal(err)
	}
	got := stripCodes(r.out())
	if !strings.Contains(got, "│   Opening the browser\n") || !strings.Contains(got, "│   partial\n") {
		t.Errorf("the tool output is not on the rail: %q", got)
	}
	if !strings.Contains(r.out(), ansiGray+"Opening the browser") {
		t.Errorf("the tool output is not dim: %q", r.out())
	}
}

func TestHangPutsEachLineOfAToolOnTheRailInDim(t *testing.T) {
	t.Parallel()
	u, errOut := openRailUI(100)
	if err := u.Begin("aws", "login", "my-profile"); err != nil {
		t.Fatal(err)
	}
	errOut.Reset()
	h := u.Hang(u.Err)
	_, _ = h.Write([]byte("Open the link\n\x1b[1mand enter\x1b[0m the code\r\nprogress 10%\rprogress 100%\n\npart"))
	_, _ = h.Write([]byte("ial\n"))
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	want := "│   Open the link\n│   and enter the code\n│   progress 100%\n│\n│   partial\n"
	if got := stripCodes(errOut.String()); got != want {
		t.Errorf("hang =\n%q\nwant\n%q", got, want)
	}
	if !strings.Contains(errOut.String(), ansiGray+"Open the link") {
		t.Errorf("the text is not dim: %q", errOut.String())
	}
}

func TestHangPassesTextThroughWithoutARail(t *testing.T) {
	t.Parallel()
	u, _ := plainRailUI()
	var b bytes.Buffer
	h := u.Hang(&b)
	_, _ = h.Write([]byte("a\r\nb"))
	_ = h.Close()
	if b.String() != "a\r\nb" {
		t.Errorf("plain hang = %q", b.String())
	}
}

func TestRailWaitAndHangFitTheTerminalAt60And100And120(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a long label of words ", 8)
	for _, cols := range []int{60, 100, 120} {
		t.Run(strconv.Itoa(cols), func(t *testing.T) {
			t.Parallel()
			r := newRailWaitRig(t)
			r.u.Width = func() int { return cols }
			gate := make(chan struct{})
			res := make(chan error, 1)
			go func() {
				res <- r.u.Wait(context.Background(), long, func(ctx context.Context, p *Progress) error {
					_, _ = p.Output(true).Write([]byte(long + long + "\n"))
					return release(gate)(ctx, p)
				})
			}()
			r.fire(waitDelay)
			r.waitFor("a long label")
			close(gate)
			if err := <-res; err != nil {
				t.Fatal(err)
			}
			text := strings.ReplaceAll(stripCodes(r.out()), "\x1b[?25l", "")
			for i, l := range strings.Split(text, "\n") {
				for _, seg := range strings.Split(l, "\r") {
					if w := ansi.StringWidth(seg); w > cols-1 {
						t.Errorf("segment %d is %d columns, want at most %d: %q", i, w, cols-1, seg)
					}
				}
			}
		})
	}
}

// wantRailAfterWait runs a Wait whose function calls set, and checks that
// the output ends with want.
func wantRailAfterWait(t *testing.T, title string, set func(*Progress), want string) {
	t.Helper()
	r := newRailWaitRig(t)
	err := r.u.Wait(context.Background(), title, func(_ context.Context, p *Progress) error {
		set(p)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := stripCodes(r.out()); !strings.HasSuffix(got, want) {
		t.Errorf("output = %q, want it to end with %q", got, want)
	}
}
