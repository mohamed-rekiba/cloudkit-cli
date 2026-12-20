package gcp

import (
	"encoding/json"
	"testing"
)

func TestGroupTypeStringAndJSON(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		typ  GroupType
		want string
	}{{Regional, "regional"}, {Zonal, "zonal"}} {
		t.Run(tc.want, func(t *testing.T) {
			t.Parallel()
			if got := tc.typ.String(); got != tc.want {
				t.Errorf("String() = %q, want %q", got, tc.want)
			}
			b, err := json.Marshal(Group{Name: "g", Scope: tc.typ})
			if err != nil {
				t.Fatal(err)
			}
			var back struct {
				Scope string `json:"scope"`
			}
			if err := json.Unmarshal(b, &back); err != nil || back.Scope != tc.want {
				t.Errorf("JSON scope = %q (%v), want %q", back.Scope, err, tc.want)
			}
		})
	}
}
