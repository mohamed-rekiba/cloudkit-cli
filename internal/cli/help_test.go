package cli

import (
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
)

func TestCommandHelpListsOnlyItsOwnFlagsAndNamesTheGlobalOnes(t *testing.T) {
	t.Parallel()

	code, out, _ := runCLI(t, Deps{}, "aws", "ec2", "ls", "--help")

	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	flags, rest, _ := strings.Cut(out, "FLAGS")
	own, _, _ := strings.Cut(rest, "TARGET")
	for _, want := range []string{"--name", "--state", "--tag", "--help"} {
		if !strings.Contains(own, want) {
			t.Errorf("FLAGS lacks %s:\n%s", want, own)
		}
	}
	for _, global := range []string{"--timeout", "--verbose", "--yes", "--output", "--profile", "--region"} {
		if strings.Contains(flags+own, global) {
			t.Errorf("FLAGS lists the flag %s of another group:\n%s", global, out)
		}
	}
	if !strings.Contains(out, "TARGET") || !strings.Contains(out, "--profile") || !strings.Contains(out, "--region") {
		t.Errorf("help has no TARGET group with --profile and --region:\n%s", out)
	}
	if !strings.Contains(out, "-o, --timeout, --verbose, --yes. Run ck --help.") {
		t.Errorf("help does not name the global flags:\n%s", out)
	}
}

func TestRootHelpKeepsTheGlobalFlags(t *testing.T) {
	t.Parallel()

	_, out, _ := runCLI(t, Deps{}, "--help")

	for _, want := range []string{"--timeout", "--verbose", "--yes"} {
		if !strings.Contains(out, want) {
			t.Errorf("root help lacks %s:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Run ck --help") {
		t.Errorf("root help points at itself:\n%s", out)
	}
}

func TestHelpOfAMIGAndAnECSCommandHasGroups(t *testing.T) {
	t.Parallel()
	tests := []struct {
		args   []string
		groups []helpGroup
	}{
		{[]string{"aws", "ecs", "--help"}, []helpGroup{
			{"BROWSE", []string{"clusters", "services", "describe", "tasks", "task", "logs"}},
			{"CONNECT", []string{"exec", "port-forward"}},
			{"CHANGE", []string{"use", "stop"}},
		}},
		{[]string{"gcp", "mig", "--help"}, []helpGroup{
			{"BROWSE", []string{"ls", "describe", "instances"}},
			{"CHANGE", []string{"recreate", "restart", "resize"}},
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

func TestHelpOfACloudStartsWithItsBadgeInColor(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{{"aws", "--help"}, {"aws", "ec2", "ls", "--help"}} {
		_, out, _ := runCLI(t, colorDeps(Deps{}, 100), args...)

		first := strings.SplitN(escapeCodes.ReplaceAllString(out, ""), "\n", 2)[0]
		if strings.TrimSpace(first) != "AWS" || !strings.Contains(out, "\x1b[") {
			t.Errorf("%v: first line = %q, want the AWS badge", args, first)
		}
	}
}

func TestHelpOfACloudHasNoBadgeWithoutColor(t *testing.T) {
	t.Parallel()

	_, out, _ := runCLI(t, Deps{}, "aws", "--help")

	if strings.HasPrefix(strings.TrimSpace(out), "AWS") {
		t.Errorf("plain help starts with the badge:\n%s", out)
	}
}

func TestCompletionHelpUsesOurWords(t *testing.T) {
	t.Parallel()

	_, out, _ := runCLI(t, Deps{}, "completion", "--help")

	if strings.Contains(out, "sub-command") {
		t.Errorf("completion help uses the word sub-command:\n%s", out)
	}
}

// TestShellInstallHelpListsTheTargetsInTheOrderOfTheCode guards the help text of
// `ck shell install`. The help lists the startup file targets in the order that
// shellinit tries them, and a change in one place must change the other.
func TestShellInstallHelpListsTheTargetsInTheOrderOfTheCode(t *testing.T) {
	t.Parallel()

	root, _ := newRootCmd(Deps{Deps: app.Deps{Runner: &run.Fake{}}})
	cmd, _, err := root.Find([]string{"shell", "install"})
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Join(strings.Fields(cmd.Long), " ")
	last := -1
	for _, part := range []string{"the file of --rc", "already", "profile of PowerShell", "custom folder of Oh My Zsh", "$ZDOTDIR/.zshrc", "~/.bash_profile", "loads a folder with a glob"} {
		i := strings.Index(long, part)
		if i < 0 {
			t.Fatalf("the help has no %q:\n%s", part, long)
		}
		if i < last {
			t.Errorf("the help names %q out of order:\n%s", part, long)
		}
		last = i
	}
}
