package cli

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/mohamed-rekiba/cloudkit-cli/internal/app"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/app/apptest"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/cloud/aws"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/doctor"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/run"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/shellinit"
	"github.com/mohamed-rekiba/cloudkit-cli/internal/ui"
)

// fakeByPrefix answers a call with the output of the first prefix that starts
// its command line. A call that matches no prefix succeeds and prints nothing.
func fakeByPrefix(results map[string]run.Result, missing ...string) *run.Fake {
	return &run.Fake{
		Missing: missing,
		Handle: func(_ context.Context, c run.Cmd) run.Result {
			line := c.String()
			best := ""
			for prefix := range results {
				if strings.HasPrefix(line, prefix) && len(prefix) > len(best) {
					best = prefix
				}
			}
			if best == "" {
				return run.Result{}
			}
			return results[best]
		},
	}
}

// doctorDeps builds deps around r and gives valid AWS credentials.
func doctorDeps(r *run.Fake) Deps {
	return Deps{Deps: app.Deps{Runner: r},
		Clouds: withAWS(func(context.Context, aws.Target) (*aws.API, error) {
			return &aws.API{STS: okSTS{}, EC2: &fakeEC2{}}, nil
		}),
	}
}

const awsV2 = "aws-cli/2.31.4 Python/3.13.7 Darwin/25.6.0 source/arm64\n"

func TestDoctorPassesWhenEveryToolIsInstalled(t *testing.T) {
	t.Parallel()
	deps := doctorDeps(fakeByPrefix(map[string]run.Result{"aws --version": {Stdout: awsV2}}))

	code, out, errOut := runCLI(t, deps, "doctor")

	if code != 0 {
		t.Fatalf("code = %d, want 0\n%s%s", code, out, errOut)
	}
	for _, tool := range []string{"aws", "gcloud", "ssh", "rsync", "session-manager-plugin"} {
		if !strings.Contains(out, tool) {
			t.Errorf("output does not name %s:\n%s", tool, out)
		}
	}
}

func TestDoctorFailsForEachMissingTool(t *testing.T) {
	t.Parallel()
	for _, tool := range []run.Tool{run.AWS, run.GCloud, run.SSH, run.Rsync, run.SessionManagerPlugin} {
		t.Run(tool.Name, func(t *testing.T) {
			t.Parallel()
			deps := doctorDeps(fakeByPrefix(map[string]run.Result{"aws --version": {Stdout: awsV2}}, tool.Name))

			code, out, _ := runCLI(t, deps, "doctor")

			if code != 1 {
				t.Errorf("code = %d, want 1", code)
			}
			if !strings.Contains(out, tool.Hint) {
				t.Errorf("output does not give the install hint for %s:\n%s", tool.Name, out)
			}
		})
	}
}

func TestDoctorFailsForAWSCLIVersionOne(t *testing.T) {
	t.Parallel()
	// The AWS CLI v1 prints its version on stderr, not stdout.
	deps := doctorDeps(fakeByPrefix(map[string]run.Result{"aws --version": {Stderr: "aws-cli/1.18.69 Python/2.7.18 Linux/5.4 botocore/1.16.19\n"}}))

	code, out, _ := runCLI(t, deps, "doctor")

	if code != 1 || !strings.Contains(out, "AWS CLI v2") {
		t.Errorf("code = %d; want 1 and a message that asks for AWS CLI v2:\n%s", code, out)
	}
}

const defaultsForTunnel = "host ec2-tunnel\nuser me\nhostname ec2-tunnel\nport 22\nidentityfile ~/.ssh/id_rsa\nidentityfile ~/.ssh/id_ed25519\n"

func TestDoctorHostChecksEachField(t *testing.T) {
	t.Parallel()
	full := map[string]string{
		"user":          "user ec2-user",
		"hostname":      "hostname i-0123456789abcdef0",
		"identityfile":  "identityfile ~/.ssh/cloudkit_key",
		"proxycommand":  `proxycommand sh -c "aws ssm start-session --target %h --document-name AWS-StartSSHSession --parameters 'portNumber=%p' --region us-east-1 --profile my-profile"`,
		"remoteforward": "remoteforward [0.0.0.0]:8080 [localhost]:8080",
	}
	tests := []struct {
		missing  string
		wantCode int
		wantText string
	}{
		{"", 0, "ok"},
		{"hostname", 1, "HostName"},
		{"user", 1, "User"},
		{"identityfile", 1, "IdentityFile"},
		{"proxycommand", 1, "ProxyCommand"},
		{"remoteforward", 0, "RemoteForward"}, // a warning: sync needs no forward
	}
	for _, tt := range tests {
		t.Run("without "+tt.missing, func(t *testing.T) {
			t.Parallel()
			var lines []string
			for key, line := range full {
				if key != tt.missing {
					lines = append(lines, line)
				}
			}
			entry := "host ec2-tunnel\nport 22\n" + strings.Join(lines, "\n") + "\n"
			if tt.missing == "hostname" {
				entry += "hostname ec2-tunnel\n"
			}
			if tt.missing == "user" {
				entry += "user me\n"
			}
			if tt.missing == "identityfile" {
				entry += "identityfile ~/.ssh/id_rsa\nidentityfile ~/.ssh/id_ed25519\n"
			}
			deps := doctorDeps(fakeByPrefix(map[string]run.Result{
				"aws --version":             {Stdout: awsV2},
				"ssh -G ec2-tunnel":         {Stdout: entry},
				"ssh -G -F none ec2-tunnel": {Stdout: defaultsForTunnel},
			}))

			code, out, errOut := runCLI(t, deps, "doctor", "--host", "ec2-tunnel")

			if code != tt.wantCode {
				t.Errorf("code = %d, want %d\n%s%s", code, tt.wantCode, out, errOut)
			}
			if !strings.Contains(out, tt.wantText) {
				t.Errorf("output does not contain %q:\n%s", tt.wantText, out)
			}
		})
	}
}

func TestDoctorHostWithNoEntryFails(t *testing.T) {
	t.Parallel()
	deps := doctorDeps(fakeByPrefix(map[string]run.Result{
		"aws --version":         {Stdout: awsV2},
		"ssh -G nohost":         {Stdout: "host nohost\nuser me\nhostname nohost\n"},
		"ssh -G -F none nohost": {Stdout: "host nohost\nuser me\nhostname nohost\n"},
	}))

	code, out, _ := runCLI(t, deps, "doctor", "--host", "nohost")

	if code != 1 || !strings.Contains(out, "no entry") {
		t.Errorf("code = %d; want 1 and 'no entry':\n%s", code, out)
	}
}

func TestDoctorRemoteChecksRsyncOnTheInstance(t *testing.T) {
	t.Parallel()
	entry := "host ec2-sync\nuser ec2-user\nhostname i-0123456789abcdef0\nidentityfile ~/.ssh/k\nproxycommand aws ssm start-session --target %h --profile p\n"
	deps := doctorDeps(fakeByPrefix(map[string]run.Result{
		"aws --version":           {Stdout: awsV2},
		"ssh -G ec2-sync":         {Stdout: entry},
		"ssh -G -F none ec2-sync": {Stdout: defaultsForTunnel},
		"ssh -o BatchMode=yes":    {Code: 127},
	}))

	code, out, _ := runCLI(t, deps, "doctor", "--host", "ec2-sync", "--remote")

	if code != 1 || !strings.Contains(out, "rsync is not on the instance") {
		t.Errorf("code = %d; want 1 and the remote rsync failure:\n%s", code, out)
	}
}

func TestDoctorJSON(t *testing.T) {
	t.Parallel()
	deps := doctorDeps(fakeByPrefix(map[string]run.Result{"aws --version": {Stdout: awsV2}}, "gcloud"))

	code, out, _ := runCLI(t, deps, "doctor", "-o", "json")

	if code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	var checks []struct {
		Check  string `json:"check"`
		Result string `json:"result"`
		Detail string `json:"detail"`
	}
	if err := json.Unmarshal([]byte(out), &checks); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	var failed []string
	for _, c := range checks {
		if c.Result == "fail" {
			failed = append(failed, c.Check)
		}
	}
	if strings.Join(failed, ",") != "gcloud" {
		t.Errorf("failed checks = %v, want gcloud", failed)
	}
}

func TestDoctorWarnsForInvalidAWSCredentials(t *testing.T) {
	t.Parallel()
	deps := doctorDeps(fakeByPrefix(map[string]run.Result{"aws --version": {Stdout: awsV2}}))
	deps.Clouds = withAWS(func(context.Context, aws.Target) (*aws.API, error) { return &aws.API{STS: badSTS{}}, nil })

	code, out, _ := runCLI(t, deps, "doctor")

	// With no --host, one cloud may be all that the user works in: the missing login is a warning, not a failure.
	if code != 0 || !strings.Contains(out, "warn") || !strings.Contains(out, "ck aws login") {
		t.Errorf("code = %d; want 0 and a warning with the fix:\n%s", code, out)
	}
}

func TestDoctorChecksGCPCredentialsWithoutAHost(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		token   run.Result
		missing []string
		want    ui.Result // the result of the GCP credentials row; empty means no row
		code    int
	}{
		{"valid token", run.Result{Stdout: "token\n"}, nil, ui.ResultOK, 0},
		// A user of AWS alone has no use for the GCP token: a bad one warns and does not fail.
		{"failed token", run.Result{Code: 1, Stderr: "Reauthentication required"}, nil, ui.ResultWarn, 0},
		{"no gcloud", run.Result{}, []string{"gcloud"}, "", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := fakeByPrefix(map[string]run.Result{
				"aws --version":                  {Stdout: awsV2},
				"gcloud auth print-access-token": tt.token,
			}, tt.missing...)
			deps := doctorDeps(r)

			code, out, _ := runCLI(t, deps, "doctor", "-o", "json")

			if code != tt.code {
				t.Errorf("code = %d, want %d\n%s", code, tt.code, out)
			}
			var checks []doctor.Check
			if err := json.Unmarshal([]byte(out), &checks); err != nil {
				t.Fatalf("stdout is not JSON: %v\n%s", err, out)
			}
			var got ui.Result
			for _, c := range checks {
				if c.Check == "GCP credentials" {
					got = c.Result
					if tt.want == ui.ResultWarn && !strings.Contains(c.Detail, "gcloud auth login") {
						t.Errorf("detail = %q, want the login fix", c.Detail)
					}
				}
			}
			if got != tt.want {
				t.Errorf("GCP credentials result = %q, want %q", got, tt.want)
			}
			// doctor only reports a login. It must never start one.
			for _, c := range r.Calls() {
				if c.Name == "gcloud" && len(c.Args) > 1 && c.Args[1] == "login" {
					t.Errorf("doctor ran gcloud auth login")
				}
			}
			ran := false
			for _, line := range runCalls(r) {
				if line == "gcloud auth print-access-token" {
					ran = true
				}
			}
			if ran != (tt.want != "") {
				t.Errorf("print-access-token ran = %v, want %v", ran, tt.want != "")
			}
		})
	}
}

func runCalls(r *run.Fake) []string {
	var out []string
	for _, c := range r.Calls() {
		out = append(out, c.String())
	}
	return out
}

func TestDoctorHostFailsForInvalidCredentialsOfTheEntry(t *testing.T) {
	t.Parallel()
	var seen []aws.Target
	entry := "host ec2-sync\nuser ec2-user\nhostname i-0123456789abcdef0\nidentityfile ~/.ssh/k\nproxycommand aws ssm start-session --target %h --region us-east-1 --profile my-profile\n"
	deps := doctorDeps(fakeByPrefix(map[string]run.Result{
		"aws --version":           {Stdout: awsV2},
		"ssh -G ec2-sync":         {Stdout: entry},
		"ssh -G -F none ec2-sync": {Stdout: defaultsForTunnel},
	}))
	deps.Clouds = withAWS(func(_ context.Context, t aws.Target) (*aws.API, error) {
		seen = append(seen, t)
		return &aws.API{STS: badSTS{}}, nil
	})

	code, out, _ := runCLI(t, deps, "doctor", "--host", "ec2-sync")

	if code != 1 || !strings.Contains(out, "ck aws login my-profile") {
		t.Errorf("code = %d; want 1 and the login fix for the profile of the entry:\n%s", code, out)
	}
	if len(seen) != 1 || seen[0] != (aws.Target{Profile: "my-profile", Region: "us-east-1"}) {
		t.Errorf("targets = %+v, want the target of the ProxyCommand", seen)
	}
}

// pathRunner is a fake runner whose LookPath returns ckPath for ck.
// An empty ckPath means that ck is not on PATH.
type pathRunner struct {
	*run.Fake
	ckPath string
}

func (p pathRunner) LookPath(name string) (string, error) {
	if name != "ck" {
		return p.Fake.LookPath(name)
	}
	if p.ckPath == "" {
		return "", &exec.Error{Name: name, Err: exec.ErrNotFound}
	}
	return p.ckPath, nil
}

// pathCheckRow runs doctor as the binary at running, with ck on PATH at found,
// and returns the row of the ck check.
func pathCheckRow(t *testing.T, running, found string) doctor.Check {
	t.Helper()
	r := pathRunner{Fake: fakeByPrefix(map[string]run.Result{"aws --version": {Stdout: awsV2}}), ckPath: found}
	deps := doctorDeps(nil)
	deps.Runner = r
	deps.Executable = func() (string, error) { return running, nil }

	code, out, errOut := runCLI(t, deps, "-o", "json", "doctor")

	if code != 0 {
		t.Fatalf("code = %d, want 0 (a warning is not a failure)\n%s%s", code, out, errOut)
	}
	var rows []doctor.Check
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatal(err)
	}
	for _, c := range rows {
		if c.Check == "ck on PATH" {
			return c
		}
	}
	t.Fatalf("no ck on PATH row in:\n%s", out)
	return doctor.Check{}
}

func newBinary(t *testing.T, dir, name string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("ck"), 0o755); err != nil { //nolint:gosec // the test binary must be executable
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(p) // the temp folder can be a link
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

func TestDoctorPathCheckPassesForOneCk(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	exe := newBinary(t, dir, "ck")
	link := filepath.Join(t.TempDir(), "ck")
	if err := os.Symlink(exe, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("a symlink needs a privilege on Windows: %v", err)
		}
		t.Fatal(err)
	}

	row := pathCheckRow(t, exe, link) // a link to the running binary is fine

	if row.Result != ui.ResultOK {
		t.Errorf("row = %+v, want ok", row)
	}
}

func TestDoctorPathCheckWarnsForTwoCks(t *testing.T) {
	t.Parallel()
	running := newBinary(t, t.TempDir(), "ck")
	other := newBinary(t, t.TempDir(), "ck")

	row := pathCheckRow(t, running, other)

	if row.Result != ui.ResultWarn {
		t.Fatalf("row = %+v, want warn", row)
	}
	for _, p := range []string{running, other} {
		if !strings.Contains(row.Detail, p) {
			t.Errorf("detail %q does not name %s", row.Detail, p)
		}
	}
}

func TestDoctorPathCheckWarnsForNoCk(t *testing.T) {
	t.Parallel()
	running := newBinary(t, t.TempDir(), "ck")

	row := pathCheckRow(t, running, "")

	if row.Result != ui.ResultWarn || !strings.Contains(row.Detail, "Add the folder of "+running) {
		t.Errorf("row = %+v, want a warning that says to add the folder", row)
	}
}

// ec2HostDeps builds deps with one valid host entry, ec2-tunnel.
func ec2HostDeps() Deps {
	entry := "host ec2-tunnel\nuser tunnel\nhostname i-0123456789abcdef0\nidentityfile ~/.ssh/cloudkit/ec2-tunnel\n" +
		"remoteforward 0.0.0.0:8080 localhost:8080\n" +
		"proxycommand ck aws ec2 proxy %h %p --user %r --key ~/.ssh/cloudkit/ec2-tunnel.pub --profile my-profile --region us-east-1\n"
	return doctorDeps(fakeByPrefix(map[string]run.Result{
		"aws --version":             {Stdout: awsV2},
		"ssh -G ec2-tunnel":         {Stdout: entry},
		"ssh -G -F none ec2-tunnel": {Stdout: defaultsForTunnel},
	}))
}

func TestDoctorHostAcceptsTheProxyCommandOfCk(t *testing.T) {
	t.Parallel()
	var seen []aws.Target
	entry := "host ec2-tunnel\nuser tunnel\nhostname i-0123456789abcdef0\nidentityfile ~/.ssh/cloudkit/ec2-tunnel\n" +
		"remoteforward 0.0.0.0:8080 localhost:8080\n" +
		"proxycommand ck aws ec2 proxy %h %p --user %r --key ~/.ssh/cloudkit/ec2-tunnel.pub --profile my-profile --region us-east-1\n"
	deps := doctorDeps(fakeByPrefix(map[string]run.Result{
		"aws --version":             {Stdout: awsV2},
		"ssh -G ec2-tunnel":         {Stdout: entry},
		"ssh -G -F none ec2-tunnel": {Stdout: defaultsForTunnel},
	}))
	deps.Clouds = withAWS(func(_ context.Context, t aws.Target) (*aws.API, error) {
		seen = append(seen, t)
		return &aws.API{STS: okSTS{}}, nil
	})

	code, out, errOut := runCLI(t, deps, "doctor", "--host", "ec2-tunnel")

	if code != 0 {
		t.Fatalf("code = %d, want 0\n%s%s", code, out, errOut)
	}
	if !strings.Contains(out, "AWS SSM") {
		t.Errorf("the ProxyCommand row does not say AWS SSM:\n%s", out)
	}
	if len(seen) != 1 || seen[0] != (aws.Target{Profile: "my-profile", Region: "us-east-1"}) {
		t.Errorf("targets = %+v, want the target of the ProxyCommand", seen)
	}
}

func TestDoctorHostChecksTheInstanceIDOfAnEntryWithCk(t *testing.T) {
	t.Parallel()
	entry := "host ec2-tunnel\nuser tunnel\nhostname web-1\nidentityfile ~/.ssh/k\nproxycommand ck aws ec2 proxy %h %p --user %r --key k.pub\n"
	deps := doctorDeps(fakeByPrefix(map[string]run.Result{
		"aws --version":             {Stdout: awsV2},
		"ssh -G ec2-tunnel":         {Stdout: entry},
		"ssh -G -F none ec2-tunnel": {Stdout: defaultsForTunnel},
	}))

	code, out, _ := runCLI(t, deps, "doctor", "--host", "ec2-tunnel")

	if code != 1 || !strings.Contains(out, "is not an instance ID") {
		t.Errorf("code = %d; want 1 and the HostName failure:\n%s", code, out)
	}
}

func TestDoctorWritesAStepListToStdoutWithAMarkOnEachLine(t *testing.T) {
	t.Parallel()
	deps := doctorDeps(fakeByPrefix(map[string]run.Result{"aws --version": {Stdout: awsV2}}, "gcloud"))

	code, out, _ := runCLI(t, deps, "doctor")

	if code != 1 {
		t.Errorf("code = %d, want 1 for a failed check", code)
	}
	var marks []string
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		marks = append(marks, strings.Fields(l)[0])
	}
	for _, m := range marks {
		if m != "ok" && m != "warn" && m != "fail" {
			t.Errorf("a line starts with %q, want ok, warn, or fail:\n%s", m, out)
		}
	}
	if !strings.Contains(out, "fail  gcloud                  not installed") || strings.Contains(out, "CHECK") {
		t.Errorf("stdout is not a step list:\n%s", out)
	}
}

const gcloudReauth = "ERROR: There was a problem refreshing your current auth tokens: Reauthentication failed.\nPlease run:\n\n  $ gcloud auth login\n\nto obtain new credentials.\n"

// badTokenDeps builds deps where aws works and the gcloud token check fails
// with a long, multi-line error.
func badTokenDeps() Deps {
	return doctorDeps(fakeByPrefix(map[string]run.Result{
		"aws --version":                  {Stdout: awsV2},
		"gcloud auth print-access-token": {Code: 1, Stderr: gcloudReauth},
	}))
}

// withShell gives deps a temp HOME and zsh. With loaded set, it also installs the
// shell file and sets the CK_SHELL variables, so the shell rows of doctor pass.
func withShell(t *testing.T, deps Deps, loaded bool) Deps {
	t.Helper()
	home := t.TempDir()
	env := map[string]string{"HOME": home, "SHELL": "/bin/zsh", "XDG_CONFIG_HOME": filepath.Join(home, ".config")}
	deps.GOOS = "linux"
	deps.Build.Version = "1.2.3"
	deps.Getenv = func(k string) string { return env[k] }
	if loaded {
		senv := shellinit.Env{GOOS: "linux", Getenv: deps.Getenv}
		if _, err := shellinit.Install(t.Context(), senv, "zsh", shellinit.InstallOptions{Version: "1.2.3"}); err != nil {
			t.Fatal(err)
		}
		env["CK_SHELL"], env["CK_SHELL_VERSION"], env["CK_SHELL_COMPLETION"], env["CK_SHELL_PID"] = "zsh", "1.2.3", "1", "4242"
	}
	return deps
}

func TestDoctorDrawsTheRailInATerminal(t *testing.T) {
	t.Parallel()
	for _, cols := range []int{60, 100, 120} {
		deps := terminalDeps(withShell(t, badTokenDeps(), true), cols)

		code, out, errOut := runCLI(t, deps, "doctor")

		if code != 0 || out != "" {
			t.Fatalf("cols %d: code = %d, want 0 for a warning, and nothing on stdout\nstdout: %q\nstderr: %s", cols, code, out, errOut)
		}
		text := ansiCode.ReplaceAllString(errOut, "")
		for _, want := range []string{"╭ doctor\n│\n", "│ TOOLS\n", "│ CLOUDS\n", "│ SHELL\n", "│ ✔  AWS  signed in", "│ ▲  GCP  not signed in", "→ gcloud auth login", "│ ✔ file", "│ ✔ completion", "✔ Checked the sign-in of AWS and GCP"} {
			if !strings.Contains(text, want) {
				t.Errorf("cols %d: output lacks %q:\n%s", cols, want, text)
			}
		}
		lines := strings.Split(strings.TrimSpace(text), "\n")
		if end := lines[len(lines)-1]; !regexp.MustCompile(`^╰ ▲ \d+ ok · 2 warnings · next: gcloud auth login$`).MatchString(end) {
			t.Errorf("cols %d: the last line is %q, want the end of the rail with the counts and the next command", cols, end)
		}
		if strings.Contains(text, "Please run") || strings.Contains(text, "to obtain new credentials") || strings.Contains(text, "◆ ck doctor") || strings.Contains(text, "✓") {
			t.Errorf("cols %d: the old look or the multi-line gcloud message is in the output:\n%s", cols, text)
		}
		apptest.CheckRailWidth(t, cols, text)
		if !strings.Contains(errOut, "\x1b[1;7;33m AWS ") || !strings.Contains(errOut, "\x1b[1;7;34m GCP ") {
			t.Errorf("cols %d: the badges are not colored blocks:\n%q", cols, errOut)
		}
	}
}

func TestDoctorOnTheRailEndsWithAllChecksPassWhenNothingIsWrong(t *testing.T) {
	t.Parallel()
	exe := newBinary(t, t.TempDir(), "ck")
	r := pathRunner{Fake: fakeByPrefix(map[string]run.Result{"aws --version": {Stdout: awsV2}}), ckPath: exe}
	deps := doctorDeps(nil)
	deps.Runner = r
	deps.Executable = func() (string, error) { return exe, nil }
	deps = terminalDeps(withShell(t, deps, true), 100)

	code, _, errOut := runCLI(t, deps, "doctor")

	text := ansiCode.ReplaceAllString(errOut, "")
	if code != 0 || !strings.HasSuffix(text, "╰ ✔ all checks pass\n") {
		t.Errorf("code = %d\n%s", code, text)
	}
}

func TestDoctorOnTheRailClosesTheRailBeforeTheErrorOfAFailedCheck(t *testing.T) {
	t.Parallel()
	deps := terminalDeps(withShell(t, doctorDeps(fakeByPrefix(map[string]run.Result{"aws --version": {Stdout: awsV2}}, "gcloud")), true), 100)

	code, _, errOut := runCLI(t, deps, "doctor")

	text := ansiCode.ReplaceAllString(errOut, "")
	if code != 1 || !strings.Contains(text, "│ ✘ gcloud") || !regexp.MustCompile(`╰ ✘ \d+ ok · 1 problem`).MatchString(text) || !strings.Contains(text, "ERROR  doctor found 1 problem(s)") {
		t.Errorf("code = %d\n%s", code, text)
	}
}

func TestDoctorHostOnTheRailShowsTheEntryAndTheCloudChecks(t *testing.T) {
	t.Parallel()
	deps := terminalDeps(ec2HostDeps(), 100)

	code, out, errOut := runCLI(t, deps, "doctor", "--host", "ec2-tunnel")

	text := ansiCode.ReplaceAllString(errOut, "")
	if out != "" || !strings.HasPrefix(text, "╭ doctor  ec2-tunnel\n") || !strings.Contains(text, "│ HOST\n") || !strings.Contains(text, "ProxyCommand") {
		t.Errorf("code = %d\nstdout: %q\nstderr:\n%s", code, out, text)
	}
}

func TestDoctorFixOnTheRailAsksOnTheRail(t *testing.T) {
	t.Parallel()
	deps := terminalDeps(withShell(t, badTokenDeps(), false), 100)

	code, _, errOut := runCLI(t, deps, "doctor", "--fix", "--yes")

	text := ansiCode.ReplaceAllString(errOut, "")
	if code != 0 || !strings.Contains(text, "✔ Fix: add the ck line to") || !strings.Contains(text, "(--yes)") || !strings.Contains(text, "● Fixed: add the ck line to") || !strings.HasSuffix(strings.TrimSpace(text), "gcloud auth login") {
		t.Errorf("code = %d\n%s", code, text)
	}
}

func TestDoctorCutsAMultiLineDetailToItsFirstLineInPlainText(t *testing.T) {
	t.Parallel()
	code, out, _ := runCLI(t, badTokenDeps(), "doctor")

	if code != 0 {
		t.Fatalf("code = %d, want 0", code)
	}
	if strings.Contains(out, "\x1b[") || strings.Contains(out, "Please run") {
		t.Errorf("plain output has codes or the cut lines:\n%s", out)
	}
	if !strings.Contains(out, "warn  GCP credentials") || !strings.Contains(out, "Run: gcloud auth login") {
		t.Errorf("the GCP row lacks its result or its fix:\n%s", out)
	}
}

func TestDoctorJSONKeepsTheFullDetail(t *testing.T) {
	t.Parallel()
	deps := badTokenDeps()
	deps.Color = true

	_, out, _ := runCLI(t, deps, "doctor", "-o", "json")

	if strings.Contains(out, "\x1b[") || !strings.Contains(out, "gcloud auth login") || strings.Contains(out, `"cloud"`) || strings.Contains(out, `"hint"`) {
		t.Errorf("JSON changed:\n%s", out)
	}
}

func TestDoctorShowsTheShellRows(t *testing.T) {
	t.Parallel()
	t.Run("loaded", func(t *testing.T) {
		t.Parallel()
		deps := terminalDeps(withShell(t, badTokenDeps(), true), 100)

		code, _, errOut := runCLI(t, deps, "doctor")

		text := ansiCode.ReplaceAllString(errOut, "")
		if code != 0 || !strings.Contains(text, "│ SHELL\n") || !strings.Contains(text, "✔ file") || !strings.Contains(text, "✔ completion") {
			t.Errorf("code = %d, the SHELL section lacks its ok rows:\n%s", code, text)
		}
	})
	t.Run("not loaded", func(t *testing.T) {
		t.Parallel()
		deps := withShell(t, badTokenDeps(), false)

		code, out, _ := runCLI(t, deps, "doctor", "-o", "json")

		var checks []doctor.Check
		if err := json.Unmarshal([]byte(out), &checks); err != nil {
			t.Fatalf("code = %d, not JSON: %v\n%s", code, err, out)
		}
		names := map[string]ui.Result{}
		for _, c := range checks {
			names[c.Check] = c.Result
		}
		for _, n := range []string{"shell file", "shell version", "shell completion", "shell line"} {
			if names[n] != ui.ResultWarn {
				t.Errorf("row %q = %q, want warn; rows: %v", n, names[n], names)
			}
		}
		if code != 0 {
			t.Errorf("code = %d, want 0: a shell row is a warning", code)
		}
	})
}

func TestDoctorFixAddsTheShellLineLikeShellInstall(t *testing.T) {
	t.Parallel()
	deps := withShell(t, badTokenDeps(), false)
	home := deps.Getenv("HOME")

	code, _, errOut := runCLI(t, deps, "doctor", "--fix", "--yes")

	if code != 0 {
		t.Fatalf("code = %d\n%s", code, errOut)
	}
	rc, err := os.ReadFile(filepath.Join(home, ".zshrc")) //nolint:gosec // G304: a path in the temp HOME
	if err != nil || !strings.Contains(string(rc), "# >>> Cloud Kit >>>") {
		t.Errorf("doctor --fix did not add the line to .zshrc (err %v):\n%s", err, rc)
	}
	if _, err := os.Stat(filepath.Join(home, ".config", "cloudkit", "shell", "ck.zsh")); err != nil {
		t.Errorf("doctor --fix did not write the shell file: %v", err)
	}
	if !strings.Contains(errOut, "Fixed: add the ck line to") {
		t.Errorf("stderr lacks the fix line:\n%s", errOut)
	}

	// The line is there now: a second run must offer no fix and must not add it twice.
	_, _, errOut = runCLI(t, deps, "doctor", "--fix", "--yes")
	again, _ := os.ReadFile(filepath.Join(home, ".zshrc")) //nolint:gosec // G304: a path in the temp HOME
	if strings.Count(string(again), "# >>> Cloud Kit >>>") != 1 || strings.Contains(errOut, "Fixed: add the ck line") {
		t.Errorf("a second --fix changed the file again:\n%s\n%s", again, errOut)
	}
}

func TestDoctorFixWithoutATerminalOrYesFails(t *testing.T) {
	t.Parallel()
	deps := withShell(t, badTokenDeps(), false)

	code, _, errOut := runCLI(t, deps, "doctor", "--fix")

	if code != 1 || !strings.Contains(errOut, "--yes") {
		t.Errorf("code = %d, want 1 with a --yes hint:\n%s", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(deps.Getenv("HOME"), ".zshrc")); err == nil {
		t.Error("doctor --fix wrote .zshrc with no answer")
	}
}

func TestDoctorFixNeedsNoHost(t *testing.T) {
	t.Parallel()
	code, _, errOut := runCLI(t, badTokenDeps(), "doctor", "--fix", "--host", "my-host")
	if code != 1 || !strings.Contains(errOut, "--fix works without --host only") {
		t.Errorf("code = %d:\n%s", code, errOut)
	}
}

func TestDoctorChecksTheGCPCredentialsOfAnIAPEntry(t *testing.T) {
	t.Parallel()
	entry := "host gce-dev\nuser my-user\nhostname my-instance\nidentityfile ~/.ssh/k\nproxycommand gcloud compute start-iap-tunnel %h 22 --listen-on-stdin --project my-project --zone us-central1-a\n"
	tests := []struct {
		name     string
		token    run.Result
		wantCode int
		want     string
	}{
		{"valid", run.Result{Stdout: "fake-token-never-printed\n"}, 0, "GCP credentials"},
		{"not valid", run.Result{Code: 1, Stderr: "Reauthentication required."}, 1, "Run: gcloud auth login"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := fakeByPrefix(map[string]run.Result{
				"aws --version":                  {Stdout: awsV2},
				"ssh -G gce-dev":                 {Stdout: entry},
				"ssh -G -F none gce-dev":         {Stdout: defaultsForTunnel},
				"gcloud auth print-access-token": tt.token,
			})

			code, out, errOut := runCLI(t, doctorDeps(r), "doctor", "--host", "gce-dev")

			if code != tt.wantCode || !strings.Contains(out, tt.want) {
				t.Errorf("code = %d; want %d and %q:\n%s%s", code, tt.wantCode, tt.want, out, errOut)
			}
			if strings.Contains(out, "fake-token") || len(callsStarting(r, "gcloud auth login")) != 0 {
				t.Error("doctor printed the token or logged in")
			}
		})
	}
}
