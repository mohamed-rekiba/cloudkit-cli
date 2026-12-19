package app

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

func TestWaitCall(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	cases := []struct {
		name     string
		progress bool
		fn       func(ctx context.Context, p *ui.Progress) (string, error)
		want     string
		wantErr  error
		wantHint bool
	}{
		{"value passes through", false, func(context.Context, *ui.Progress) (string, error) { return "ok", nil }, "ok", nil, false},
		{"progress is nil when the line is off", false, func(_ context.Context, p *ui.Progress) (string, error) {
			if p != nil {
				return "", errors.New("want a nil progress")
			}
			return "ok", nil
		}, "ok", nil, false},
		{"progress is set when the line is on", true, func(_ context.Context, p *ui.Progress) (string, error) {
			if p == nil {
				return "", errors.New("want a progress")
			}
			p.Result("done")
			return "ok", nil
		}, "ok", nil, false},
		{"other error has no hint and no value", false, func(context.Context, *ui.Progress) (string, error) { return "partial", boom }, "", boom, false},
		{"deadline error gets the hint", false, func(context.Context, *ui.Progress) (string, error) {
			return "partial", context.DeadlineExceeded
		}, "", context.DeadlineExceeded, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := New(Deps{Runner: &run.Fake{}})
			f.G.Timeout = 3 * time.Second
			u := &ui.UI{Out: io.Discard, Err: io.Discard, Progress: tc.progress}

			got, err := WaitCall(context.Background(), f, u, "Finding the thing", tc.fn)
			if got != tc.want {
				t.Errorf("value = %q, want %q", got, tc.want)
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want it to wrap %v", err, tc.wantErr)
			}
			if tc.wantErr != nil && strings.Contains(err.Error(), timeoutHint) != tc.wantHint {
				t.Errorf("err = %q, want hint = %v", err, tc.wantHint)
			}
		})
	}
}

func TestWaitCallGivesTheFunctionAShortContext(t *testing.T) {
	t.Parallel()
	f := New(Deps{Runner: &run.Fake{}})
	f.G.Timeout = 2 * time.Second
	u := &ui.UI{Out: io.Discard, Err: io.Discard}

	err := WaitCallErr(context.Background(), f, u, "Finding the thing", func(ctx context.Context, _ *ui.Progress) error {
		if _, ok := ctx.Deadline(); !ok {
			return errors.New("want a deadline from --timeout")
		}
		return nil
	})
	if err != nil {
		t.Error(err)
	}
}
