package job

import (
	"testing"

	"github.com/spf13/cobra"
)

func TestTagsAreReadBackFromTheCommand(t *testing.T) {
	cmd := &cobra.Command{Use: "stop"}
	MarkArg(cmd, KindInstance)
	MarkWrites(cmd)

	if k, ok := ArgKind(cmd); !ok || k != KindInstance {
		t.Fatalf("ArgKind = %q, %v; want %q, true", k, ok, KindInstance)
	}
	if !Writes(cmd) {
		t.Fatal("Writes = false; want true")
	}
	if Lists(cmd) || Interactive(cmd) {
		t.Fatal("a tag that was not set reads as set")
	}
	if _, ok := CloudOnly(cmd); ok {
		t.Fatal("CloudOnly is set; want not set")
	}
}

func TestEachTagReadsBack(t *testing.T) {
	cmd := &cobra.Command{Use: "proxy"}
	MarkLists(cmd)
	MarkInteractive(cmd)
	MarkCloudOnly(cmd, "only EC2 uses a ProxyCommand")

	if !Lists(cmd) {
		t.Fatal("Lists = false; want true")
	}
	if !Interactive(cmd) {
		t.Fatal("Interactive = false; want true")
	}
	if r, ok := CloudOnly(cmd); !ok || r != "only EC2 uses a ProxyCommand" {
		t.Fatalf("CloudOnly = %q, %v", r, ok)
	}
}

func TestACommandWithNoTagsReadsAsUntagged(t *testing.T) {
	cmd := &cobra.Command{Use: "version"}
	if _, ok := ArgKind(cmd); ok {
		t.Fatal("ArgKind is set on a command with no tags")
	}
	if Writes(cmd) || Lists(cmd) || Interactive(cmd) {
		t.Fatal("a tag reads as set on a command with no tags")
	}
}
