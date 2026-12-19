package ui

import (
	"bytes"
	"io"
	"strings"
	"sync"

	"github.com/charmbracelet/x/ansi"
)

// HangWriter puts the output of a system tool on the rail, dim, one line at
// a time. Each line has the gutter of a line with no mark: "│   text". A line
// that is too long wraps on words. The writer drops the color codes of the
// tool, because they would fight the dim look. It keeps the last part of a
// line that the tool redraws with a carriage return, so a progress line shows
// once. Close writes the last line when the tool did not end it with a line
// break.
//
// Without a rail, the writer passes the bytes to w as they are. It is safe for
// two goroutines, such as the stdout and the stderr of one tool.
type HangWriter struct {
	u *UI
	w io.Writer

	mu   sync.Mutex
	part bytes.Buffer
}

// Hang returns a writer for the output of a system tool. w is where the lines
// go. For the rail, that is stderr.
func (u *UI) Hang(w io.Writer) *HangWriter { return &HangWriter{u: u, w: w} }

// Write takes the bytes of the tool and writes each whole line. A part of a
// line waits for its line break.
func (h *HangWriter) Write(p []byte) (int, error) {
	if !h.u.RailOpen() || !h.u.styled() {
		return h.w.Write(p)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.part.Write(p)
	var out strings.Builder
	for {
		i := bytes.IndexByte(h.part.Bytes(), '\n')
		if i < 0 {
			break
		}
		line := string(h.part.Next(i + 1))
		out.WriteString(h.format(strings.TrimSuffix(line, "\n")))
	}
	if out.Len() == 0 {
		return len(p), nil
	}
	if _, err := io.WriteString(h.w, out.String()); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Close writes the last line, which has no line break yet.
func (h *HangWriter) Close() error {
	if !h.u.RailOpen() || !h.u.styled() {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.part.Len() == 0 {
		return nil
	}
	text := h.format(h.part.String())
	h.part.Reset()
	_, err := io.WriteString(h.w, text)
	return err
}

// format returns one line of the tool as lines on the rail. An empty line
// keeps the rail line, so the gap stays.
func (h *HangWriter) format(line string) string {
	line = strings.TrimRight(line, "\r")
	if i := strings.LastIndexByte(line, '\r'); i >= 0 {
		line = line[i+1:]
	}
	line = strings.TrimRight(ansi.Strip(line), " \t")
	if line == "" {
		return h.u.rail("│") + "\n"
	}
	var b strings.Builder
	for _, l := range h.u.wrap(line, h.u.bodyWidth()) {
		b.WriteString(h.u.hangLead() + h.u.Paint(ToneDim, l) + "\n")
	}
	return b.String()
}

// Held is the output of a system tool that runs inside a Wait. The text is
// kept, so a failure can put its first lines in the error. With verbose, the
// lines also hang on the rail above the spinner as they come.
type Held struct {
	mu  sync.Mutex
	buf bytes.Buffer
	// live is nil when the output is only held.
	live *HangWriter // nil when the output is only held
}

// Write keeps the bytes, and shows them when the output is live.
func (h *Held) Write(p []byte) (int, error) {
	h.mu.Lock()
	h.buf.Write(p)
	live := h.live
	h.mu.Unlock()
	if live != nil {
		return live.Write(p)
	}
	return len(p), nil
}

// String returns all the text that the tool wrote.
func (h *Held) String() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.buf.String()
}

// FirstLines returns the first n lines of the text, with no line break at the
// end. Use it for the detail of an error: the cause of a tool usually comes
// first.
func (h *Held) FirstLines(n int) string {
	lines := strings.Split(strings.TrimRight(h.String(), "\n"), "\n")
	return strings.Join(lines[:min(n, len(lines))], "\n")
}

// flush shows the last part line of a live output.
func (h *Held) flush() {
	h.mu.Lock()
	live := h.live
	h.mu.Unlock()
	if live != nil {
		_ = live.Close()
	}
}
