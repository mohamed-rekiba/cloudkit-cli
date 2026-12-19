package text

import (
	"path/filepath"
	"testing"
)

func TestPlural(t *testing.T) {
	cases := []struct {
		name string
		n    int
		want string
	}{{"none", 0, "files"}, {"one", 1, "file"}, {"two", 2, "files"}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Plural(c.n, "file"); got != c.want {
				t.Errorf("Plural(%d) = %q, want %q", c.n, got, c.want)
			}
		})
	}
}

// An rsync count is an int64. Plural takes it as it is, so no caller narrows
// a count to int.
func TestPluralTakesAnInt64(t *testing.T) {
	cases := []struct {
		n    int64
		want string
	}{{0, "files"}, {1, "file"}, {1 << 40, "files"}}
	for _, c := range cases {
		if got := Plural(c.n, "file"); got != c.want {
			t.Errorf("Plural(int64 %d) = %q, want %q", c.n, got, c.want)
		}
	}
}

func TestJoinSkipsEmptyParts(t *testing.T) {
	cases := []struct {
		name  string
		parts []string
		want  string
	}{
		{"no parts", nil, ""},
		{"only empty parts", []string{"", ""}, ""},
		{"one part", []string{"a"}, "a"},
		{"an empty part between", []string{"a", "", "b"}, "a | b"},
		{"empty parts around", []string{"", "a", "b", ""}, "a | b"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Join(" | ", c.parts...); got != c.want {
				t.Errorf("Join(%q) = %q, want %q", c.parts, got, c.want)
			}
		})
	}
}

func TestIndent(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"one line", "a", "  a"},
		{"two lines", "a\nb", "  a\n  b"},
		{"trailing newlines", "a\nb\n\n", "  a\n  b"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Indent(c.in); got != c.want {
				t.Errorf("Indent(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func TestExpandHome(t *testing.T) {
	home := filepath.Join("home", "me")
	cases := []struct{ name, path, want string }{
		{"slash form", "~/.ssh/id", filepath.Join(home, ".ssh", "id")},
		{"backslash form", `~\.ssh\id`, filepath.Join(home, `.ssh\id`)},
		{"absolute path", "/etc/id", "/etc/id"},
		{"no tilde", "id", "id"},
		{"tilde of a user", "~bob/id", "~bob/id"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ExpandHome(home, c.path)
			if err != nil || got != c.want {
				t.Errorf("ExpandHome(%q) = %q, %v, want %q", c.path, got, err, c.want)
			}
		})
	}
}

func TestExpandHomeWithNoHome(t *testing.T) {
	if _, err := ExpandHome("", "~/x"); err == nil {
		t.Error("want an error when the path needs a home folder and there is none")
	}
	if got, err := ExpandHome("", "/x"); err != nil || got != "/x" {
		t.Errorf("a path with no tilde needs no home: got %q, %v", got, err)
	}
}
