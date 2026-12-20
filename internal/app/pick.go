package app

// CanPick says whether a pick list can show: a terminal, and no -o json. When
// false, the command must fail and name the command that lists the names.
func (f *Factory) CanPick() bool { return f.Deps.Terminal && !f.G.Output.JSON() }

// InstanceHeader is the column row of the instance pick list. All clouds share
// it, so the lists look the same.
var InstanceHeader = []string{"NAME", "ID", "STATE", "ZONE"}

// FirstArg returns args[0], or "" when there is no argument. It saves a
// length check for an optional argument.
func FirstArg(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

// InstanceArgText is the paragraph of long help for the optional instance
// argument. stopped is true for start, which offers stopped instances. listCmd
// is the command that lists the instances.
func InstanceArgText(stopped bool, listCmd string) string {
	state := "running"
	if stopped {
		state = "stopped"
	}
	return "With no instance, Cloud Kit shows a pick list of the " + state + " instances in a\nterminal. Without a terminal, or with -o json, it fails and names " + listCmd + "."
}

// InstanceArgHelp is InstanceArgText with the blank line that separates it
// from the long help before it.
func InstanceArgHelp(stopped bool, listCmd string) string {
	return "\n\n" + InstanceArgText(stopped, listCmd)
}
