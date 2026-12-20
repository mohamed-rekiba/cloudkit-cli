// Package cmdtag reads and writes the tags of a cobra command. A tag is an
// entry in the Annotations map. The tree tests and the no-session stop read
// tags, so they never guess what a command does from its name. Other
// packages wrap the keys in typed helpers, such as job.MarkWrites. This
// package keeps the only code that touches the map.
package cmdtag

import "github.com/spf13/cobra"

// On is the value of a tag that has two states. A missing tag means off.
const On = "true"

// Set tags cmd with key and value. It makes the map when cmd has none.
func Set(cmd *cobra.Command, key, value string) {
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations[key] = value
}

// Get returns the value of the tag key, and whether cmd has it.
func Get(cmd *cobra.Command, key string) (string, bool) {
	v, ok := cmd.Annotations[key]
	return v, ok
}

// IsOn reports whether cmd carries the tag key with the value On.
func IsOn(cmd *cobra.Command, key string) bool { return cmd.Annotations[key] == On }
