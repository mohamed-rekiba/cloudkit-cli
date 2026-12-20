package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

// runCLI runs the command tree with args and returns the exit code, stdout, and
// stderr.
func runCLI(t *testing.T, deps Deps, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	deps.Stdout = &out
	deps.Stderr = &errOut
	if deps.Stdin == nil {
		deps.Stdin = strings.NewReader("")
	}
	if deps.Runner == nil {
		deps.Runner = &run.Fake{} // no test may start a real tool
	}
	code := Execute(context.Background(), deps, args)
	return code, out.String(), errOut.String()
}

func TestVersionPrintsTheBuildInfo(t *testing.T) {
	t.Parallel()
	deps := Deps{Build: BuildInfo{Version: "1.2.3", Commit: "abc1234", Date: "2026-12-19"}}

	code, out, errOut := runCLI(t, deps, "version")

	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr: %s", code, errOut)
	}
	want := "ck 1.2.3 (commit abc1234, built 2026-12-19)\n"
	if out != want {
		t.Errorf("stdout = %q, want %q", out, want)
	}
}

func TestUnknownCommandFailsWithCodeOne(t *testing.T) {
	t.Parallel()

	code, out, errOut := runCLI(t, Deps{}, "no-such-command")

	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if out != "" {
		t.Errorf("stdout = %q, want nothing on stdout", out)
	}
	if !strings.Contains(errOut, `unknown command "no-such-command"`) {
		t.Errorf("stderr = %q, want the unknown command named", errOut)
	}
}

func TestAnUnknownOutputFormatFails(t *testing.T) {
	t.Parallel()

	code, _, errOut := runCLI(t, Deps{}, "version", "-o", "yaml")

	if code != 1 || !strings.Contains(errOut, "use table or json") {
		t.Errorf("code = %d, stderr = %q; want 1 and the allowed formats", code, errOut)
	}
}

// commandNames lists the commands under cmd. It leaves out the help and
// completion commands that cobra adds.
func commandNames(cmd *cobra.Command) []string {
	var names []string
	for _, c := range cmd.Commands() {
		if c.Name() == "help" || c.Name() == "completion" {
			continue
		}
		names = append(names, c.Name())
	}
	sort.Strings(names)
	return names
}

func TestMIGListIsCalledLs(t *testing.T) {
	t.Parallel()
	root, _ := newRootCmd(Deps{Deps: app.Deps{Runner: &run.Fake{}}})

	mig, _, err := root.Find([]string{"gcp", "mig"})
	if err != nil {
		t.Fatal(err)
	}

	if got := commandNames(mig); !slices.Contains(got, "ls") || slices.Contains(got, "list") {
		t.Errorf("gcp mig has %v, want ls and no list", got)
	}
}

// escapeCode starts an ANSI escape sequence.
const escapeCode = "\x1b"

// helpGroup is a group title in the help, with the commands listed under it.
type helpGroup struct {
	title string
	cmds  []string
}

// checkHelpGroups checks the order of the titles and that each command sits under
// its own title.
func checkHelpGroups(t *testing.T, out string, groups []helpGroup) {
	t.Helper()
	starts := make([]int, len(groups)+1)
	pos := 0
	for i, g := range groups {
		j := strings.Index(out[pos:], g.title)
		if j < 0 {
			t.Fatalf("help has no title %q after the earlier titles\n%s", g.title, out)
		}
		starts[i] = pos + j
		pos = starts[i] + len(g.title)
	}
	starts[len(groups)] = len(out)
	for i, g := range groups {
		span := out[starts[i]:starts[i+1]]
		for _, c := range g.cmds {
			if !regexp.MustCompile(`(?m)^\s+` + regexp.QuoteMeta(c) + `(\s|$)`).MatchString(span) {
				t.Errorf("%s: command %q is not listed under it\n%s", g.title, c, span)
			}
		}
	}
}

func TestRootHelpShowsTheGroups(t *testing.T) {
	t.Parallel()

	code, out, errOut := runCLI(t, Deps{}, "--help")

	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr: %s", code, errOut)
	}
	checkHelpGroups(t, out, []helpGroup{
		{"CLOUDS", []string{"aws", "gcp"}},
		{"FILES", []string{"sync"}},
		{"TOOLS", []string{"doctor", "update", "version", "shell", "completion", "help"}},
		{"FLAGS", nil},
	})
}

func TestTheRootTextNamesNoCloud(t *testing.T) {
	t.Parallel()
	deps := Deps{}
	deps.Runner = &run.Fake{}
	root, _ := newRootCmd(deps)

	// A plugin adds a cloud at run time, so the root text cannot name a cloud. It must
	// stay neutral.
	for _, word := range []string{"AWS", "Google", "GCP", "EC2", "GCE"} {
		if strings.Contains(root.Short, word) || strings.Contains(root.Long, word) {
			t.Errorf("the root text names %q: %q", word, root.Short)
		}
	}
}

func TestEveryCommandOfAGroupedParentIsInAGroup(t *testing.T) {
	t.Parallel()
	root, _ := newRootCmd(Deps{Deps: app.Deps{Runner: &run.Fake{}}})
	root.InitDefaultHelpCmd()
	root.InitDefaultCompletionCmd()

	for _, path := range [][]string{{}, {"aws"}, {"gcp"}, {"aws", "ec2"}, {"gcp", "gce"}} {
		parent, _, err := root.Find(path)
		if err != nil {
			t.Fatalf("no command %v: %v", path, err)
		}
		for _, c := range parent.Commands() {
			if c.Hidden {
				continue
			}
			if c.GroupID == "" {
				t.Errorf("%s: command %q is in no group", parent.CommandPath(), c.Name())
			}
		}
	}
}

func TestSubcommandHelpGroupsTheCommands(t *testing.T) {
	t.Parallel()
	tests := []struct {
		args   []string
		groups []helpGroup
	}{
		{[]string{"aws", "ec2", "--help"}, []helpGroup{
			{"INSTANCES", []string{"ls", "start", "stop", "restart", "prepare"}},
			{"CONNECT", []string{"ssh", "port-forward", "tunnel", "proxy"}},
			{"FILES", []string{"sync"}},
			{"SETUP", []string{"host"}},
		}},
		{[]string{"gcp", "gce", "--help"}, []helpGroup{
			{"INSTANCES", []string{"ls", "start", "stop", "restart"}},
			{"CONNECT", []string{"ssh", "port-forward", "tunnel"}},
			{"FILES", []string{"sync"}},
			{"SETUP", []string{"host"}},
		}},
		{[]string{"aws", "--help"}, []helpGroup{
			{"SESSIONS", []string{"session", "switch", "login", "logout", "region", "whoami"}},
			{"SERVICES", []string{"ec2", "ecs"}},
		}},
		{[]string{"gcp", "--help"}, []helpGroup{
			{"SESSIONS", []string{"session", "switch", "logout"}},
			{"SERVICES", []string{"gce", "mig"}},
		}},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			t.Parallel()
			code, out, _ := runCLI(t, Deps{}, tt.args...)
			if code != 0 {
				t.Fatalf("exit code = %d, want 0", code)
			}
			checkHelpGroups(t, out, tt.groups)
		})
	}
}

func TestHelpHasNoEscapeCodesWithoutColor(t *testing.T) {
	t.Parallel()

	// A pipe and NO_COLOR both make Deps.Color false.
	for _, args := range [][]string{{"--help"}, {"aws", "--help"}, {"gcp", "gce", "--help"}, {"help", "aws"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			t.Parallel()
			_, out, errOut := runCLI(t, Deps{Deps: app.Deps{Color: false}}, args...)
			if strings.Contains(out, escapeCode) || strings.Contains(errOut, escapeCode) {
				t.Errorf("output has escape codes: %q", out)
			}
			if out == "" {
				t.Error("no help on stdout")
			}
		})
	}
}

func TestVersionAndManHaveNoFlagOrCommandFromFang(t *testing.T) {
	t.Parallel()

	code, _, errOut := runCLI(t, Deps{}, "--version")
	if code != 1 || !strings.Contains(errOut, "unknown flag: --version") {
		t.Errorf("--version: code = %d, stderr = %q; want an unknown flag", code, errOut)
	}
	code, _, errOut = runCLI(t, Deps{}, "man")
	if code != 1 || !strings.Contains(errOut, `unknown command "man"`) {
		t.Errorf("man: code = %d, stderr = %q; want an unknown command", code, errOut)
	}
}

func TestACanceledContextKeepsTheExitCode(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out, errOut bytes.Buffer

	code := Execute(ctx, Deps{Deps: app.Deps{Runner: &run.Fake{}, Stdout: &out,
		Stderr: &errOut,
		Stdin:  strings.NewReader(""),
	},
	}, []string{"no-such-command"})

	if code != 1 {
		t.Errorf("exit code = %d, want 1 for an unknown command", code)
	}
}

func TestAnErrorPrintsTheCauseThenTheNextCommand(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		color bool
		args  []string
		want  string
	}{
		{"plain, hint", false, []string{"aws", "ecs", "exec", "ls", "/app"},
			"✗ put the command after --\n  try: ck aws ecs exec -- ls /app\n"},
		{"plain, hint on ec2", false, []string{"aws", "ec2", "ssh", "web-1", "ls"},
			"✗ put the command after --\n  try: ck aws ec2 ssh web-1 -- ls\n"},
		{"plain, hint on gce", false, []string{"gcp", "gce", "ssh", "web-1", "ls"},
			"✗ put the command after --\n  try: ck gcp gce ssh web-1 -- ls\n"},
		{"plain, no hint", false, []string{"version", "-o", "yaml"},
			"✗ -o \"yaml\": use table or json\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			code, out, errOut := runCLI(t, Deps{Deps: app.Deps{Color: tt.color}}, tt.args...)

			if code != 1 || out != "" {
				t.Errorf("code = %d, stdout = %q; want 1 and nothing", code, out)
			}
			if errOut != tt.want {
				t.Errorf("stderr = %q, want %q", errOut, tt.want)
			}
		})
	}
}

func TestAColorErrorHasRedBadgeAndDimTry(t *testing.T) {
	t.Parallel()

	_, _, errOut := runCLI(t, Deps{Deps: app.Deps{Color: true}}, "aws", "ecs", "exec", "ls")

	lines := strings.Split(strings.TrimRight(errOut, "\n"), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], "\x1b[1;7;31m ✗ ERROR ") || !strings.Contains(lines[1], "\x1b[90mtry") {
		t.Errorf("stderr = %q, want a red badge line and a dim try line", errOut)
	}
}

// fang sizes the command column of a help page by the longest name with its
// arguments. One long Use line moves every description to the right. The flags
// show in the flags section and in the examples, so Use holds only the name and the
// arguments.
func TestUseLinesKeepTheCommandColumnNarrow(t *testing.T) {
	flagForm := regexp.MustCompile(`(^|[\[ ])-|[|()]`)
	t.Parallel()
	const maxUse = 26 // fang adds " [--flags]", and the whole column must stay under 38
	root, _ := newRootCmd(Deps{Deps: app.Deps{Runner: &run.Fake{}}})
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		if c.Name() == "completion" {
			return // cobra writes the shell commands, so ck does not list them
		}
		for _, sc := range c.Commands() {
			if len(sc.Use) > maxUse {
				t.Errorf("%s: Use %q has %d characters, want at most %d", sc.CommandPath(), sc.Use, len(sc.Use), maxUse)
			}
			if _, args, _ := strings.Cut(sc.Use, " "); flagForm.MatchString(args) {
				t.Errorf("%s: Use %q holds a flag or a choice: put it in the examples", sc.CommandPath(), sc.Use)
			}
			if len(sc.Short) > 46 {
				t.Errorf("%s: Short %q has %d characters, want at most 46", sc.CommandPath(), sc.Short, len(sc.Short))
			}
			walk(sc)
		}
	}
	walk(root)
}

func TestAnUnknownCommandHintsTheHelpOfItsParent(t *testing.T) {
	t.Parallel()

	code, _, errOut := runCLI(t, Deps{}, "no-such-command")

	if code != 1 || !strings.Contains(errOut, "\n  try: ck --help\n") {
		t.Errorf("code = %d, stderr = %q; want the hint ck --help", code, errOut)
	}
}

func TestAnUnknownFlagHintsTheHelpOfTheCommand(t *testing.T) {
	t.Parallel()

	code, _, errOut := runCLI(t, Deps{}, "doctor", "--bad")

	if code != 1 || !strings.Contains(errOut, "\n  try: ck doctor --help\n") {
		t.Errorf("code = %d, stderr = %q; want the hint ck doctor --help", code, errOut)
	}
}

func TestAnUnknownFlagInACloudCommandHintsItsOwnHelp(t *testing.T) {
	t.Parallel()

	_, _, errOut := runCLI(t, Deps{}, "aws", "ec2", "ls", "--bad")

	if !strings.Contains(errOut, "\n  try: ck aws ec2 ls --help\n") {
		t.Errorf("stderr = %q; want the hint ck aws ec2 ls --help", errOut)
	}
}

func TestVersionPrintsJSONWithOutputJSON(t *testing.T) {
	t.Parallel()
	deps := Deps{Build: BuildInfo{Version: "1.2.3", Commit: "abc1234", Date: "2026-12-19"}}

	code, out, errOut := runCLI(t, deps, "version", "-o", "json")

	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr: %s", code, errOut)
	}
	var got map[string]string
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	want := map[string]string{"version": "1.2.3", "commit": "abc1234", "date": "2026-12-19"}
	if !maps.Equal(got, want) {
		t.Errorf("JSON = %v, want %v", got, want)
	}
}

func TestVersionInColorIsBoldWithTheBuildDim(t *testing.T) {
	t.Parallel()
	deps := colorDeps(Deps{Build: BuildInfo{Version: "1.2.3", Commit: "abc1234", Date: "2026-12-19"}}, 100)

	code, out, _ := runCLI(t, deps, "version")

	if code != 0 || !strings.Contains(out, "\x1b[1mck 1.2.3\x1b[m") || escapeCodes.ReplaceAllString(out, "") != "ck 1.2.3 (commit abc1234, built 2026-12-19)\n" {
		t.Errorf("code = %d, stdout = %q; want bold ck 1.2.3 and the plain text unchanged", code, out)
	}
}
