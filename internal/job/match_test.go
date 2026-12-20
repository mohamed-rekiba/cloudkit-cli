package job

import (
	"slices"
	"testing"
)

func TestMatchKeepsTheChoicesThatRefNames(t *testing.T) {
	list := []Choice{
		{Value: "web", Aliases: []string{"i-0123456789abcdef0"}},
		{Value: "db"},
		{Value: "i-0123456789abcdef1", Aliases: []string{"web2"}},
	}
	values := func(cs []Choice) []string {
		var out []string
		for _, c := range cs {
			out = append(out, c.Value)
		}
		return out
	}
	cases := []struct {
		name, ref string
		want      []string
	}{
		{"empty ref keeps all", "", []string{"web", "db", "i-0123456789abcdef1"}},
		{"value", "db", []string{"db"}},
		{"alias", "i-0123456789abcdef0", []string{"web"}},
		{"alias of another", "web2", []string{"i-0123456789abcdef1"}},
		{"no match", "nope", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := values(Match(list, c.ref)); !slices.Equal(got, c.want) {
				t.Errorf("Match(%q) = %v, want %v", c.ref, got, c.want)
			}
		})
	}
}
