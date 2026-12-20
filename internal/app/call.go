package app

import (
	"context"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// Call runs fn under the --timeout limit. A deadline error gets the hint from
// TimedOut. On any error Call returns the zero value, so a caller cannot use a
// half result. A call that spans several steps under one limit, or has no
// limit on purpose (--wait), uses Short and TimedOut itself. Call is a
// function and not a method, because a Go method cannot have a type
// parameter.
func Call[T any](ctx context.Context, f *Factory, fn func(ctx context.Context) (T, error)) (T, error) {
	ctx, cancel := f.Short(ctx)
	defer cancel()
	v, err := fn(ctx)
	if err != nil {
		var zero T
		return zero, f.TimedOut(err)
	}
	return v, nil
}

// CallErr does the work of Call for an fn with no result.
func CallErr(ctx context.Context, f *Factory, fn func(ctx context.Context) error) error {
	ctx, cancel := f.Short(ctx)
	defer cancel()
	return f.TimedOut(fn(ctx))
}

// WaitCall runs Call inside ui.Wait, so label shows while fn runs. fn gets the
// progress line and may set the text for the done state. The line is nil when
// no progress shows, so fn must check for nil. On an error the result is the
// zero value.
func WaitCall[T any](ctx context.Context, f *Factory, u *ui.UI, label string, fn func(ctx context.Context, p *ui.Progress) (T, error)) (T, error) {
	return Call(ctx, f, func(ctx context.Context) (T, error) {
		var v T
		err := u.Wait(ctx, label, func(ctx context.Context, p *ui.Progress) error {
			var err error
			v, err = fn(ctx, p)
			return err
		})
		return v, err
	})
}

// WaitCallErr does the work of WaitCall for an fn with no result.
func WaitCallErr(ctx context.Context, f *Factory, u *ui.UI, label string, fn func(ctx context.Context, p *ui.Progress) error) error {
	return CallErr(ctx, f, func(ctx context.Context) error { return u.Wait(ctx, label, fn) })
}
