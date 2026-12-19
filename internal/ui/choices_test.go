package ui

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestAlignRowsPadsEachColumnButTheLast(t *testing.T) {
	t.Parallel()
	got := AlignRows([][]string{{"a", "bbb", "c"}, {"dddd", "e", "ff"}})
	want := []string{"a     bbb  c", "dddd  e    ff"}
	if !slices.Equal(got, want) {
		t.Errorf("AlignRows = %q, want %q", got, want)
	}
	if got := AlignRows([][]string{{"one label (with, commas)"}}); got[0] != "one label (with, commas)" {
		t.Errorf("a one-column row = %q, want it unchanged", got[0])
	}
}

func TestAListWithColumnsNeedsAHeader(t *testing.T) {
	t.Parallel()
	u := &UI{Terminal: true, Select: func(context.Context, string, []string) (int, error) { return 0, nil }}
	_, err := u.ChooseRow(context.Background(), Choices{Title: "Pick an instance", Rows: [][]string{{"my-instance", "running"}}, Current: -1})
	if err == nil || !strings.Contains(err.Error(), "has no header") {
		t.Fatalf("err = %v, want an error for a list with columns and no header", err)
	}
	if _, err := u.ChooseRow(context.Background(), Choices{Title: "Pick a cluster", Rows: [][]string{{"my-cluster"}}, Current: -1}); err != nil {
		t.Fatalf("a list of one column needs no header: %v", err)
	}
}
