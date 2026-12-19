package ui

// Streams says what each standard stream can show. Each stream gets its own
// color, because stdout can go to a pipe while stderr is still the terminal.
type Streams struct {
	// Terminal is true when stdin and stderr are a terminal, so a person can
	// answer a prompt.
	Terminal bool
	// Progress is true when stderr can redraw a line, so a spinner can show.
	Progress bool
	// Color is true when stdout can show color.
	Color bool
	// ErrColor is true when stderr can show color.
	ErrColor bool
}

// DetectStreams returns what each stream can show, from whether each one is a
// terminal and from the environment. NO_COLOR (any non-empty value) turns color off.
// TERM=dumb turns off color and progress, because a dumb terminal cannot
// redraw a line.
func DetectStreams(getenv func(string) string, stdin, stdout, stderr bool) Streams {
	dumb := getenv("TERM") == "dumb"
	color := getenv("NO_COLOR") == "" && !dumb
	return Streams{
		Terminal: stdin && stderr,
		Progress: stderr && !dumb,
		Color:    stdout && color,
		ErrColor: stderr && color,
	}
}
