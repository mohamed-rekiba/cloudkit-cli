package job

import "testing"

func TestValuesReadTheLastValueOfAFlag(t *testing.T) {
	t.Parallel()
	v := Values{
		"iap":  {"false", "true"},
		"off":  {"false"},
		"bad":  {"yes-please"},
		"tag":  {"a=1", "b=2"},
		"zone": {"us-central1-a"},
	}
	tests := []struct {
		name string
		got  any
		want any
	}{
		{"String of a set flag", v.String("zone"), "us-central1-a"},
		{"String of a repeated flag is the last value", v.String("tag"), "b=2"},
		{"String of a flag that is not set", v.String("nope"), ""},
		{"Bool of true", v.Bool("iap"), true},
		{"Bool of false", v.Bool("off"), false},
		{"Bool of a flag that is not set", v.Bool("nope"), false},
		{"Bool of a value that is not a bool", v.Bool("bad"), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.got != tc.want {
				t.Errorf("got %v, want %v", tc.got, tc.want)
			}
		})
	}
	if got := v.Strings("tag"); len(got) != 2 || got[0] != "a=1" || got[1] != "b=2" {
		t.Errorf("Strings = %v, want [a=1 b=2]", got)
	}
}
