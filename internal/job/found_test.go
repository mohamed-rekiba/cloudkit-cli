package job

import "testing"

func TestFoundText(t *testing.T) {
	cases := []struct {
		name        string
		what        string
		n           int
		ref, detail string
		place, want string
	}{
		{"list", "group", 2, "", "", "my-project", "Found 2 groups · my-project"},
		{"list with no place", "instance", 1, "", "", "", "Found 1 instance"},
		{"one named", "instance", 1, "my-instance", "i-0123456789abcdef0", "my-profile · us-east-1", "Found my-instance  i-0123456789abcdef0 · my-profile · us-east-1"},
		{"many named", "instance", 2, "web", "", "my-profile", "Found 2 instances named web"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := FoundText(c.what, c.n, c.ref, c.detail, c.place); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}
