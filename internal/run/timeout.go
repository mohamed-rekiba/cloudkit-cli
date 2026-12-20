package run

import (
	"context"
	"time"
)

// DefaultTimeout is the limit for a short call to a system tool, such as a
// version check, when the caller sets none.
const DefaultTimeout = 30 * time.Second

// WithTimeout is context.WithTimeout with a default. A zero t means
// DefaultTimeout, so a missing setting never gives a context that ends at
// once.
func WithTimeout(ctx context.Context, t time.Duration) (context.Context, context.CancelFunc) {
	if t == 0 {
		t = DefaultTimeout
	}
	return context.WithTimeout(ctx, t)
}
