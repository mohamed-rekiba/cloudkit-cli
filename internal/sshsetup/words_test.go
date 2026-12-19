package sshsetup

import (
	"strings"
	"testing"
)

func TestValidWords(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		words   []Word
		wantErr string
	}{
		{"no words", nil, ""},
		{"all good", []Word{{"the profile", "my-profile"}, {"the region", "us-east-1"}}, ""},
		{"an empty value is skipped", []Word{{"the profile", ""}, {"the region", "us-east-1"}}, ""},
		{"a bad value names itself", []Word{{"the profile", "my-profile"}, {"the region", "a b"}}, "the region"},
		{"the first bad value wins", []Word{{"the zone", "a\nb"}, {"the project", "c d"}}, "the zone"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := ValidWords(tc.words...)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("ValidWords() = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("ValidWords() = %v, want an error that names %q", err, tc.wantErr)
			}
		})
	}
}
