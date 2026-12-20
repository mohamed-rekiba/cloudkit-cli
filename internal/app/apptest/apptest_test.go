package apptest

import "testing"

func TestUnwrapJoinsTheLinesThatTheRailWrapped(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, in, want string
	}{
		{"a wrapped rail line", "  │ ✔ Synced /tmp/a → host:/data  12\n  │   files · 3.2 MB\n  ╰", "  │ ✔ Synced /tmp/a → host:/data  12 files · 3.2 MB\n  ╰"},
		{"a line that fits", "  │ ✔ Synced  12 files\n  ╰", "  │ ✔ Synced  12 files\n  ╰"},
		{"two rail lines stay two lines", "  │ ✔ One\n  │ ✔ Two", "  │ ✔ One\n  │ ✔ Two"},
		{"plain text", "Synced 12\nfiles", "Synced 12\nfiles"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := Unwrap(tt.in); got != tt.want {
				t.Errorf("Unwrap(%q)\n got %q\nwant %q", tt.in, got, tt.want)
			}
		})
	}
}
