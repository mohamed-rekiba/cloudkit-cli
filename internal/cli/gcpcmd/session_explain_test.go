package gcpcmd

import (
	"strings"
	"testing"
)

func TestGCPSessionExplainPrintsTheActivateAndTheLoginAndRunsThemNot(t *testing.T) {
	t.Parallel()
	w := newGCPWorld(t, gcpConfig("dev", true, "me@example.com", "my-project", "", ""))
	w.valid = false

	code, out, errOut := w.run("gcp", "session", "dev", "--explain")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if want := "gcloud config configurations activate dev\ngcloud auth login\n"; out != want {
		t.Errorf("stdout = %q, want %q", out, want)
	}
	want := "would set CLOUDSDK_ACTIVE_CONFIG_NAME=dev, GCLOUD_ACTIVE_CONFIG=dev, GCLOUD_ACCOUNT=me@example.com, GCLOUD_PROJECT=my-project in this terminal"
	if !strings.Contains(errOut, want) {
		t.Errorf("stderr = %q, want %q", errOut, want)
	}
	if len(w.logins) != 0 {
		t.Errorf("logins = %v, want none", w.logins)
	}
	for _, c := range w.r.Calls() {
		if strings.Contains(strings.Join(c.Args, " "), "activate") {
			t.Errorf("ran %v, want no activate", c)
		}
	}
}

func TestGCPSwitchExplainChecksNoLogin(t *testing.T) {
	t.Parallel()
	w := newGCPWorld(t, gcpConfig("dev", true, "me@example.com", "my-project", "", ""))
	w.valid = false

	code, out, errOut := w.run("gcp", "switch", "dev", "--explain")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	if want := "gcloud config configurations activate dev\n"; out != want {
		t.Errorf("stdout = %q, want %q", out, want)
	}
	if len(w.tokens) != 0 {
		t.Errorf("tokens = %v, want no check", w.tokens)
	}
}

func TestGCPExplainWithExportFails(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{"gcp", "session", "dev", "--explain", "--export"},
		{"gcp", "logout", "--explain", "--export"},
	} {
		t.Run(args[1], func(t *testing.T) {
			t.Parallel()
			w := newGCPWorld(t, gcpConfig("dev", true, "me@example.com", "my-project", "", ""))

			code, out, errOut := w.run(args...)

			if code == 0 || !strings.Contains(errOut, "--explain and --export do not work together") || out != "" {
				t.Errorf("code = %d, stdout = %q, stderr = %q; want the error and no shell code", code, out, errOut)
			}
		})
	}
}

func TestGCPLogoutExplainNamesTheVariables(t *testing.T) {
	t.Parallel()
	w := newGCPWorld(t)

	code, _, errOut := w.run("gcp", "logout", "--explain")

	want := "would clear CLOUDSDK_ACTIVE_CONFIG_NAME, GCLOUD_ACTIVE_CONFIG, GCLOUD_ACCOUNT, GCLOUD_PROJECT in this terminal"
	if code != 0 || !strings.Contains(errOut, want) || strings.Contains(errOut, "The shell is unchanged") {
		t.Errorf("code = %d, stderr = %q; want %q only", code, errOut, want)
	}
}
