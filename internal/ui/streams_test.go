package ui

import "testing"

func env(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

func TestStreamsGiveEachStreamItsOwnColor(t *testing.T) {
	t.Parallel()
	// Stdout is a pipe while stderr is still the terminal. Color follows each
	// stream alone.
	got := DetectStreams(env(nil), true, false, true)
	want := Streams{Terminal: true, Progress: true, Color: false, ErrColor: true}
	if got != want {
		t.Fatalf("DetectStreams = %+v, want %+v", got, want)
	}
}

func TestStreamsOnATerminalHaveColorAndProgress(t *testing.T) {
	t.Parallel()
	got := DetectStreams(env(nil), true, true, true)
	want := Streams{Terminal: true, Progress: true, Color: true, ErrColor: true}
	if got != want {
		t.Fatalf("DetectStreams = %+v, want %+v", got, want)
	}
}

func TestStreamsWithNoColorKeepProgressButDropColor(t *testing.T) {
	t.Parallel()
	got := DetectStreams(env(map[string]string{"NO_COLOR": "1"}), true, true, true)
	want := Streams{Terminal: true, Progress: true}
	if got != want {
		t.Fatalf("DetectStreams = %+v, want %+v", got, want)
	}
}

func TestStreamsOnADumbTerminalArePlain(t *testing.T) {
	t.Parallel()
	got := DetectStreams(env(map[string]string{"TERM": "dumb"}), true, true, true)
	// A dumb terminal can still answer a prompt. It cannot redraw a spinner
	// line or show color.
	want := Streams{Terminal: true}
	if got != want {
		t.Fatalf("DetectStreams = %+v, want %+v", got, want)
	}
}

func TestStreamsWithoutATerminalArePlain(t *testing.T) {
	t.Parallel()
	if got := DetectStreams(env(nil), false, false, false); got != (Streams{}) {
		t.Fatalf("DetectStreams = %+v, want all false", got)
	}
}
