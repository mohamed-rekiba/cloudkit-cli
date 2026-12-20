package aws

import "testing"

func TestProfileOfAndRegionOfFallBackFromFlagToEnv(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                    string
		profile, region         string // the values of --profile and --region
		env                     map[string]string
		wantProfile, wantRegion string
	}{
		{"nothing set", "", "", nil, "", ""},
		{"flags win over env", "flag-p", "flag-r",
			map[string]string{"AWS_PROFILE": "env-p", "AWS_REGION": "env-r", "AWS_DEFAULT_REGION": "env-d"}, "flag-p", "flag-r"},
		{"env fills what the flags leave empty", "", "",
			map[string]string{"AWS_PROFILE": "env-p", "AWS_REGION": "env-r"}, "env-p", "env-r"},
		{"AWS_REGION wins over AWS_DEFAULT_REGION", "", "",
			map[string]string{"AWS_REGION": "env-r", "AWS_DEFAULT_REGION": "env-d"}, "", "env-r"},
		{"AWS_DEFAULT_REGION is the last fallback", "", "",
			map[string]string{"AWS_DEFAULT_REGION": "env-d"}, "", "env-d"},
		{"each value falls back alone", "flag-p", "",
			map[string]string{"AWS_PROFILE": "env-p", "AWS_REGION": "env-r"}, "flag-p", "env-r"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			getenv := func(k string) string { return tc.env[k] }
			if got := ProfileOf(tc.profile, getenv); got != tc.wantProfile {
				t.Errorf("ProfileOf() = %q, want %q", got, tc.wantProfile)
			}
			if got := RegionOf(tc.region, getenv); got != tc.wantRegion {
				t.Errorf("RegionOf() = %q, want %q", got, tc.wantRegion)
			}
		})
	}
}
