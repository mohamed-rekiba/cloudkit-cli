// Package job builds the commands that all clouds share. A cloud supplies
// small interfaces, called parts, and job turns them into the commands, so
// AWS and GCP get the same flags, prompts, and output. The package also holds
// the lookups that turn a typed name into an instance or a group.
package job

import (
	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/cmdtag"
)

// The tree tests read these tags to learn what a command does. The keys stay
// private behind typed helpers. A mistyped tag then fails to compile, and a
// command cannot drop out of a test without an error.
const (
	tagArg         = "ck/arg"
	tagWrites      = "ck/writes"
	tagLists       = "ck/list"
	tagInteractive = "ck/interactive"
	tagCloudOnly   = "ck/cloud-only"
)

// Kind names what an argument or a flag holds, so a test can pick a lookup for it.
type Kind string

// The kinds of value that a lookup can find.
const (
	KindInstance     Kind = "instance"
	KindHost         Kind = "host"
	KindECSCluster   Kind = "ecs-cluster"
	KindECSService   Kind = "ecs-service"
	KindECSTask      Kind = "ecs-task"
	KindECSContainer Kind = "ecs-container"
	KindMIGGroup     Kind = "mig-group"
	KindProfile      Kind = "profile"
	// KindConfiguration is a gcloud configuration. It is not a profile: an AWS
	// profile holds credentials, and a configuration holds the account, the
	// project, and the zone of gcloud.
	KindConfiguration Kind = "configuration"
	KindProject       Kind = "project"
	KindRegion        Kind = "region"
	KindZone          Kind = "zone"
)

// MarkArg tags cmd so that its first argument is a name of kind k. Completion
// and the hint check read the tag.
func MarkArg(cmd *cobra.Command, k Kind) { cmdtag.Set(cmd, tagArg, string(k)) }

// ArgKind returns the tag that MarkArg set. The bool is false for a command
// with no tag.
func ArgKind(cmd *cobra.Command) (Kind, bool) {
	k, ok := cmdtag.Get(cmd, tagArg)
	return Kind(k), ok
}

// MarkWrites tags cmd as a command that changes a resource. The builder gives
// it a confirm step and --yes.
func MarkWrites(cmd *cobra.Command) { cmdtag.Set(cmd, tagWrites, cmdtag.On) }

// Writes reads the tag of MarkWrites.
func Writes(cmd *cobra.Command) bool { return cmdtag.IsOn(cmd, tagWrites) }

// MarkLists tags cmd as a command that prints rows. The builder gives it
// -o json.
func MarkLists(cmd *cobra.Command) { cmdtag.Set(cmd, tagLists, cmdtag.On) }

// Lists reads the tag of MarkLists.
func Lists(cmd *cobra.Command) bool { return cmdtag.IsOn(cmd, tagLists) }

// MarkInteractive tags cmd as a command that gives the terminal to another
// tool, such as ssh. A spinner would draw over that tool, so none may run.
func MarkInteractive(cmd *cobra.Command) { cmdtag.Set(cmd, tagInteractive, cmdtag.On) }

// Interactive reads the tag of MarkInteractive.
func Interactive(cmd *cobra.Command) bool { return cmdtag.IsOn(cmd, tagInteractive) }

// MarkCloudOnly says that only one cloud has cmd. The parity check shows reason.
func MarkCloudOnly(cmd *cobra.Command, reason string) { cmdtag.Set(cmd, tagCloudOnly, reason) }

// CloudOnly gives the reason when only one cloud has cmd, and reports false otherwise.
func CloudOnly(cmd *cobra.Command) (string, bool) {
	r, ok := cmdtag.Get(cmd, tagCloudOnly)
	return r, ok
}
