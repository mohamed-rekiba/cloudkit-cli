package job

import (
	"fmt"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/text"
)

// FoundText writes the done line of a lookup. what is the kind of thing, such
// as "instance". ref is the text the user typed, and n is how many things
// matched. detail adds the ID or place of a single match. place names the area
// that the lookup searched, as Lookup.Target does.
func FoundText(what string, n int, ref, detail, place string) string {
	switch {
	case ref != "" && n == 1:
		return "Found " + app.JoinDots(ref+"  "+detail, place)
	case ref != "":
		return fmt.Sprintf("Found %d %ss named %s", n, what, ref)
	}
	return "Found " + app.JoinDots(fmt.Sprintf("%d %s", n, text.Plural(n, what)), place)
}
