package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

const timeoutHint = "Pass a longer --timeout"

func TestCall(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	cases := []struct {
		name     string
		fn       func(ctx context.Context) (string, error)
		want     string
		wantErr  error
		wantHint bool
	}{
		{"value passes through", func(context.Context) (string, error) { return "ok", nil }, "ok", nil, false},
		{"other error has no hint", func(context.Context) (string, error) { return "partial", boom }, "", boom, false},
		{"deadline error gets the hint", func(context.Context) (string, error) { return "partial", context.DeadlineExceeded }, "", context.DeadlineExceeded, true},
		{"wrapped deadline error gets the hint", func(context.Context) (string, error) {
			return "", errors.Join(boom, context.DeadlineExceeded)
		}, "", context.DeadlineExceeded, true},
		{"canceled error has no hint", func(context.Context) (string, error) { return "", context.Canceled }, "", context.Canceled, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := New(Deps{Runner: &run.Fake{}})
			f.G.Timeout = 3 * time.Second

			got, err := Call(context.Background(), f, tc.fn)
			if got != tc.want {
				t.Errorf("value = %q, want %q", got, tc.want)
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want it to wrap %v", err, tc.wantErr)
			}
			if tc.wantErr != nil && strings.Contains(err.Error(), timeoutHint) != tc.wantHint {
				t.Errorf("err = %q, hint present = %v, want %v", err, strings.Contains(err.Error(), timeoutHint), tc.wantHint)
			}
			if tc.wantHint && !strings.Contains(err.Error(), "3s") {
				t.Errorf("err = %q, want the value of --timeout", err)
			}
		})
	}
}

func TestCallGivesTheFunctionAShortContext(t *testing.T) {
	t.Parallel()
	f := New(Deps{Runner: &run.Fake{}})
	f.G.Timeout = 2 * time.Second
	parent, stop := context.WithCancel(context.Background())
	var inner context.Context

	before := time.Now()
	_, err := Call(parent, f, func(ctx context.Context) (int, error) {
		inner = ctx
		return 1, nil
	})
	after := time.Now()
	if err != nil {
		t.Fatal(err)
	}
	dl, ok := inner.Deadline()
	if !ok {
		t.Fatal("the context has no deadline")
	}
	// Call sets the deadline after the clock reads before, and before it reads
	// after. So the deadline is within [before+timeout, after+timeout]. A
	// check against before+timeout alone would fail, because time passes.
	if dl.Before(before.Add(f.G.Timeout)) || dl.After(after.Add(f.G.Timeout)) {
		t.Errorf("deadline is %v after the start, want it within --timeout (%v) of the call", dl.Sub(before), f.G.Timeout)
	}
	if inner.Err() == nil {
		t.Error("the context stays open after Call returns: cancel was not called")
	}
	stop()
}

func TestCallStopsWhenTheParentStops(t *testing.T) {
	t.Parallel()
	f := New(Deps{Runner: &run.Fake{}})
	f.G.Timeout = time.Minute
	parent, stop := context.WithCancel(context.Background())
	stop()

	_, err := Call(parent, f, func(ctx context.Context) (int, error) { return 0, ctx.Err() })
	if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), timeoutHint) {
		t.Errorf("err = %v, want a plain cancel with no hint", err)
	}
}

func TestCallTimesOutOnItsOwn(t *testing.T) {
	t.Parallel()
	f := New(Deps{Runner: &run.Fake{}})
	f.G.Timeout = time.Millisecond

	_, err := Call(context.Background(), f, func(ctx context.Context) (int, error) {
		<-ctx.Done()
		return 0, ctx.Err()
	})
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), timeoutHint) {
		t.Errorf("err = %v, want a deadline error with the hint", err)
	}
}

func TestCallErr(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	cases := []struct {
		name     string
		err      error
		wantHint bool
	}{
		{"no error", nil, false},
		{"other error", boom, false},
		{"deadline error", context.DeadlineExceeded, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := New(Deps{Runner: &run.Fake{}})
			f.G.Timeout = 3 * time.Second
			var hasDeadline bool

			err := CallErr(context.Background(), f, func(ctx context.Context) error {
				_, hasDeadline = ctx.Deadline()
				return tc.err
			})
			if !hasDeadline {
				t.Error("the context has no deadline")
			}
			if !errors.Is(err, tc.err) {
				t.Fatalf("err = %v, want %v", err, tc.err)
			}
			if err != nil && strings.Contains(err.Error(), timeoutHint) != tc.wantHint {
				t.Errorf("err = %q, want hint = %v", err, tc.wantHint)
			}
		})
	}
}
