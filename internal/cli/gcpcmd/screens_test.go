package gcpcmd

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app/apptest"
)

// railDeps makes the deps a terminal with color on both streams.
func railDeps(d Deps, cols int) Deps {
	d = apptest.ColorDeps(d, cols)
	d.ErrColor = true
	d.Terminal = true
	return d
}

func plain(s string) string { return apptest.EscapeCodes.ReplaceAllString(s, "") }

func wantLines(t *testing.T, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("the screen has no %q:\n%s", w, text)
		}
	}
}

func TestMIGListDrawsAShortRailAndKeepsTheTableOnStdout(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{migList, gcloudOut(jsonList(regionalGroup, zonalGroup))})
	e.deps = railDeps(e.deps, 100)

	code, out, errOut := runCLI(t, e.deps, "gcp", "mig", "ls", "--project", "my-project")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	text := plain(errOut)
	wantLines(t, text, "╭", "GCP", "mig ls", "✔ Found 2 groups · my-project")
	if !strings.HasSuffix(strings.TrimSpace(text), "╰") {
		t.Errorf("the rail does not end:\n%s", text)
	}
	wantLines(t, plain(out), "NAME", "web-mig", "batch-mig")
}

func TestMIGListWithNoGroupSaysSoAndPrintsNoTable(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{migList, gcloudOut("[]")})
	e.deps = railDeps(e.deps, 100)

	code, out, errOut := runCLI(t, e.deps, "gcp", "mig", "ls", "--project", "my-project")

	if code != 0 || out != "" {
		t.Fatalf("code = %d, stdout = %q\n%s", code, out, errOut)
	}
	wantLines(t, plain(errOut), "▲ No groups in my-project")
}

func TestMIGDescribeShowsTheGroupAsOneBox(t *testing.T) {
	t.Parallel()
	for _, cols := range []int{60, 100, 120} {
		e := newGCPEnv(t, route{migList, gcloudOut(jsonList(regionalGroup))}, route{"compute instance-groups managed describe", gcloudOut(regionalGroup)})
		e.deps = railDeps(e.deps, cols)

		code, out, errOut := runCLI(t, e.deps, "gcp", "mig", "describe", "web-mig")

		if code != 0 {
			t.Fatalf("code = %d\n%s", code, errOut)
		}
		text := plain(errOut)
		wantLines(t, text, "✔ Found web-mig  us-central1", "✔ Group web-mig", "Target size", "web-v2", "╯")
		for _, l := range strings.Split(text, "\n") {
			if w := utf8.RuneCountInString(l); w > cols {
				t.Errorf("width %d: line %q has %d columns", cols, l, w)
			}
		}
		if out != "" {
			t.Errorf("width %d: stdout = %q, want nothing: the box shows the record once", cols, out)
		}
	}
}

func TestMIGDescribeOnARailWithAPipeKeepsTheTableOnStdout(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{"compute instance-groups managed describe", gcloudOut(regionalGroup)})
	e.deps = railDeps(e.deps, 100)
	e.deps.Color = false

	code, out, errOut := runCLI(t, e.deps, "gcp", "mig", "describe", "web-mig", "--region", "us-central1")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	wantLines(t, out, "NAME", "web-mig", "TARGET SIZE")
}

func TestMIGResizeAsksWithTheSizesAndTheWaitLeavesOneDoneLine(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t,
		route{migList, gcloudOut(jsonList(regionalGroup))},
		route{"compute instance-groups managed", gcloudOut("")},
	)
	e.deps = railDeps(e.deps, 100)
	var asked []string
	e.deps.Answer = func(_ context.Context, q string) (bool, error) {
		asked = append(asked, q)
		return true, nil
	}

	code, out, errOut := runCLI(t, e.deps, "gcp", "mig", "resize", "web-mig", "5", "--wait")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if len(asked) != 1 || asked[0] != "Resize web-mig (regional us-central1) from 3 to 5 instances?" {
		t.Errorf("questions = %q", asked)
	}
	wantLines(t, plain(errOut), "✔ Resize web-mig (regional us-central1) from 3 to 5 instances? Yes", "✔ Resized web-mig  3 → 5 instances, stable")
	if out != "" {
		t.Errorf("stdout = %q, want nothing in a terminal", out)
	}
}

func TestMIGRecreateAnsweredNoEndsTheRailAndChangesNothing(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{migList, gcloudOut(jsonList(regionalGroup))}, route{"compute instance-groups managed", gcloudOut("")})
	e.deps = railDeps(e.deps, 100)
	e.deps.Answer = func(context.Context, string) (bool, error) { return false, nil }

	code, _, errOut := runCLI(t, e.deps, "gcp", "mig", "recreate", "web-mig")

	if code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	wantLines(t, plain(errOut), "Recreate 3 instances of web-mig (regional us-central1)?", "╰ ▲ stopped: you answered no")
	if got := e.calls(); len(got) != 1 {
		t.Errorf("calls = %q, want the lookup only", got)
	}
}

func TestMIGFailureClosesTheRailBeforeTheError(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{migList, gcloudOut("[]")})
	e.deps = railDeps(e.deps, 100)

	code, _, errOut := runCLI(t, e.deps, "gcp", "mig", "describe", "web-mig")

	if code != 1 {
		t.Fatalf("code = %d", code)
	}
	text := plain(errOut)
	end, msg := strings.Index(text, "╰"), strings.Index(text, `no group named "web-mig"`)
	if end < 0 || msg < end {
		t.Errorf("want the end of the rail, then the error:\n%s", text)
	}
	if strings.Contains(text, "Found") {
		t.Errorf("a failed lookup left a done line:\n%s", text)
	}
}

func TestMIGPickListShowsOneRowForEachGroupAndNeedsAHeader(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t, route{migList, gcloudOut(jsonList(regionalGroup, zonalGroup))}, route{"compute instance-groups managed describe", gcloudOut(zonalGroup)})
	e.deps = apptest.ColorDeps(e.deps, 100)
	e.deps.Terminal = true
	var rows []string
	e.deps.Select = func(_ context.Context, _ string, options []string) (int, error) {
		rows = options
		return 0, nil
	}
	code, _, errOut := runCLI(t, e.deps, "gcp", "mig", "describe")
	if code != 0 {
		t.Fatalf("code = %d, calls = %q\n%s", code, e.calls(), errOut)
	}
	if len(rows) != 2 {
		t.Errorf("rows = %q, want one for each group", rows)
	}
}

func TestGCPSessionOnTheRail(t *testing.T) {
	t.Parallel()
	w := newGCPWorld(t, gcpConfig("dev", true, "me@example.com", "my-project", "us-central1", "us-central1-a"))
	w.deps = railDeps(w.deps, 100)

	code, out, errOut := w.run("gcp", "session")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	text := plain(errOut)
	wantLines(t, text, "session", "✔ Using the only configuration: dev", "✔ Activated dev", "✔ Checked the credentials  my-project", "✔ Session", "Account", "me@example.com", "Zone")
	if out != "" {
		t.Errorf("stdout = %q, want nothing in a terminal", out)
	}
}

func TestGCPSessionEndsTheRailBeforeTheLoginAndOpensANewOne(t *testing.T) {
	t.Parallel()
	w := newGCPWorld(t, gcpConfig("dev", true, "", "my-project", "", ""))
	w.valid = false
	w.afterLogin = []string{gcpConfig("dev", true, "me@example.com", "my-project", "", "")}
	w.deps = railDeps(w.deps, 100)

	code, _, errOut := w.run("gcp", "session")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	text := plain(errOut)
	if strings.Count(text, "╭") != 2 || strings.Count(text, "╰") != 2 {
		t.Errorf("want two rails around the login:\n%s", text)
	}
	if len(w.logins) != 1 {
		t.Errorf("logins = %d, want 1", len(w.logins))
	}
}

func TestGCPSessionWithAnExpiredTokenAndNoTerminalHintsTheLogin(t *testing.T) {
	t.Parallel()
	w := newGCPWorld(t, gcpConfig("dev", true, "me@example.com", "p", "", ""))
	w.valid = false

	code, _, errOut := w.run("gcp", "session")

	if code != 1 || !strings.Contains(errOut, "try: gcloud auth login") {
		t.Errorf("code = %d, stderr = %q; want the hint", code, errOut)
	}
}

func TestGCPLogoutOnTheRail(t *testing.T) {
	t.Parallel()
	w := newGCPWorld(t)
	w.inTerminal("4242")
	w.deps = railDeps(w.deps, 100)

	code, _, errOut := w.run("gcp", "logout")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	wantLines(t, plain(errOut), "logout", "✔ The gcloud variables are cleared", "╰")
}

func TestCompleteProjectAndZoneFlags(t *testing.T) {
	t.Parallel()
	e := newGCPEnv(t,
		route{"projects list", gcloudOut(`[{"projectId":"my-project","name":"My Project"},{"projectId":"other-project","name":"Other"}]`)},
		route{"compute zones list", gcloudOut(`[{"name":"us-central1-a","region":"https://x/regions/us-central1","status":"UP"},{"name":"europe-west1-b","region":"https://x/regions/europe-west1","status":"UP"}]`)},
	)

	got, directive, _ := complete(t, e.deps, "gcp", "mig", "ls", "--project", "my")
	assertValues(t, got, "my-project")
	if directive != noFileComp {
		t.Errorf("directive = %q, want %q", directive, noFileComp)
	}
	got, _, _ = complete(t, e.deps, "gcp", "mig", "ls", "--zone", "us")
	assertValues(t, got, "us-central1-a")
}
