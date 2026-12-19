package ui

import (
	"bytes"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func widthUI(color bool, cols int) (*UI, *bytes.Buffer) {
	u, out, _ := styledUI(color, false)
	u.Width = func() int { return cols }
	return u, out
}

func TestColumnsDefaultsTo80AndHasAFloor(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name  string
		width func() int
		want  int
	}{
		{"nil", nil, 80},
		{"unknown", func() int { return 0 }, 80},
		{"known", func() int { return 120 }, 120},
		{"tiny", func() int { return 10 }, 30},
	} {
		t.Run(tt.name, func(t *testing.T) {
			u := &UI{Width: tt.width}
			if got := u.Columns(); got != tt.want {
				t.Errorf("Columns() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestBadgePlainAndStyled(t *testing.T) {
	t.Parallel()
	plain, _ := widthUI(false, 80)
	if got := plain.Badge("aws"); got != "AWS" {
		t.Errorf("plain badge = %q, want AWS", got)
	}
	styled, _ := widthUI(true, 80)
	got := styled.Badge("gcp")
	if stripCodes(got) != " GCP " || !strings.Contains(got, "\x1b[") {
		t.Errorf("styled badge = %q, want a colored block around GCP", got)
	}
}

func TestRowsPlainAndStyled(t *testing.T) {
	t.Parallel()
	rows := []Row{
		{Result: ResultOK, Name: "aws", Detail: "2.40.1"},
		{Badge: "gcp", Result: ResultWarn, Name: "not signed in", Detail: "no account", Hint: "gcloud auth login"},
	}
	plain, pout := widthUI(false, 80)
	if err := plain.Rows(plain.Out, rows); err != nil {
		t.Fatal(err)
	}
	got := pout.String()
	if strings.Contains(got, "\x1b[") || !strings.Contains(got, "try: gcloud auth login") || !strings.Contains(got, "warn") {
		t.Errorf("plain rows:\n%s", got)
	}

	styled, sout := openRailUI(80)
	_ = styled.Begin("", "x", "")
	sout.Reset()
	if err := styled.Rows(styled.Err, rows); err != nil {
		t.Fatal(err)
	}
	text := stripCodes(sout.String())
	for _, want := range []string{"✔", "▲", "GCP", "→ gcloud auth login"} {
		if !strings.Contains(text, want) {
			t.Errorf("styled rows lack %q:\n%s", want, text)
		}
	}
}

func TestRowsCutADetailToTheWidth(t *testing.T) {
	t.Parallel()
	u, out := openRailUI(40)
	_ = u.Begin("", "x", "")
	out.Reset()
	long := strings.Repeat("/long/path", 20)
	if err := u.Rows(u.Err, []Row{{Result: ResultOK, Name: "tool", Detail: long}}); err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(strings.TrimRight(stripCodes(out.String()), "\n"), "\n") {
		if ansi.StringWidth(l) > 39 {
			t.Errorf("line is %d wide, want at most 39: %q", ansi.StringWidth(l), l)
		}
	}
	if !strings.Contains(out.String(), "…") {
		t.Errorf("no cut mark in %q", out.String())
	}
}

func TestPaintIsPlainWithoutColorAndWithJSON(t *testing.T) {
	t.Parallel()
	plain, _ := widthUI(false, 80)
	asJSON, _, _ := styledUI(true, true)
	for _, tt := range []struct {
		name string
		u    *UI
	}{{"no color", plain}, {"json", asJSON}} {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.u.Paint(ToneFail, "x"); got != "x" {
				t.Errorf("Paint = %q, want x", got)
			}
		})
	}
}

func TestAStyledValueKeepsItsColorOnEachWrappedLine(t *testing.T) {
	t.Parallel()
	u, out := openRailUI(40)
	_ = u.Begin("", "x", "")
	out.Reset()
	value := u.Paint(ToneWarn, "in 10 min and then some more words")
	if err := u.Result("card", []Field{{"Left", value}}, Table{}, nil); err != nil {
		t.Fatal(err)
	}
	var colored int
	for _, l := range strings.Split(out.String(), "\n") {
		if strings.Contains(l, "\x1b[33m") {
			colored++
			if !strings.Contains(l, "\x1b[m") {
				t.Errorf("a colored line has no reset: %q", l)
			}
		}
	}
	if colored < 2 {
		t.Errorf("the color is on %d lines, want it on every wrapped line:\n%q", colored, out.String())
	}
}

func TestRowsShowABlockInFullAndDedented(t *testing.T) {
	t.Parallel()
	block := "    Host my-host\n        HostName i-0123456789abcdef0\n        ProxyCommand ck aws ec2 proxy %h %p --user %r --key ~/.ssh/cloudkit/my-host.pub --profile my-profile --region us-east-1\n"
	u, out := openRailUI(60)
	_ = u.Begin("", "x", "")
	out.Reset()
	_ = u.Rows(u.Err, []Row{{Result: ResultOK, Name: "host entry", Detail: "Add my-host", Block: block}})
	got := stripCodes(out.String())
	want := "│ ✔ host entry  Add my-host\n" +
		"│     Host my-host\n" +
		"│         HostName i-0123456789abcdef0\n" +
		"│         ProxyCommand ck aws ec2 proxy %h %p --user %r --key ~/.ssh/cloudkit/my-host.pub --profile my-profile --region us-east-1\n"
	if got != want {
		t.Errorf("block =\n%q\nwant\n%q", got, want)
	}
	if !strings.Contains(out.String(), "\x1b[") {
		t.Error("the block has no dim style")
	}
}

func TestBlockAndListPlainAndStyled(t *testing.T) {
	t.Parallel()
	p, pout := widthUI(false, 60)
	_ = p.Block(p.Out, "{\n  \"a\": 1\n}\n")
	_ = p.List(p.Out, []string{"install the agent", "reload sshd"})
	if got, want := pout.String(), "    {\n      \"a\": 1\n    }\n  - install the agent\n  - reload sshd\n"; got != want {
		t.Errorf("plain =\n%q\nwant\n%q", got, want)
	}

	u, out := widthUI(true, 40)
	_ = u.List(u.Out, []string{"write /etc/ssh/sshd_config.d/60-cloudkit-tunnel.conf, and check it with sshd"})
	for _, l := range strings.Split(strings.TrimRight(stripCodes(out.String()), "\n"), "\n") {
		if ansi.StringWidth(l) > 40 {
			t.Errorf("list line is wider than the terminal: %q", l)
		}
	}
	if !strings.HasPrefix(stripCodes(out.String()), "  · write") || !strings.Contains(stripCodes(out.String()), "\n    ") {
		t.Errorf("list does not wrap under the first word:\n%s", stripCodes(out.String()))
	}
}
