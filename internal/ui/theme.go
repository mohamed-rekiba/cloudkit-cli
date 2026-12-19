package ui

import (
	"charm.land/fang/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
)

// HelpColors returns the colors of the styled help. Like the rest of this
// package, it uses the 16 ANSI colors, so each terminal theme picks the
// shades, and a light or dark background needs no second palette. It sets no
// error colors: `ck` prints its own errors, and fang prints none.
func HelpColors(lipgloss.LightDarkFunc) fang.ColorScheme {
	text := lipgloss.NoColor{}
	return fang.ColorScheme{
		Base:           text,
		Title:          lipgloss.Blue,
		Description:    text,
		Codeblock:      text,
		Program:        lipgloss.Blue,
		DimmedArgument: lipgloss.BrightBlack,
		Comment:        lipgloss.BrightBlack,
		Flag:           lipgloss.Green,
		FlagDefault:    lipgloss.BrightBlack,
		Command:        lipgloss.Cyan,
		QuotedString:   lipgloss.Yellow,
		Argument:       text,
		Help:           text,
		Dash:           text,
	}
}

// railTheme returns the huh theme of the prompts, with the marks of the
// rail: a gray rail with one space after it, a cyan ◆ before the question, a
// cyan "> ●" for the active choice, and a dim "○" for the others. It uses the
// 16 ANSI colors, so the terminal theme picks the shades.
func railTheme() huh.Theme {
	return huh.ThemeFunc(func(isDark bool) *huh.Styles {
		t := huh.ThemeBase(isDark)
		cyan := lipgloss.NewStyle().Foreground(lipgloss.Cyan)
		dim := lipgloss.NewStyle().Foreground(lipgloss.BrightBlack)
		red := lipgloss.NewStyle().Foreground(lipgloss.Red)
		button := lipgloss.NewStyle().MarginLeft(2).MarginRight(1)

		f := &t.Focused
		f.Base = lipgloss.NewStyle().BorderStyle(lipgloss.NormalBorder()).BorderLeft(true).BorderForeground(lipgloss.BrightBlack).PaddingLeft(1)
		f.Card = f.Base
		f.Title = cyan.SetString("◆")
		f.NoteTitle = f.Title
		f.Description = dim
		f.ErrorIndicator = red.SetString(" ✘")
		f.ErrorMessage = red.SetString(" ✘")
		f.SelectSelector = cyan.SetString("> ")
		f.NextIndicator = cyan.MarginLeft(1).SetString("→")
		f.PrevIndicator = cyan.MarginRight(1).SetString("←")
		f.Option = lipgloss.NewStyle()
		f.SelectedOption = cyan.SetString("●")
		f.UnselectedOption = dim.SetString("○")
		f.MultiSelectSelector = cyan.SetString("> ")
		f.SelectedPrefix = cyan.SetString("● ")
		f.UnselectedPrefix = dim.SetString("○ ")
		f.FocusedButton = button.Foreground(lipgloss.Cyan).SetString("●")
		f.BlurredButton = button.Foreground(lipgloss.BrightBlack).SetString("○")
		f.TextInput.Cursor = cyan
		f.TextInput.Prompt = cyan
		f.TextInput.Placeholder = dim

		t.Blurred = *f
		t.Blurred.Title = dim.SetString("◆")
		t.Blurred.NoteTitle = t.Blurred.Title
		t.Blurred.SelectSelector = lipgloss.NewStyle().SetString("  ")
		t.Blurred.SelectedOption = dim.SetString("●")
		t.Blurred.MultiSelectSelector = lipgloss.NewStyle().SetString("  ")
		t.Blurred.NextIndicator = lipgloss.NewStyle()
		t.Blurred.PrevIndicator = lipgloss.NewStyle()
		t.Group.Title = f.Title
		t.Group.Description = f.Description
		return t
	})
}
