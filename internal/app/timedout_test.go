package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

func TestTimedOutAddsItsTextOnce(t *testing.T) {
	t.Parallel()
	f := New(Deps{Runner: &run.Fake{}})
	f.G.Timeout = 30 * time.Second

	// A lookup wraps the error, and the call around it wraps it again.
	inner := f.TimedOut(fmt.Errorf("describe DB instance my-db: %w", context.DeadlineExceeded))
	got := f.TimedOut(inner)

	if n := strings.Count(got.Error(), "timed out after"); n != 1 {
		t.Errorf("error = %q, want the text once, got it %d times", got, n)
	}
	if !errors.Is(got, context.DeadlineExceeded) {
		t.Errorf("error = %v, want it to keep context.DeadlineExceeded", got)
	}
}
