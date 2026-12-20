package awscmd

import (
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// colorWorld makes both streams a color terminal of cols columns.
func colorWorld(w *world, cols int) {
	w.deps.Color, w.deps.ErrColor, w.deps.Progress = true, true, true
	w.deps.Width = func() int { return cols }
}

// railOf runs a command in color and returns stderr without color codes. It
// fails the test when a line is too wide, the first line does not open the rail,
// or the rail does not end.
func railOf(t *testing.T, w *world, cols int, args ...string) string {
	t.Helper()
	colorWorld(w, cols)
	code, _, errOut := w.run(args...)
	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	plain := ansiCode.ReplaceAllString(errOut, "")
	lines := strings.Split(strings.TrimRight(plain, "\n"), "\n")
	for _, l := range lines {
		if n := utf8.RuneCountInString(l); n > cols-1 {
			t.Errorf("width %d: line of %d columns: %q", cols, n, l)
		}
	}
	if !strings.HasPrefix(lines[0], "╭ ") || lines[len(lines)-1] != "╰" {
		t.Errorf("width %d: want the rail from ╭ to ╰, got first %q and last %q", cols, lines[0], lines[len(lines)-1])
	}
	return plain
}

func TestWhoamiShowsTheIdentityBox(t *testing.T) {
	t.Parallel()
	for _, cols := range []int{60, 100, 120} {
		t.Run(strconv.Itoa(cols), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, cfgDevSSO)
			w.env["AWS_PROFILE"] = "dev-sso"
			w.expires = w.now.Add(42 * time.Minute)

			plain := railOf(t, w, cols, "aws", "whoami", "--region", "eu-west-1")

			for _, want := range []string{"AWS  whoami", "✔ Checked the credentials  dev-sso · eu-west-1", "✔ Identity ─", "Time left", "42 min"} {
				if !strings.Contains(plain, want) {
					t.Errorf("rail lacks %q:\n%s", want, plain)
				}
			}
		})
	}
}

func TestLoginHangsTheOutputOfTheToolOnTheRail(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)

	plain := railOf(t, w, 100, "aws", "login", "dev-sso")

	for _, want := range []string{"● Opening the browser to log in with dev-sso", "✔ Logged in with dev-sso"} {
		if !strings.Contains(plain, want) {
			t.Errorf("rail lacks %q:\n%s", want, plain)
		}
	}
	if got := w.logins(); len(got) != 1 {
		t.Errorf("logins = %v, want one", got)
	}
}

func TestSessionLogsInWhenTheCredentialsHaveEnded(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)
	w.expired = true

	plain := railOf(t, w, 100, "aws", "session")

	order := []string{"● Opening the browser to log in with dev-sso", "✔ Logged in with dev-sso", "✔ Checked the credentials  dev-sso", "✔ Session ─"}
	last := -1
	for _, want := range order {
		i := strings.Index(plain, want)
		if i <= last {
			t.Fatalf("want %q after the line before it:\n%s", want, plain)
		}
		last = i
	}
}

func TestLogoutAndRegionLeaveOneDoneLine(t *testing.T) {
	t.Parallel()
	tests := []struct {
		args []string
		want string
	}{
		{[]string{"aws", "logout", "--export"}, "✔ The AWS variables are cleared"},
		{[]string{"aws", "region", "eu-west-1", "--export"}, "✔ The region is now eu-west-1"},
	}
	for _, tt := range tests {
		t.Run(tt.args[1], func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, cfgDevSSO)

			plain := railOf(t, w, 100, tt.args...)

			if !strings.Contains(plain, tt.want) || !strings.Contains(plain, "AWS  "+tt.args[1]) {
				t.Errorf("rail lacks %q or the title:\n%s", tt.want, plain)
			}
		})
	}
}

func TestARegionThatIsNoRegionFailsBeforeTheRailOpens(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)
	colorWorld(w, 100)

	code, _, errOut := w.run("aws", "region", "nowhere")

	if code != 1 || strings.Contains(errOut, "╭") || !strings.Contains(errOut, "not a region name") {
		t.Errorf("code = %d, stderr = %q; want the error alone", code, errOut)
	}
}

func TestSessionPlainFormKeepsTheInfoLines(t *testing.T) {
	t.Parallel()
	w := newWorld(t, cfgDevSSO)

	_, _, errOut := w.run("aws", "session")

	if !strings.Contains(errOut, "Logged in with profile dev-sso.") || strings.Contains(errOut, "╭") {
		t.Errorf("stderr = %q, want the plain Info line and no rail", errOut)
	}
}
