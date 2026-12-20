package job

import (
	"strconv"
	"testing"
)

func TestMapAllMapsEachItemInOrder(t *testing.T) {
	got := MapAll([]int{1, 2, 3}, func(n int) Instance { return Instance{ID: strconv.Itoa(n)} })
	if len(got) != 3 || got[0].ID != "1" || got[1].ID != "2" || got[2].ID != "3" {
		t.Errorf("MapAll = %v, want IDs 1, 2, 3", got)
	}
}

func TestMapAllOfNothingIsAnEmptyList(t *testing.T) {
	got := MapAll(nil, func(int) Instance { return Instance{} })
	if got == nil || len(got) != 0 {
		t.Errorf("MapAll(nil) = %#v, want an empty list that is not nil", got)
	}
}
