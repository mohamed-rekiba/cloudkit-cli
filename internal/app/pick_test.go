package app

import "testing"

func TestCanPickNeedsATerminalAndNoJSON(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		terminal bool
		output   Format
		want     bool
	}{
		{"a terminal", true, FormatTable, true},
		{"no terminal", false, FormatTable, false},
		{"a terminal, json", true, FormatJSON, false},
		{"no terminal, json", false, FormatJSON, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := &Factory{Deps: Deps{Terminal: tt.terminal}, G: Globals{Output: tt.output}}
			if got := f.CanPick(); got != tt.want {
				t.Errorf("CanPick() = %v, want %v", got, tt.want)
			}
		})
	}
}
