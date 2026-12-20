package awscmd

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// colorECS makes both streams a color terminal of cols columns.
func (e *ecsEnv) colorECS(cols int) {
	e.deps.Color, e.deps.ErrColor, e.deps.Progress = true, true, true
	e.deps.Width = func() int { return cols }
}

// screen runs a command in color. It returns stdout and the stderr rail without
// color codes. It fails the test when a stderr line is wider than the terminal,
// when the first line does not open the rail, or when the rail does not end.
func screen(t *testing.T, e *ecsEnv, cols int, args ...string) (stdout, rail string) {
	t.Helper()
	e.colorECS(cols)
	code, out, errOut := runCLI(t, e.deps, args...)
	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	rail = escapeCodes.ReplaceAllString(errOut, "")
	lines := strings.Split(strings.TrimRight(rail, "\n"), "\n")
	for _, l := range lines {
		if n := utf8.RuneCountInString(l); n > cols-1 {
			t.Errorf("width %d: line of %d columns: %q", cols, n, l)
		}
	}
	if !strings.HasPrefix(lines[0], "╭ ") || !strings.Contains(lines[0], "AWS") {
		t.Errorf("width %d: first line = %q, want the title with the badge", cols, lines[0])
	}
	if !strings.HasPrefix(lines[len(lines)-1], "╰") {
		t.Errorf("width %d: last line = %q, want the end of the rail", cols, lines[len(lines)-1])
	}
	return escapeCodes.ReplaceAllString(out, ""), rail
}

func TestECSClustersShowsAShortRailAndTheTable(t *testing.T) {
	t.Parallel()
	for _, cols := range []int{60, 100, 120} {
		t.Run(strconv.Itoa(cols), func(t *testing.T) {
			t.Parallel()
			e := newECSEnv(t)
			e.ecs.clusters = []string{"my-cluster", "other"}

			out, rail := screen(t, e, cols, "aws", "ecs", "clusters", "--region", "us-east-1")

			if !strings.Contains(rail, "✔ Found 2 clusters in default · ") {
				t.Errorf("rail lacks the count and the place:\n%s", rail)
			}
			if !strings.HasPrefix(out, "CLUSTER") || !strings.Contains(out, "other") {
				t.Errorf("stdout = %q, want the table after the rail", out)
			}
		})
	}
}

func TestECSClustersWithNoRowSaysSoAndPrintsNoTable(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	e.ecs.clusters = nil

	out, rail := screen(t, e, 100, "aws", "ecs", "clusters")

	if !strings.Contains(rail, "▲ No clusters in default · ") || out != "" {
		t.Errorf("rail = %q, stdout = %q; want the warning and no table", rail, out)
	}
}

func TestECSDescribeShowsTheServiceInABox(t *testing.T) {
	t.Parallel()
	for _, cols := range []int{60, 100, 120} {
		t.Run(strconv.Itoa(cols), func(t *testing.T) {
			t.Parallel()
			e := newECSEnv(t)
			e.save(t, "default", "my-cluster", "web")

			out, rail := screen(t, e, cols, "aws", "ecs", "describe")

			for _, want := range []string{
				"✔ Using cluster my-cluster, service web (saved context)",
				"✔ Found the service web",
				"✔ Service web ─",
				"Running",
				"2 of 3",
				"Exec",
			} {
				if !strings.Contains(rail, want) {
					t.Errorf("rail lacks %q:\n%s", want, rail)
				}
			}
			if out != "" {
				t.Errorf("stdout = %q, want nothing: a terminal sees the record once", out)
			}
		})
	}
}

func TestECSDescribeInAPipeGetsTheTableOnStdout(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	e.save(t, "default", "my-cluster", "web")
	e.deps.ErrColor, e.deps.Progress, e.deps.Width = true, true, func() int { return 100 } // only stderr is a terminal

	code, out, errOut := runCLI(t, e.deps, "aws", "ecs", "describe")

	if code != 0 || !strings.HasPrefix(out, "SERVICE") || !strings.Contains(escapeCodes.ReplaceAllString(errOut, ""), "✔ Service web ─") {
		t.Errorf("code = %d, stdout = %q, stderr = %q; want the table on stdout and the box on stderr", code, out, errOut)
	}
}

func TestECSExecEndsTheRailBeforeTheTool(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	e.save(t, "default", "my-cluster", "web")

	_, rail := screen(t, e, 100, "aws", "ecs", "exec")

	for _, want := range []string{"✔ Checked ECS Exec on the task t1, container app", "╰ ● Running bash in app. Type exit to leave."} {
		if !strings.Contains(rail, want) {
			t.Errorf("rail lacks %q:\n%s", want, rail)
		}
	}
	if calls := awsCalls(e.runner); len(calls) != 1 {
		t.Errorf("tool calls = %v, want the one call of the session", calls)
	}
}

func TestECSStopLeavesADoneLine(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	e.save(t, "default", "my-cluster", "web")
	e.deps.Answer = nil

	_, rail := screen(t, e, 100, "aws", "ecs", "stop", "--yes")

	for _, want := range []string{"(--yes)", "✔ Asked ECS to stop task t1"} {
		if !strings.Contains(rail, want) {
			t.Errorf("rail lacks %q:\n%s", want, rail)
		}
	}
}

func TestECSErrorClosesTheRail(t *testing.T) {
	t.Parallel()
	e := newECSEnv(t)
	e.ecs.clusters = nil
	e.colorECS(100)

	code, _, errOut := runCLI(t, e.deps, "aws", "ecs", "describe")

	plain := escapeCodes.ReplaceAllString(errOut, "")
	if code != 1 || !strings.Contains(plain, "╰\n") || !strings.Contains(plain, "ERROR  no cluster found") || !strings.Contains(plain, "try  ck aws ecs clusters") {
		t.Errorf("code = %d, stderr:\n%s", code, plain)
	}
}
