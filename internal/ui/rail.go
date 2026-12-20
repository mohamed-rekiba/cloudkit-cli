package ui

import (
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// This file draws the rail. A command that runs in steps opens it with Begin,
// hangs each step off a gray rail with Line, and closes it with End. The
// gutter has 4 columns: the rail, a space, the mark, and a space. The huh
// prompts draw the rail as a left border with one space of padding, so the
// marks of a prompt and of a step line up. Without color, and with -o json,
// each call writes a plain line with no rail, no box, and no escape code. A
// call that only draws a frame writes nothing.

// gutterWidth is the width of the rail, a space, the mark, and a space.
const gutterWidth = 4

// Mark is the kind of a line on the rail. Each mark has a glyph and a color,
// and a word for the plain form.
type Mark int

// The marks of the rail.
const (
	// The marks of the rail.
	MarkNone Mark = iota // no mark: a line of text on its own
	MarkAsk              // ◆ cyan: a question that waits
	MarkDone             // ✔ green: done
	MarkWarn             // ▲ yellow: a warning
	MarkFail             // ✘ red: a failure
	MarkNote             // ● cyan: a note
	MarkStop             // ■ dim: closed
)

// glyph returns the character and the tone of the mark. An unknown value
// gets the done mark.
func (m Mark) glyph() (string, Tone) {
	switch m {
	case MarkNone:
		return " ", ToneNone
	case MarkAsk:
		return "◆", ToneNote
	case MarkWarn:
		return "▲", ToneWarn
	case MarkFail:
		return "✘", ToneFail
	case MarkNote:
		return "●", ToneNote
	case MarkStop:
		return "■", ToneDim
	}
	return "✔", ToneOK
}

// word is the mark in a plain line, where a glyph has no color to carry its
// meaning.
func (m Mark) word() string {
	switch m {
	case MarkAsk:
		return "ask"
	case MarkWarn:
		return string(ResultWarn)
	case MarkFail:
		return string(ResultFail)
	case MarkNote:
		return "note"
	case MarkStop:
		return "stop"
	}
	return string(ResultOK)
}

// rail returns a part of the rail in gray.
func (u *UI) rail(s string) string { return u.Paint(ToneDim, s) }

// gutter returns the gutter of a line with a mark: "│ ✔ ".
func (u *UI) gutter(m Mark) string {
	glyph, tone := m.glyph()
	return u.rail("│") + " " + u.Paint(tone, glyph) + " "
}

// hangLead returns the gutter of a line with no mark, under a line with one:
// "│   ".
func (u *UI) hangLead() string { return u.rail("│") + strings.Repeat(" ", gutterWidth-1) }

// Begin opens the rail on stderr: "╭ AWS  ec2 stop  my-instance". cloud is the
// name of a cloud for the badge, or empty. right is dim text after the title,
// such as the arguments as typed. While the rail is open, Info, Warn, Wait,
// Ask, Confirm, ChooseRow, and Error draw on it. The rail follows the color of
// stderr (ErrColor). Without it, and with -o json, Begin writes nothing and
// opens nothing, so every call keeps its plain form.
func (u *UI) Begin(cloud, title, right string) error {
	if !u.railStyled() {
		return nil
	}
	u.setRail(true)
	head := u.name(title)
	if cloud != "" {
		head = u.Badge(cloud) + " " + head
	}
	if right != "" {
		head += "  " + u.Paint(ToneDim, right)
	}
	return u.writeErr(ansi.Truncate(u.rail("╭")+" "+head, u.Columns()-1, "…") + "\n")
}

// RailOpen reports whether a rail is open: Begin ran and End has not.
func (u *UI) RailOpen() bool { return u.railS != nil && u.railS.open }

// writeErr writes text to stderr.
func (u *UI) writeErr(text string) error {
	_, err := io.WriteString(u.Err, text)
	return err
}

// Gap writes the empty rail line between two blocks. Without color, it writes
// nothing.
func (u *UI) Gap() error {
	if !u.styled() {
		return nil
	}
	return u.writeErr(u.rail("│") + "\n")
}

// End closes the rail: "╰ ▲ text · next: command", or a bare "╰" when mark,
// text, and next are empty. mark may be MarkNone. The next command shows in
// cyan after a dim label. End always clears the open state of the rail.
// Without color, it writes nothing.
func (u *UI) End(mark Mark, text, next string) error {
	// Draw first and clear after: Paint needs the open rail. The rail follows
	// the color of stderr, as Begin does.
	defer u.setRail(false)
	if !u.railStyled() && (!u.RailOpen() || u.JSON) {
		return nil
	}
	var parts []string
	if mark != MarkNone {
		glyph, tone := mark.glyph()
		parts = append(parts, u.Paint(tone, glyph))
	}
	if text != "" {
		parts = append(parts, u.name(text))
	}
	if next != "" {
		label := u.Paint(ToneDim, "next:") + " " + u.Paint(ToneNote, next)
		if text != "" {
			label = u.Paint(ToneDim, "·") + " " + label
		}
		parts = append(parts, label)
	}
	line := u.rail("╰")
	if len(parts) > 0 {
		line += " " + strings.Join(parts, " ")
	}
	return u.writeErr(ansi.Truncate(line, u.Columns()-1, "…") + "\n")
}

// Line writes one line on the rail with a mark: "│ ✔ text". Text in
// backticks shows in cyan, and the text may carry styles from Paint. A long
// text wraps on words, and never inside a name in backticks. Without color,
// the line is "<word> text" with the mark as a word and nothing wrapped.
func (u *UI) Line(mark Mark, text string) error {
	if !u.styled() {
		if mark == MarkNone {
			return u.writeErr(text + "\n")
		}
		return u.writeErr(mark.word() + " " + text + "\n")
	}
	var b strings.Builder
	for i, l := range u.wrap(text, u.bodyWidth()) {
		lead := u.hangLead()
		if i == 0 {
			lead = u.gutter(mark)
		}
		b.WriteString(lead + l + "\n")
	}
	return u.writeErr(b.String())
}

// Say writes one line of a command that has no rail, such as "▲ No host
// entry". With color on stderr, it has the mark. On an open rail it is Line.
// Otherwise it is the plain text with no mark, as Info writes it.
func (u *UI) Say(mark Mark, text string) error {
	switch {
	case u.RailOpen():
		return u.Line(mark, text)
	case u.railStyled():
		glyph, tone := mark.glyph()
		return u.writeErr(paintTone(tone, glyph) + " " + text + "\n")
	}
	return u.writeErr(text + "\n")
}

// Done writes the line of a finished step with the time it took, such as
// "│ ✔ Found my-instance 1.25s". The time is dim.
func (u *UI) Done(label string, took time.Duration) error {
	return u.Line(MarkDone, label+" "+u.Paint(ToneDim, formatTook(took)))
}

// minBoxWidth is the fewest columns of the closing box. A short title
// still gets a box that looks like one.
const minBoxWidth = 40

// boxEdge is the columns of a box row that are not text: the gutter, and a
// space and the edge on the right.
const boxEdge = gutterWidth + 2

// Result writes the record of a command as the closing box of the rail, and
// the data form of the record for stdout.
//
//	│ ✔ Session ───────────╮
//	│   Account  1111-1111 │
//	├──────────────────────╯
//
// The box has the title with a ✔, then a dim label and a value for each
// field. A field with no label is a row of text. The box is as wide as its
// longest row, at least 40 columns, and at most the width of the terminal
// minus 1 and the gutter. A long value wraps on words, and never inside a
// name in backticks.
//
// With a rail open, the box goes to stderr, and a person in a terminal sees
// the record once: stdout gets t (or the JSON of data) only when stdout is not
// a terminal. With -o json, or with no rail, stdout gets the data form and
// nothing else.
func (u *UI) Result(title string, fields []Field, t Table, data any) error {
	if !u.RailOpen() || !u.styled() {
		return u.Print(t, data)
	}
	if err := u.writeErr(u.box(title, fields)); err != nil {
		return err
	}
	if u.Color {
		return nil
	}
	return u.Print(t, data)
}

// box returns the closing box as text. The label column and the value column
// size from the longest cells, then the width is capped to the terminal.
func (u *UI) box(title string, fields []Field) string {
	labelW, valueW := 0, 0
	for _, f := range fields {
		labelW = max(labelW, ansi.StringWidth(f.Label))
		for _, l := range strings.Split(f.Value, "\n") {
			valueW = max(valueW, ansi.StringWidth(u.name(l)))
		}
	}
	gap := 0
	if labelW > 0 {
		gap = 2
	}
	head := u.name(title)
	most := max(u.Columns()-1-gutterWidth, 20)
	width := max(labelW+gap+valueW+boxEdge, ansi.StringWidth(head)+boxEdge+1, minBoxWidth)
	width = min(width, most)
	inner := width - boxEdge
	head = ansi.Truncate(head, width-boxEdge-1, "…")
	fill := strings.Repeat("─", width-boxEdge-ansi.StringWidth(head))
	edge := u.rail("│")

	var b strings.Builder
	b.WriteString(u.gutter(MarkDone) + head + " " + u.rail(fill+"╮") + "\n")
	for _, f := range fields {
		label := u.Paint(ToneDim, f.Label) + strings.Repeat(" ", labelW-ansi.StringWidth(f.Label)+gap)
		for i, l := range u.wrap(f.Value, max(inner-labelW-gap, 4)) {
			if i > 0 {
				label = strings.Repeat(" ", labelW+gap)
			}
			pad := strings.Repeat(" ", max(inner-labelW-gap-ansi.StringWidth(l), 0))
			b.WriteString(u.hangLead() + label + l + pad + " " + edge + "\n")
		}
	}
	b.WriteString(u.rail("├"+strings.Repeat("─", width-2)+"╯") + "\n")
	return b.String()
}

// bodyWidth is the width of the text after the gutter. A line never reaches
// the last column of the terminal, because some terminals wrap there at once
// and leave a blank line.
func (u *UI) bodyWidth() int { return max(u.Columns()-1-gutterWidth, 10) }

// name returns text with each name in backticks in cyan and the backticks
// gone. Without color, the text stays as it is, backticks included.
func (u *UI) name(text string) string {
	if !u.styled() {
		return text
	}
	return strings.Join(u.words(text), " ")
}

// words splits text on spaces. A name in backticks is a part of one word, even
// when it holds spaces, and it shows in cyan. A backtick with no partner
// stays as it is. A run of spaces is one separator, and the spaces after the
// first lead the next word, so a double space between two parts of a line
// stays.
func (u *UI) words(text string) []string {
	var (
		out []string
		cur strings.Builder
		// lead holds the extra spaces for the next word.
		lead string
	)
	start := func() {
		if cur.Len() == 0 {
			cur.WriteString(lead)
			lead = ""
		}
	}
	for i := 0; i < len(text); i++ {
		switch c := text[i]; c {
		case ' ':
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			} else if len(out) > 0 {
				lead += " "
			}
		case '`':
			end := strings.IndexByte(text[i+1:], '`')
			start()
			if end < 0 {
				cur.WriteByte(c)
				continue
			}
			cur.WriteString(u.Paint(ToneNote, text[i+1:i+1+end]))
			i += end + 1
		default:
			start()
			cur.WriteByte(c)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

// wrap breaks text into lines of at most width columns, on words. A line break
// in text stays, and so do the spaces at the start of a line. A word wider
// than width breaks by columns, as the last resort.
func (u *UI) wrap(text string, width int) []string {
	var lines []string
	for _, para := range strings.Split(text, "\n") {
		body := strings.TrimLeft(para, " ")
		lead := strings.Repeat(" ", min(len(para)-len(body), width/2))
		limit := width - len(lead)
		cur, curW := "", 0
		for _, word := range u.words(body) {
			for _, piece := range strings.Split(ansi.Hardwrap(word, limit, true), "\n") {
				if cur == "" {
					piece = strings.TrimLeft(piece, " ")
				}
				pw := ansi.StringWidth(piece)
				switch {
				case cur == "":
					cur, curW = piece, pw
				case curW+1+pw <= limit:
					cur, curW = cur+" "+piece, curW+1+pw
				default:
					lines = append(lines, lead+cur)
					piece = strings.TrimLeft(piece, " ")
					cur, curW = piece, ansi.StringWidth(piece)
				}
			}
		}
		if cur == "" {
			lead = ""
		}
		lines = append(lines, lead+cur)
	}
	return keepStyles(lines)
}

// formatTook returns the time of a step: "12.3ms" under a second, "1.25s"
// under a minute, and "2m05s" above.
func formatTook(d time.Duration) string {
	switch {
	case d >= time.Minute:
		d = d.Round(time.Second)
		return fmt.Sprintf("%dm%02ds", int(d/time.Minute), int(d%time.Minute/time.Second))
	case d >= time.Second:
		return fmt.Sprintf("%.2fs", d.Seconds())
	}
	return fmt.Sprintf("%.1fms", float64(d)/float64(time.Millisecond))
}

// sgr matches one color or style code.
var sgr = regexp.MustCompile(`\x1b\[([0-9;]*)m`)

// keepStyles makes each line of a wrapped text carry its own styles. A line
// that ends inside a style gets a reset, and the next line starts with the
// style again. Without it, the second part of a styled value loses its color,
// and a style could run over the frame.
func keepStyles(lines []string) []string {
	open := ""
	out := make([]string, len(lines))
	for i, l := range lines {
		start := open
		for _, m := range sgr.FindAllStringSubmatch(l, -1) {
			if m[1] == "" || m[1] == "0" {
				open = ""
			} else {
				open += m[0]
			}
		}
		out[i] = start + l
		if open != "" {
			out[i] += "\x1b[m"
		}
	}
	return out
}
