package ui

import (
	"context"
	"strings"
	"testing"

	"charm.land/huh/v2"
)

// view draws a form once with the rail theme, so a test can match the marks.
func view(g *huh.Group) string {
	f := huh.NewForm(g).WithTheme(railTheme()).WithWidth(60)
	f.Init()
	return f.View()
}

func TestSelectPromptShowsTheActiveRowInCyanAndTheOthersDim(t *testing.T) {
	t.Parallel()
	var v int
	sel := huh.NewSelect[int]().Title("Which instance?").
		Options(huh.NewOption("web-1", 0), huh.NewOption("web-2", 1)).Value(&v)
	got := view(huh.NewGroup(sel))

	plain := stripCodes(got)
	for _, want := range []string{"│ ◆ Which instance?", "│ > ● web-1", "│   ○ web-2"} {
		if !strings.Contains(plain, want) {
			t.Errorf("the prompt has no %q:\n%s", want, plain)
		}
	}
	if !strings.Contains(got, ansiCyan+"◆") || !strings.Contains(got, ansiCyan+"> ") || !strings.Contains(got, ansiCyan+"●") {
		t.Errorf("the active row is not cyan: %q", got)
	}
	if !strings.Contains(got, ansiGray+"○") {
		t.Errorf("the other rows are not dim: %q", got)
	}
	if !strings.Contains(got, ansiGray+"│") {
		t.Errorf("the rail is not gray: %q", got)
	}
}

func TestConfirmPromptShowsYesAndNoWithTheChoiceFilled(t *testing.T) {
	t.Parallel()
	ok := true
	c := huh.NewConfirm().Title("Stop my-instance?").Affirmative("Yes").Negative("No").Value(&ok)
	got := view(huh.NewGroup(c))

	plain := stripCodes(got)
	if !strings.Contains(plain, "│ ◆ Stop my-instance?") || !strings.Contains(plain, "● Yes") || !strings.Contains(plain, "○ No") {
		t.Errorf("the prompt = \n%s", plain)
	}
	if !strings.Contains(got, ansiCyan+"●") || !strings.Contains(got, ansiGray+"○") {
		t.Errorf("the choice is not cyan, or the other is not dim: %q", got)
	}
}

func TestFormUsesTheRailThemeOnlyWithColor(t *testing.T) {
	t.Parallel()
	for _, color := range []bool{true, false} {
		u, _, _ := styledUI(color, false)
		var ok bool
		f := u.form(huh.NewGroup(huh.NewConfirm().Title("Go on?").Value(&ok))).WithWidth(60)
		f.Init()
		got := stripCodes(f.View())
		if has := strings.Contains(got, "◆ Go on?"); has != color {
			t.Errorf("color=%v: rail theme in the form = %v:\n%s", color, has, got)
		}
	}
}

func TestPickListShowsTheTitleTheKeysAndTheHeaderOverTheColumns(t *testing.T) {
	t.Parallel()
	u := &UI{Color: true, Terminal: true}
	var v int
	l := Choices{
		Title:   "Pick an AWS profile",
		Header:  []string{"PROFILE", "ACCOUNT", "REGION"},
		Rows:    [][]string{{"dev", "1111-1111-1111", "us-east-1"}, {"my-profile", "2222-2222-2222", "us-east-1"}},
		Current: -1,
	}
	plain := stripCodes(view(huh.NewGroup(u.pickSelect(l, &v))))

	for _, want := range []string{
		"│ ◆ Pick an AWS profile  ↑↓ move · / filter · enter pick",
		"│     PROFILE     ACCOUNT         REGION",
		"│ > ● dev         1111-1111-1111  us-east-1",
		"│   ○ my-profile  2222-2222-2222  us-east-1",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("the pick list has no %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "│ /") {
		t.Errorf("the pick list opens in filter mode:\n%s", plain)
	}
}

func TestPickListStartsOnTheCurrentRowAndMarksIt(t *testing.T) {
	t.Parallel()
	u := &UI{Color: true, Terminal: true}
	var v int
	l := Choices{Title: "Pick an AWS profile", Rows: [][]string{{"dev"}, {"my-profile"}}, Current: 1}
	plain := stripCodes(view(huh.NewGroup(u.pickSelect(l, &v))))

	if !strings.Contains(plain, "│ > ● my-profile  current") {
		t.Errorf("the cursor is not on the current row, or the row has no mark:\n%s", plain)
	}
	if !strings.Contains(plain, "│   ○ dev") {
		t.Errorf("the other row is not dim:\n%s", plain)
	}
}

func TestPickListWritesTheAnswerOnTheRail(t *testing.T) {
	t.Parallel()
	var errOut strings.Builder
	u := &UI{Err: &errOut, Color: true, Terminal: true,
		Select: func(context.Context, string, []string) (int, error) { return 1, nil }}
	l := Choices{Title: "Pick an AWS profile", Header: []string{"PROFILE", "REGION"}, Rows: [][]string{{"dev", "us-east-1"}, {"my-profile", "us-east-1"}}, Current: -1}

	i, err := u.ChooseRow(context.Background(), l)
	if err != nil || i != 1 {
		t.Fatalf("ChooseRow = %d, %v", i, err)
	}
	if got := stripCodes(errOut.String()); got != "│ ✔ Pick an AWS profile my-profile\n" {
		t.Errorf("answer line = %q", got)
	}
}

func TestPickListWithoutATerminalNamesTheAlignedRows(t *testing.T) {
	t.Parallel()
	u := &UI{}
	l := Choices{Title: "Pick an AWS profile", Header: []string{"PROFILE", "REGION"}, Rows: [][]string{{"dev", "us-east-1"}, {"my-profile", "us-east-1"}}, Current: -1}
	_, err := u.ChooseRow(context.Background(), l)
	if err == nil || !strings.Contains(err.Error(), "  dev         us-east-1\n  my-profile  us-east-1") {
		t.Fatalf("err = %v", err)
	}
}
