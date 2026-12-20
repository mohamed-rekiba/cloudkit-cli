package sshrun

import (
	"context"
	"math/rand/v2"
	"time"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// The rules of the reconnect loop. The wait doubles from firstWait to maxWait.
// A try that ran for resetAfter was a good link that dropped, so it resets
// the wait and the count. maxFails failed tries in a row end the loop, so a
// wrong key does not loop for ever. watchWait is the pause between two
// passes of a watch.
const (
	firstWait  = 5 * time.Second
	maxWait    = 30 * time.Second
	resetAfter = 60 * time.Second
	maxFails   = 5
	watchWait  = 5 * time.Second
)

// Outcome tells the loop what to do after a try.
type Outcome int

// The outcomes of a try. A Classify function picks one from an exit code.
const (
	Done  Outcome = iota // the try worked
	Retry                // the link failed: try again
	Stop                 // a new try cannot fix it: stop with the error of the try
)

// SSHOutcome classifies an ssh exit code. ssh exits 0 only when it closes
// cleanly, and it uses 255 when the link drops or a forward fails. The code
// of a remote command passes through too, so any other code is also a Retry.
// The tunnel has no command to run, so a code is always a link fault.
func SSHOutcome(code int) Outcome {
	if code == 0 {
		return Done
	}
	return Retry
}

// RsyncOutcome classifies an rsync exit code. 24 means a source file
// vanished during the run, which is normal for a folder that changes. The
// Retry codes are the ones for a broken link or a timeout (10 socket, 12
// data stream, 30 and 35 timeout, 255 from ssh). Any other code, such as a
// bad option or a missing source, a new try cannot fix.
func RsyncOutcome(code int) Outcome {
	switch code {
	case 0, 24:
		return Done
	case 10, 12, 30, 35, 255:
		return Retry
	default:
		return Stop
	}
}

// Job is one thing the loop runs: a tunnel or a sync.
type Job struct {
	Name     string // "Tunnel", for "Tunnel dropped"
	Tool     string // "ssh", for "ssh exit 255"
	Try      func(ctx context.Context) error
	Before   func(ctx context.Context) // optional. It runs before each try.
	Classify func(code int) Outcome
	// Fatal is optional. After a failed try, a non-nil result stops the
	// loop at once with that error, whatever Classify says. Use it for a
	// fault that a new try cannot fix, such as a port that another session
	// holds.
	Fatal func() error
	// Watch runs the job again after each clean pass, until the context
	// ends.
	Watch bool
	// Status is optional. With a live line, a drop shows as a failure on
	// that line, and the wait shows a countdown. Without one, the drop is a
	// warning.
	Status *ui.Status
}

// Loop runs a job again after a failed try, with a growing wait. The hooks
// let a test run it with no real time and no random value.
type Loop struct {
	UI     *ui.UI
	Sleep  func(ctx context.Context, d time.Duration) error // nil: a real sleep
	Now    func() time.Time                                 // nil: time.Now
	Jitter func() float64                                   // returns a value in [0, 1). nil: random
}

// Run runs the job until it is done, it stops, it fails maxFails times in a
// row, or ctx ends. A cancelled ctx returns its own error and never a try
// error, so a Ctrl+C is not a failure.
func (l *Loop) Run(ctx context.Context, j Job) error {
	wait, fails, tries := firstWait, 0, 0
	for {
		if j.Before != nil {
			j.Before(ctx)
		}
		started := l.now()
		tries++
		err := j.Try(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		code := run.ExitCode(err)
		if err != nil && j.Fatal != nil {
			if fatal := j.Fatal(); fatal != nil {
				return fatal
			}
		}

		switch j.Classify(code) {
		case Done:
			if !j.Watch {
				return nil
			}
			wait, fails = firstWait, 0
			if err := l.sleep(ctx, watchWait); err != nil {
				return err
			}
			continue
		case Stop:
			return err
		}

		if l.now().Sub(started) >= resetAfter {
			wait, fails = firstWait, 0
		}
		fails++
		if fails >= maxFails {
			l.report(j, "Giving up after %d failed tries (%s exit %d). Check the instance, its agent, and your key.", maxFails, j.Tool, code)
			return err
		}
		// Jitter shortens the wait by up to a fifth. Two clients that
		// dropped together then do not try again together. It never
		// lengthens the wait, so maxWait stays a true limit.
		d := wait - time.Duration(float64(wait)*0.2*l.jitter())
		l.report(j, "%s dropped (%s exit %d). Reconnecting in %s...", j.Name, j.Tool, code, d.Round(time.Second))
		if j.Status != nil {
			j.Status.Waiting(d, tries+1)
		}
		if err := l.sleep(ctx, d); err != nil {
			return err
		}
		wait = min(wait*2, maxWait)
	}
}

// report writes a failure line through the live status line when the job has
// one, and as a warning if not.
func (l *Loop) report(j Job, format string, args ...any) {
	if j.Status != nil {
		j.Status.Fail(format, args...)
		return
	}
	l.UI.Warn(format, args...)
}

// now, jitter, and sleep use the hook when it is set and the real thing if
// not.
func (l *Loop) now() time.Time {
	if l.Now == nil {
		return time.Now()
	}
	return l.Now()
}

func (l *Loop) jitter() float64 {
	if l.Jitter == nil {
		return rand.Float64() //nolint:gosec // G404: jitter for a wait needs no secure random
	}
	return l.Jitter()
}

func (l *Loop) sleep(ctx context.Context, d time.Duration) error {
	if l.Sleep != nil {
		return l.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
