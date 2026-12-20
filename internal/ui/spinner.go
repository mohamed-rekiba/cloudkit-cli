package ui

import (
	"bytes"
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// The frames are braille marks that turn.
var spinnerFrames = []string{"⠂", "⠒", "⠐", "⠰", "⠠", "⠤", "⠄", "⠆"}

// The frame time of the spinner, the delay before a Wait shows anything, and
// the codes that hide and show the cursor. A quick call must show no flash of
// a spinner, so waitDelay is 200 ms. The cursor hides while the spinner turns,
// so it does not blink on the label.
const (
	spinnerInterval = 100 * time.Millisecond
	waitDelay       = 200 * time.Millisecond

	hideCursor = "\x1b[?25l"
	showCursor = "\x1b[?25h"
)

// spinner draws a label and a turning mark on stderr. It is the one engine of
// Wait. It is our own code because the spinners of bubbles and huh run a full
// bubbletea program that owns the terminal.
type spinner struct {
	u     *UI
	clock Clock
	rail  bool // the spinner and its lines are on the rail

	mu      sync.Mutex // guards the fields below and the writes to u.Err
	text    string
	frame   int
	shown   bool  // the first frame is out
	stopped bool  // the line is erased
	pending []Row // steps that came before the first frame
}

// run draws until quit closes or ctx ends. With a delay, it draws nothing
// before the delay passes. On the way out it erases its line and shows the
// cursor, if it drew anything.
func (s *spinner) run(ctx context.Context, quit <-chan struct{}, delay time.Duration) {
	if delay > 0 {
		wait, stop := s.clock.tick(delay)
		select {
		case <-wait:
			stop()
		case <-quit:
			stop()
			s.end()
			return
		case <-ctx.Done():
			stop()
			s.end()
			return
		}
	}
	s.mu.Lock()
	s.shown = true
	s.write(hideCursor)
	for _, st := range s.pending {
		s.writeStep(st)
	}
	s.pending = nil
	s.drawLocked()
	s.mu.Unlock()

	ticks, stopTicks := s.clock.tick(spinnerInterval)
	defer stopTicks()
	for {
		select {
		case <-ticks:
			s.mu.Lock()
			s.frame++
			s.drawLocked()
			s.mu.Unlock()
		case <-quit:
			s.end()
			return
		case <-ctx.Done():
			s.end()
			return
		}
	}
}

// end erases the line and shows the cursor again. It writes nothing when the
// spinner never showed, so a quick call leaves the screen as it was.
func (s *spinner) end() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped = true
	if s.shown {
		// \r returns to the start of the line, and \x1b[K erases it.
		s.write(showCursor + "\r\x1b[K")
	}
}

// write sends text to stderr. The caller holds mu.
func (s *spinner) write(text string) { _, _ = fmt.Fprint(s.u.Err, text) }

// drawLocked draws the frame and the label, cut to the terminal width so a
// long label cannot wrap and leave a line behind. The caller holds mu.
func (s *spinner) drawLocked() {
	frame := s.u.spin(spinnerFrames[s.frame%len(spinnerFrames)])
	if s.rail {
		line := s.u.rail("│") + " " + frame + " " + s.u.name(s.text)
		s.write("\r\x1b[K" + ansi.Truncate(line, s.u.Columns()-1, "…"))
		return
	}
	s.write(fmt.Sprintf("\r\x1b[K%s %s", frame, s.u.name(s.text)))
}

// Write puts text above the spinner line, and draws the spinner again below
// it. A tool that writes through the spinner then never tears the line. Before
// the spinner shows, it writes the text as it is.
func (s *spinner) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.shown && !s.stopped {
		s.write("\r\x1b[K" + string(p))
		s.drawLocked()
	} else {
		s.write(string(p))
	}
	return len(p), nil
}

// writeStep writes a step line in place of the spinner line. The caller
// holds mu, and draws the spinner again below the step.
func (s *spinner) writeStep(st Row) {
	var b bytes.Buffer
	_ = s.u.Rows(&b, []Row{{Result: st.Result, Name: st.Name, Detail: st.Detail, Hint: st.Hint, Block: st.Block}})
	s.write("\r\x1b[K" + b.String())
}

// setText changes the label that the next frame draws.
func (s *spinner) setText(text string) {
	s.mu.Lock()
	s.text = text
	s.mu.Unlock()
}

// addStep shows a step line now, or keeps it for the first frame. A step
// that comes after the spinner stopped is dropped.
func (s *spinner) addStep(st Row) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.stopped:
	case !s.shown:
		s.pending = append(s.pending, st)
	default:
		s.writeStep(st)
		s.drawLocked()
	}
}

// spin colors one frame of the spinner.
func (u *UI) spin(frame string) string {
	return u.Paint(ToneNote, frame)
}

// Progress is the handle that a Wait gives to its function. Each method is
// safe on a nil value, which is what the function gets when nothing shows, so
// the function needs no check.
type Progress struct {
	s       *spinner
	summary string
	result  string
	held    *Held
}

// Label changes the text beside the spinner, for a stage or a state.
func (p *Progress) Label(text string) {
	if p == nil {
		return
	}
	p.s.setText(text)
}

// Step writes one live step line above the spinner. A step that comes before
// the spinner shows waits for it, and a step of a call that ends before the
// delay is dropped.
func (p *Progress) Step(step Row) {
	if p == nil {
		return
	}
	p.s.addStep(step)
}

// Summary sets one line that Wait writes after the done line of a call that
// succeeds, such as the totals of a sync. Without a terminal it is dropped.
func (p *Progress) Summary(line string) {
	if p == nil {
		return
	}
	p.s.mu.Lock()
	p.summary = line
	p.s.mu.Unlock()
}

// Result sets the text of the done line when it differs from the label. The
// label is in the present tense, and the done line is in the past tense.
func (p *Progress) Result(text string) {
	if p == nil {
		return
	}
	p.s.mu.Lock()
	p.result = text
	p.s.mu.Unlock()
}

// Output returns the writer for the output of a system tool that runs inside
// the call, such as gcloud, aws, or rsync. The text is held, so a failure can
// put its first lines in the error: see Held.FirstLines. With verbose, each
// line also hangs on the rail above the spinner. All calls return the same
// value. A nil Progress returns a writer that holds the text and shows
// nothing.
func (p *Progress) Output(verbose bool) *Held {
	if p == nil {
		return &Held{}
	}
	p.s.mu.Lock()
	defer p.s.mu.Unlock()
	if p.held == nil {
		p.held = &Held{}
		if verbose {
			p.held.live = p.s.u.Hang(p.s)
		}
	}
	return p.held
}

// Wait runs fn and shows progress on stderr while it runs. The spinner and the
// label show only after 200 ms, so a quick call shows nothing. On success, a
// call that showed leaves "✔ label 1.25s". On failure it leaves no line, so
// the error stands alone. The spinner stops when ctx ends. Wait shows nothing
// unless Progress is true or a rail is open, and never with -o json: fn then
// gets a nil *Progress. On an open rail, the done line shows even when the
// spinner did not.
//
// Do not run a tool that owns the terminal, such as ssh, inside Wait: the
// spinner and the tool would both draw on the terminal.
func (u *UI) Wait(ctx context.Context, label string, fn func(ctx context.Context, p *Progress) error) error {
	rail := u.RailOpen() && u.styled()
	if !rail && (!u.Progress || u.JSON) {
		return fn(ctx, nil)
	}
	s := &spinner{u: u, clock: u.Clock, text: label, rail: rail}
	p := &Progress{s: s}
	quit := make(chan struct{})
	done := make(chan struct{})
	start := u.Clock.Time()
	go func() {
		defer close(done)
		if u.Progress {
			s.run(ctx, quit, waitDelay)
		}
	}()
	err := fn(ctx, p)
	close(quit)
	<-done
	if p.held != nil {
		p.held.flush()
	}
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	text := label
	if p.result != "" {
		text = p.result
	}
	took := u.Clock.Time().Sub(start)
	switch {
	case rail:
		_ = u.Done(text, took)
		if p.summary != "" {
			_ = u.Line(MarkNone, p.summary)
		}
		return nil
	case s.shown:
		s.write(u.Paint(ToneOK, "✔") + " " + u.name(text) + " " + u.Paint(ToneDim, formatTook(took)) + "\n")
	}
	if p.summary != "" {
		s.write(p.summary + "\n")
	}
	return nil
}
