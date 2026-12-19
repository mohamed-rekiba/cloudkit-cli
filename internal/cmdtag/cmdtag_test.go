package cmdtag_test

import (
	"testing"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/cmdtag"
)

func TestSetAndGet(t *testing.T) {
	t.Parallel()
	cmd := &cobra.Command{Use: "x"}
	if _, ok := cmdtag.Get(cmd, "k"); ok {
		t.Fatal("a new command has a tag")
	}
	cmdtag.Set(cmd, "k", "v")
	if v, ok := cmdtag.Get(cmd, "k"); !ok || v != "v" {
		t.Errorf("Get = %q, %v, want v, true", v, ok)
	}
}

func TestIsOnOnlyForTheOnValue(t *testing.T) {
	t.Parallel()
	cmd := &cobra.Command{Use: "x"}
	cmdtag.Set(cmd, "reason", "because")
	cmdtag.Set(cmd, "flag", cmdtag.On)
	if cmdtag.IsOn(cmd, "reason") || !cmdtag.IsOn(cmd, "flag") || cmdtag.IsOn(cmd, "missing") {
		t.Error("IsOn is true for a tag that is not On, or false for one that is")
	}
}
